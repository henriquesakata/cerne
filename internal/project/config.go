// Package project handles the per-project files cerne keeps in the user's
// repository (.cernerc, docs.lock) and the local cache layout.
package project

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/henriquesakata/cerne/internal/models"
	"github.com/henriquesakata/cerne/internal/telemetry"
	"github.com/henriquesakata/cerne/internal/tracker"
)

// ErrNoProject is the sentinel for a LoadConfig walk that reaches the
// filesystem root without finding a .cernerc.
var ErrNoProject = errors.New("no cerne project")

// ErrConfigParse: a config file (.cernerc, settings.toml) is not valid TOML,
// or does not decode into Config. Wrapped with the file's path.
var ErrConfigParse = errors.New("cannot parse config file")

const configFilename = ".cernerc"

// Config is the persisted form of .cernerc (TOML, committed by the user).
type Config struct {
	ProjectID      string `toml:"project_id"`                // slug, e.g. "cerne"
	Backend        string `toml:"backend"`                   // git URL or local path
	DefaultScope   string `toml:"default_scope"`             // optional module filter
	OKF            bool   `toml:"okf,omitempty"`             // emit OKF-compatible frontmatter in .docs/ (cerne pull); flag --okf overrides
	SyncSkills     bool   `toml:"sync_skills,omitempty"`     // F-0178: cerne pull also reconciles promoted entities into .claude/skills/learned-*; flag --sync-skills overrides
	AutocommitLock bool   `toml:"autocommit_lock,omitempty"` // F-0060: cerne commits the project-side docs.lock after a backend mutation (opt-in, default off)
	PinBranch      string `toml:"pin_branch,omitempty"`      // F-0102: docs.lock is written/committed only on this branch; empty = every branch (pre-0102 behavior)
	PushPin        bool   `toml:"push_pin,omitempty"`        // F-0180: publish the docs.lock pin to origin right after the deferred commit, when only pin commits are ahead (opt-in, default off)
	PinWriter      string `toml:"pin_writer,omitempty"`      // F-0198: "ci" reserves committed docs.lock writes for the explicit CI writer
	CompileOnPush  bool   `toml:"compile_on_push,omitempty"` // F-0117: a successful push recompiles the dirty wiki pages (callable [llm] mode only; opt-in, default off); ignored while wiki.enabled is off (F-0316)
	// UnregisteredSourceIgnore lists URL substrings the unregistered-source lint
	// rule skips (F-0107) — e.g. the project's own code repo host, which is not an
	// external source. Internal/local hosts (.local, localhost, private IPs) are
	// always skipped and need no config.
	UnregisteredSourceIgnore []string `toml:"unregistered_source_ignore,omitempty"`
	// ModulePaths maps a module name to the slash-separated path globs (of the
	// user's project repo) that make up its code, e.g. core = ["internal/domain/**"].
	// The drift-suspect lint rule (F-0113) uses it to map a changed file to the
	// module(s) it belongs to. Absent (nil) makes the rule inert — opt-in.
	ModulePaths map[string][]string `toml:"module_paths,omitempty"`
	// ComponentPaths is the second, additive drift axis (F-0116): component tag →
	// path globs, matching a feature through its Components. It is what makes the
	// drift rule work in a moduleless project. Same opt-in stance as ModulePaths.
	ComponentPaths map[string][]string `toml:"component_paths,omitempty"`
	// TestRoots are extra directories (relative to the project) scanned for test
	// files beside the project root, and TestPatterns replace the default test
	// file name patterns (F-0473). Both empty = the defaults.
	TestRoots    []string `toml:"test_roots,omitempty"`
	TestPatterns []string `toml:"test_patterns,omitempty"`
	// StaleReadyDays is the window (days) an implemented ("Ready") feature may
	// wait for human acceptance before the stale-ready lint flags it (F-0131).
	// 0 (absent) means the 14-day default — read it via StaleReadyWindowDays.
	StaleReadyDays int `toml:"stale_ready_days,omitzero"`
	// StaleWorkHours is the window (hours) an active work (agent activity,
	// F-0130) may go without a done/abandon before the stale-work lint flags
	// it. 0 (absent) means the 8-hour default — read it via
	// StaleWorkWindowHours.
	StaleWorkHours int `toml:"stale_work_hours,omitzero"`
	// StaleDecisionDays is the top-level form of lint.stale_decision_days
	// (F-0385), kept here so SaveConfig preserves it; read the effective
	// value via StaleDecisionDays(projDir), where [lint] wins.
	StaleDecisionDays int `toml:"stale_decision_days,omitzero"`
	// RecentWorkDays is the activity window (days) the CONTEXT.md "In progress"
	// board uses: older active works fold into one triage line (F-0319).
	// 0 (absent) means the 3-day default — read it via RecentWorkWindowDays.
	RecentWorkDays int             `toml:"recent_work_days,omitzero"`
	Gates          GatesConfig     `toml:"gates"`     // F-0131: who may cross the human gates
	Activity       ActivityConfig  `toml:"activity"`  // F-0146: auto-registered activity on feature transitions
	LLM            LLMConfig       `toml:"llm"`       // optional v1.5 LLM layer config
	Telemetry      TelemetryConfig `toml:"telemetry"` // F-0149: opt-in trace export + log level
	Delivery       DeliveryConfig  `toml:"delivery"`  // F-0179: delivery link capture (commit/MR on complete)
	Webhook        WebhookConfig   `toml:"webhook"`   // F-0206: HTTP POST on every entity state transition
	Agent          AgentConfig     `toml:"agent"`     // F-0210: domain persona for the Backlog chat
	Guard          GuardConfig     `toml:"guard"`     // F-0225: commit-msg guard severity
	Skills         SkillsConfig    `toml:"skills"`    // F-0542: optional skill sets the project chose
	Git            GitConfig       `toml:"git"`       // F-0557: whose commits cerne writes, and on which backend branch
	// Knowledge is the [knowledge] table (F-0763), kept as decoded so a value
	// the registry refuses never stops the config from loading; read it with
	// LinkedBases.
	Knowledge any `toml:"knowledge"`
}

// GitConfig is the optional [git] block of .cernerc (F-0557): what a backend
// whose host requires signed commits and forbids pushing to main needs.
type GitConfig struct {
	// CommitAs "user" makes every commit cerne writes carry the user.name and
	// user.email of the git config and lets git sign it per commit.gpgsign;
	// anything else keeps the fixed, unsigned "cerne" <cerne@local>.
	CommitAs string `toml:"commit_as,omitempty"`
	// BackendBranch is the backend branch cerne clones, fetches and pushes;
	// empty is main. It is not pin_branch, which belongs to the project repo.
	BackendBranch string `toml:"backend_branch,omitempty"`
	// LocalBackendOK silences the warning that the backend is a local folder
	// with no remote (F-0643).
	LocalBackendOK bool `toml:"local_backend_ok,omitempty"`
}

// AsUser reports whether commits carry the git user's identity and signature.
func (g GitConfig) AsUser() bool { return g.CommitAs == "user" }

// Branch is the backend branch, main when unset.
func (g GitConfig) Branch() string {
	if g.BackendBranch == "" {
		return "main"
	}
	return g.BackendBranch
}

// CheckBackendBranch refuses a git.backend_branch that is not a git branch
// name (the rules of git check-ref-format): the value becomes a push refspec
// and a clone argument, so "x:refs/heads/main" or "-x" must never reach git.
// Empty is the default, main.
func CheckBackendBranch(b string) error {
	if b == "" {
		return nil
	}
	if err := plumbing.NewBranchReferenceName(b).Validate(); err != nil {
		return fmt.Errorf("git.backend_branch: %w %q: want a git branch name such as feature/cerne", ErrInvalidSettingValue, b)
	}
	return nil
}

// SkillsConfig is the optional [skills] block of .cernerc (F-0542). Its only
// writer is `cerne skill install --superpowers[=false]`, which also installs
// or deletes the skill folders, so the choice and the disk never disagree.
type SkillsConfig struct {
	// Superpowers: cerne-brainstorming and cerne-writing-plans, adapted from
	// obra/superpowers, are installed and renewed in this project.
	Superpowers bool `toml:"superpowers,omitempty"`
}

// LearnedSkills is skills.learned for the project at (or above) projDir
// (F-0663): false only when it resolves to false.
func LearnedSkills(projDir string) bool {
	for _, s := range ResolveSettings(projDir).Settings {
		if s.ID == "skills.learned" {
			return s.Value != false
		}
	}
	return true
}

// AgentConfig is the optional [agent] block of .cernerc (F-0210): the domain
// persona the Backlog chat assumes (e.g. a finance analyst on a finance
// project). Profile is inline text; ProfileFile is a path, relative to the
// project root, to a committable persona doc — when both are set, ProfileFile
// wins (the versioned, reviewable form). Absent means a neutral
// requirements-analyst persona (see app.DefaultAgentPersona).
type AgentConfig struct {
	Profile     string `toml:"profile,omitempty"`
	ProfileFile string `toml:"profile_file,omitempty"`
	ChatTimeout int    `toml:"chat_timeout,omitzero"` // F-0224: chat call budget in seconds; default 300 (agentic chains cost more than one-shot)
	// RetrievalBudget caps, in characters, the backend context injected into
	// each chat turn (F-0253). It lives here, next to chat_timeout, because
	// [agent] is already the Backlog chat's config block.
	RetrievalBudget int `toml:"retrieval_budget,omitzero"`
	// PlanRoastTimeout is the per-critic budget of the plan roast in seconds
	// (F-0275): spec + plan double the input, so the spec roast's budget does
	// not carry over. Twice ChatTimeoutOrDefault is both the default AND the
	// floor — configuring less than that is raised, per the spec's ">= 2x".
	PlanRoastTimeout int `toml:"plan_roast_timeout,omitzero"`
}

// RetrievalBudgetOrDefault returns the per-turn retrieval budget in
// characters: the configured retrieval_budget, or 6000 when absent/zero —
// roughly 1.5k tokens of grounding, small beside a chat prompt's ceiling.
// A negative value turns the injection off (app.BuildTurnContext treats a
// non-positive budget as disabled).
func (a AgentConfig) RetrievalBudgetOrDefault() int {
	if a.RetrievalBudget != 0 {
		return a.RetrievalBudget
	}
	return 6000
}

// ChatTimeoutOrDefault returns the chat call budget: the configured
// chat_timeout, or 300s when absent/zero — sized for the agentic claude-cli
// mode (F-0224), where the agent chains cerne read commands before answering.
func (a AgentConfig) ChatTimeoutOrDefault() time.Duration {
	if a.ChatTimeout > 0 {
		return time.Duration(a.ChatTimeout) * time.Second
	}
	return 300 * time.Second
}

// PlanRoastTimeoutOrDefault returns the plan roast's per-critic budget
// (F-0275 criterion 3). Two documents double a critic's input, so the floor
// is twice the spec roast's budget: a configured value below it is raised
// rather than silently starving every round into a partial report.
func (a AgentConfig) PlanRoastTimeoutOrDefault() time.Duration {
	floor := 2 * a.ChatTimeoutOrDefault()
	if d := time.Duration(a.PlanRoastTimeout) * time.Second; d > floor {
		return d
	}
	return floor
}

// Resolve returns the persona text: ProfileFile's content (read relative to
// projDir) when set, else Profile verbatim, else "" (the caller falls back to
// the default persona). A ProfileFile that cannot be read is a real config
// error, not a silent empty persona.
func (a AgentConfig) Resolve(projDir string) (string, error) {
	if a.ProfileFile != "" {
		data, err := os.ReadFile(filepath.Join(projDir, a.ProfileFile))
		if err != nil {
			return "", fmt.Errorf("[agent] profile_file: %w", err)
		}
		return string(data), nil
	}
	return a.Profile, nil
}

// WebhookConfig is the optional [webhook] block of .cernerc (F-0206). Absent
// (URL empty) means silence: no request is ever sent. Format selects the
// payload shape; Timeout (seconds) bounds the POST so a dead endpoint never
// stalls a transition — both default when zero, resolved by the notify
// package, not here (this struct stays a plain TOML mirror).
type WebhookConfig struct {
	URL     string `toml:"url,omitempty"`
	Format  string `toml:"format,omitempty"` // "json" (default) | "slack"
	Timeout int    `toml:"timeout,omitzero"` // seconds; default 3
}

// DeliveryConfig is the optional [delivery] block of .cernerc (F-0179).
// CommitURL is an explicit template with a {sha} placeholder (e.g.
// "https://github.com/henriquesakata/cerne/commit/{sha}") used to resolve a bare
// commit SHA into a clickable URL — no forge heuristics: absent means a bare
// SHA is refused and only full URLs are accepted.
//
// Forge (F-0355) names the forge that hosts the delivery repository —
// "github", "gitlab" or "gitea" — and turns on the PR lookup on complete and
// the default-branch check on accept; host, owner and repo come from CommitURL.
// PRURL is a template with {n} that resolves `--mr #<n>` / `!<n>`.
type DeliveryConfig struct {
	CommitURL string `toml:"commit_url,omitempty"`
	Forge     string `toml:"forge,omitempty"`
	PRURL     string `toml:"pr_url,omitempty"`
}

// ErrDeliveryForge is the sentinel for an unsupported [delivery] forge.
var ErrDeliveryForge = errors.New("unsupported [delivery] forge")

// DeliveryForges are the supported [delivery] forge values (F-0355).
var DeliveryForges = []string{"github", "gitlab", "gitea"}

func (d DeliveryConfig) validate() error {
	if d.Forge == "" || slices.Contains(DeliveryForges, d.Forge) {
		return nil
	}
	return fmt.Errorf("%w: unknown [delivery] forge %q (supported: %s)", ErrDeliveryForge, d.Forge, strings.Join(DeliveryForges, ", "))
}

// MirrorConfig is the [mirror] block as the settings registry resolves it
// (F-0449). CloseOn is "accept" or "merge".
type MirrorConfig struct {
	Enabled  bool
	Trackers []tracker.Config
	CloseOn  string
}

// MirrorSettings is mirror.* for the project at (or above) projDir, through
// ResolveSettings: an invalid stored value counts as unset, so a hand edit
// the registry refuses mirrors nothing instead of failing LoadConfig.
func MirrorSettings(projDir string) MirrorConfig {
	m := MirrorConfig{CloseOn: "accept"}
	var gates GatesConfig
	for _, s := range ResolveSettings(projDir).Settings {
		switch s.ID {
		case "gates.approve":
			gates.Approve, _ = s.Value.(string)
		case "mirror.enabled":
			m.Enabled = s.Value == true
		case "mirror.trackers":
			rows, _ := s.Value.([]map[string]string)
			for _, r := range rows {
				m.Trackers = append(m.Trackers, trackerConfig(r))
			}
		case "mirror.close_on":
			if v, _ := s.Value.(string); v != "" {
				m.CloseOn = v
			}
		}
	}
	if gates.ApproveGate() != GateTracker { // F-0567: the statuses approve only under the tracker gate
		for i := range m.Trackers {
			m.Trackers[i].ApprovedStatuses = nil
		}
	}
	return m
}

// trackerConfig reads one mirror.trackers record; approved_statuses is one
// text, split at commas (F-0567).
func trackerConfig(r map[string]string) tracker.Config {
	var approved []string
	for st := range strings.SplitSeq(r["approved_statuses"], ",") {
		if st = strings.TrimSpace(st); st != "" {
			approved = append(approved, st)
		}
	}
	return tracker.Config{Name: r["name"], Kind: r["kind"], URL: r["url"], Label: r["label"], ApprovedStatuses: approved}
}

// TelemetryConfig is the optional [telemetry] block of .cernerc (F-0149).
// Everything defaults to off/local: traces are exported only when
// OtlpEndpoint is set (OTEL_EXPORTER_OTLP_ENDPOINT overrides at runtime).
type TelemetryConfig struct {
	OtlpEndpoint string `toml:"otlp_endpoint,omitempty"` // OTLP/HTTP traces target (e.g. Tempo); empty = tracing off
	ServiceName  string `toml:"service_name,omitempty"`  // resource service.name; default "cerne"
	LogLevel     string `toml:"log_level,omitempty"`     // slog level for the server: debug|info|warn|error; default info
}

// ActivityConfig is the optional [activity] block of .cernerc (F-0146).
// Auto is a pointer so "absent" (nil → enabled, the default) is distinguishable
// from an explicit `auto = false` opt-out.
type ActivityConfig struct {
	Auto *bool `toml:"auto"`
}

// AutoEnabled resolves the auto-registration switch: on unless explicitly off.
func (a ActivityConfig) AutoEnabled() bool {
	return a.Auto == nil || *a.Auto
}

// Gate values for the [gates] block (F-0131). Default is human on both ends;
// "auto" is the explicit per-project bypass. Any other value reads as human
// (fail-safe: a typo must not silently open a gate).
const (
	GateHuman = "human"
	GateAuto  = "auto"
	// GateMerge (F-0488, accept only): the human's merge of the delivery PR
	// into the default branch is the acceptance; the accept typed by hand
	// stays human.
	GateMerge = "merge"
	// GateRisk (F-0516, accept only): complete accepts on its own a delivery
	// of low risk; any other waits for the human merge, as under GateMerge.
	GateRisk = "risk"
	// GateTracker (F-0567, approve only): the human's move of the linked issue
	// to an approval status on the tracker is the approval, which
	// `cerne mirror sync` records; the approve typed by hand stays human.
	GateTracker = "tracker"
)

// GatesConfig is the optional [gates] block of .cernerc (F-0131): approve is
// the start-of-flow gate (spec approval), accept the end-of-flow gate (human
// validation of an implemented feature). WorkGate (F-0151) is the edit gate:
// when "on", the installed PreToolUse hook denies Edit/Write in a Claude Code
// session with no live work/feature binding. Opt-in by design — any other
// value (including absent) keeps it off, so existing projects never lock up
// on upgrade. WorkGateAllow extends the built-in allowlist (.docs/**,
// .claude/**, paths outside the project) with project-specific globs.
type GatesConfig struct {
	Approve       string   `toml:"approve,omitempty"`           // "human" (default) | "auto" | "tracker" (F-0567)
	Accept        string   `toml:"accept,omitempty"`            // "human" (default) | "auto" | "merge" (F-0488) | "risk" (F-0516)
	Revert        string   `toml:"revert,omitempty"`            // "human" (default) | "auto" — F-0169: undo of an acceptance
	WorkGate      string   `toml:"work_gate,omitempty"`         // "on" | anything else = off (default)
	WorkGateAllow []string `toml:"work_gate_allow,omitempty"`   // extra allowlist globs for the gate
	WorkGateHint  string   `toml:"work_gate_hint,omitempty"`    // project-specific suffix appended to the gate's deny reason (F-0170)
	CommitTrailer string   `toml:"commit_trailer,omitempty"`    // "on" | anything else = off — prepare-commit-msg Cerne: trailer (F-0173)
	Gauntlet      string   `toml:"gauntlet,omitempty"`          // "off" = light mode (F-0364) | anything else = on (default)
	RiskPaths     []string `toml:"risk_human_paths,omitempty"`  // F-0516: path globs a risk accept never passes; unset = the default list
	RiskFacets    []string `toml:"risk_human_facets,omitempty"` // F-0516: facets a risk accept never passes; unset = the default list
	// F-0518: owner answers the risk gate collects, holding every delivery,
	// before it decides; unset = 20, 0 = no calibration.
	RiskCalibrationN *int64 `toml:"risk_calibration,omitempty"`
	// F-0518: "not needed" answers on as many cards held by one pattern or
	// facet open a proposal to drop it; unset = 3.
	RiskRelaxAfterN *int64 `toml:"risk_relax_after,omitempty"`
	// F-0789: "" or "on" = a bug an agent found is approved by an independent
	// check; any other value = a person approves it.
	BugCheck string `toml:"bug_check,omitempty"`
	// F-0797: "advanced" = only an advanced card needs a plan; any other value
	// = standard cards need one too.
	Plan string `toml:"plan,omitempty"`
	// F-0785: "off" | "on" | "required"; absent or any other value = on.
	SpecReview string `toml:"spec_review,omitempty"`
}

// RiskRelaxAfter is how many cards held by one pattern or facet the owner
// answers "not needed", with no contrary signal, before the gate proposes to
// drop it (F-0518 crit. 6). Unset or below 1 reads as 3.
func (g GatesConfig) RiskRelaxAfter() int {
	if g.RiskRelaxAfterN == nil || *g.RiskRelaxAfterN < 1 {
		return 3
	}
	return int(*g.RiskRelaxAfterN)
}

// RiskCalibration is how many owner answers the risk gate collects before it
// decides on its own (F-0518 crit. 12).
// Unset or negative (a value written by hand) reads as the default: in doubt,
// calibrate.
func (g GatesConfig) RiskCalibration() int {
	if g.RiskCalibrationN == nil || *g.RiskCalibrationN < 0 {
		return 20
	}
	return int(*g.RiskCalibrationN)
}

// WorkGateEnabled resolves the edit gate: on only when explicitly configured.
func (g GatesConfig) WorkGateEnabled() bool {
	return g.WorkGate == "on"
}

// CommitTrailerEnabled resolves the commit trailer stamp (F-0173): on only
// when explicitly configured — existing projects never gain git hooks on
// upgrade.
func (g GatesConfig) CommitTrailerEnabled() bool {
	return g.CommitTrailer == "on"
}

// GauntletEnabled resolves the Gauntlet (F-0364): on unless the literal "off"
// — the bar at approve and the Gauntlet record at complete are charged. Like
// approve/accept, a typo ("of", "OFF", "false") never opens a gate.
func (g GatesConfig) GauntletEnabled() bool {
	return g.Gauntlet != "off"
}

// BugCheckEnabled resolves gates.bug_check (F-0789): on when absent or empty;
// any stored value other than "on" turns it off, so a typo keeps the person.
func (g GatesConfig) BugCheckEnabled() bool { return g.BugCheck == "" || g.BugCheck == "on" }

// SpecReviewMode resolves gates.spec_review (F-0785): off and required only
// as literals, anything else is on — the check shows and nothing is refused.
func (g GatesConfig) SpecReviewMode() string {
	if g.SpecReview == "off" || g.SpecReview == "required" {
		return g.SpecReview
	}
	return "on"
}

// isZero reports whether the block carries nothing worth persisting (the
// struct holds a slice, so it is not ==-comparable).
// PlanOnlyAdvanced reports [gates] plan = "advanced" (F-0797).
func (g GatesConfig) PlanOnlyAdvanced() bool { return g.Plan == "advanced" }

func (g GatesConfig) isZero() bool {
	return g.Approve == "" && g.Accept == "" && g.Revert == "" && g.WorkGate == "" && len(g.WorkGateAllow) == 0 && g.WorkGateHint == "" && g.CommitTrailer == "" && g.Gauntlet == "" && g.RiskPaths == nil && g.RiskFacets == nil && g.RiskCalibrationN == nil && g.RiskRelaxAfterN == nil && g.BugCheck == "" && g.Plan == "" && g.SpecReview == ""
}

// RiskHumanPaths are the path globs whose change always needs a person under
// the risk gate (F-0516): the project's list, or the default one when unset.
func (g GatesConfig) RiskHumanPaths() []string {
	if g.RiskPaths == nil {
		return slices.Clone(defaultRiskHumanPaths)
	}
	return g.RiskPaths
}

// RiskHumanFacets are the facets that always need a person under the risk
// gate (F-0516): the project's list, or the default one when unset.
func (g GatesConfig) RiskHumanFacets() []string {
	if g.RiskFacets == nil {
		return slices.Clone(defaultRiskHumanFacets)
	}
	return g.RiskFacets
}

// defaultRiskHumanPaths are the changes no risk accept passes unless the
// owner says otherwise (F-0516 crit. 14): the CI of the three forges,
// dependency manifests and lockfiles, migrations, cerne's own config and the
// agents' hooks, instructions and configs.
var defaultRiskHumanPaths = []string{
	".github/workflows/**", ".github/actions/**", ".gitlab-ci.yml", ".gitlab/**", ".gitea/workflows/**", ".forgejo/workflows/**",
	"go.mod", "go.sum", "package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock",
	"Cargo.toml", "Cargo.lock", "pyproject.toml", "poetry.lock", "requirements*.txt", "Gemfile*",
	"**/migrations/**", "**/db/migrate/**",
	".cernerc",
	"**/.claude/**", "**/.cursor/**", "**/.codex/**", "**/.gemini/**", ".github/copilot-instructions.md",
	".github/extensions/**", ".github/hooks/**", ".github/instructions/**", ".github/skills/**",
	".mcp.json", "AGENTS.md", "CLAUDE.md", "GEMINI.md",
}

// defaultRiskHumanFacets are the facets no risk accept passes by default.
var defaultRiskHumanFacets = []string{"auth", "infra", "data"}

// ApproveGate resolves the start gate: auto or tracker only when explicitly
// configured, by the exact literal.
func (g GatesConfig) ApproveGate() string {
	if g.Approve == GateAuto || g.Approve == GateTracker {
		return g.Approve
	}
	return GateHuman
}

// AcceptGate resolves the end gate: auto, merge or risk only when explicitly
// configured, by the exact literal. A binary older than a value reads it as
// human, the safe side.
func (g GatesConfig) AcceptGate() string {
	if g.Accept == GateAuto || g.Accept == GateMerge || g.Accept == GateRisk {
		return g.Accept
	}
	return GateHuman
}

// AcceptsOnMerge reports whether the human's merge of the delivery PR
// accepts a card the complete left implemented (F-0488): the merge gate, and
// the risk gate for a delivery it did not accept on its own (F-0516).
func (g GatesConfig) AcceptsOnMerge() bool {
	a := g.AcceptGate()
	return a == GateMerge || a == GateRisk
}

// RevertGate resolves the acceptance-undo gate (F-0169, narrowed to done →
// implemented by F-0712): a human act, so auto only when explicitly configured.
func (g GatesConfig) RevertGate() string {
	if g.Revert == GateAuto {
		return GateAuto
	}
	return GateHuman
}

// GuardConfig is the optional [guard] block of .cernerc (F-0225): the
// severity of the commit-msg guard when a cited F-/T-/E- id is still
// candidate/approved (or closed: rejected/superseded). Default is fail; the
// project opts into a non-blocking notice with mode = "warn".
type GuardConfig struct {
	Mode string `toml:"mode,omitempty"` // "fail" (default) | "warn"
}

// FailMode resolves the guard severity: fail unless explicitly set to "warn".
func (g GuardConfig) FailMode() bool {
	return g.Mode != "warn"
}

// StaleReadyWindowDays returns the configured stale_ready_days or the 14-day
// default when absent/zero.
func (c Config) StaleReadyWindowDays() int {
	if c.StaleReadyDays > 0 {
		return c.StaleReadyDays
	}
	return 14
}

// DefaultRecentWorkDays is the session-board window when recent_work_days is
// absent/zero (F-0641): agent work is short, so a work idle longer is folded.
const DefaultRecentWorkDays = 3

// RecentWorkWindowDays returns the configured recent_work_days or
// DefaultRecentWorkDays (3) when absent/zero (F-0319, F-0641).
func (c Config) RecentWorkWindowDays() int {
	if c.RecentWorkDays > 0 {
		return c.RecentWorkDays
	}
	return DefaultRecentWorkDays
}

// StaleWorkWindowHours returns the configured stale_work_hours or the 8-hour
// default when absent/zero (F-0130).
func (c Config) StaleWorkWindowHours() int {
	if c.StaleWorkHours > 0 {
		return c.StaleWorkHours
	}
	return 8
}

// LLMConfig is the optional [llm] block of .cernerc. A secret never lives
// here: in byo-key mode the API key is read from the environment variable
// named by KeyEnv — only the NAME is persisted, never the value.
// Tags keep .cernerc clean when writing a partial config (e.g. just the mode,
// from the UI switcher): strings use omitempty (drops "") and the int uses
// omitzero (drops 0) — in BurntSushi/toml v1.6 omitempty does not drop a zero
// int, so the two tags are complementary. Defaults are applied on read by
// WithDefaults.
type LLMConfig struct {
	Mode      string `toml:"mode,omitempty"`       // "delegation" (default when empty) | "byo-key" | "claude-cli"
	Provider  string `toml:"provider,omitempty"`   // byo-key provider; default "anthropic"
	Model     string `toml:"model,omitempty"`      // model id; default: the model catalog's default (F-0311)
	KeyEnv    string `toml:"key_env,omitempty"`    // env var NAME holding the key; default: the provider's own variable
	BaseURL   string `toml:"base_url,omitempty"`   // API base URL; default "https://api.anthropic.com"
	MaxTokens int    `toml:"max_tokens,omitzero"`  // max output tokens; default 8000
	ClaudeBin string `toml:"claude_bin,omitempty"` // claude-cli binary path; default "claude"
	// NoFunctionCalling declares a byo-key endpoint without tool use (an
	// OpenAI-compatible gateway or model that ignores or rejects tools): the
	// chat then has no execution channel and degrades honestly (F-0323 C7).
	NoFunctionCalling bool `toml:"no_function_calling,omitempty"`
	// TestKey is a key typed in the UI and used for one connection test, in
	// memory only: never read from or written to a file (F-0414).
	TestKey string `toml:"-"`
	// Effort is the reasoning effort the chat selector chose for one turn, in
	// memory only (B-0006): codex-cli applies it; never read from a file.
	Effort string `toml:"-"`
	// inherited marks a [llm] filled from the host settings: a read-time view
	// that SaveConfig never writes into the versioned .cernerc.
	inherited bool
}

// LLM defaults applied by withDefaults when a byo-key field is empty/zero.
const (
	defaultLLMProvider  = "anthropic"
	defaultLLMKeyEnv    = "CERNE_LLM_API_KEY"
	defaultLLMBaseURL   = "https://api.anthropic.com"
	defaultLLMMaxTokens = 8000
	defaultLLMClaudeBin = "claude"
)

// defaultModel is the resolved model catalog's default — the global file over
// the embedded baseline (F-0311 criteria 1/2) — so a hand-set default_model
// reaches every LLM call, not only the UI.
func defaultModel() string {
	dir, err := ConfigDir()
	if err != nil {
		return models.Baseline().DefaultModel
	}
	cat, _ := models.Load(dir)
	return cat.DefaultModel
}

// Byo-key provider names with a preset (F-0414).
const (
	llmProviderAnthropic  = "anthropic"
	llmProviderOpenAI     = "openai"
	llmProviderGemini     = "gemini"
	llmProviderOpenRouter = "openrouter"
	llmProviderCompatible = "compatible"
)

// providerPresets are the per-provider base URL and key variable defaults. A
// provider absent here (anthropic, the empty default) uses the Anthropic ones;
// "compatible" has no URL on purpose — the user's endpoint is required.
var providerPresets = map[string]struct{ baseURL, keyEnv string }{
	llmProviderOpenAI:     {"https://api.openai.com", providerKeyEnv[llmProviderOpenAI]},
	llmProviderGemini:     {"https://generativelanguage.googleapis.com/v1beta/openai", "GEMINI_API_KEY"},
	llmProviderOpenRouter: {"https://openrouter.ai/api", "OPENROUTER_API_KEY"},
	llmProviderCompatible: {"", defaultLLMKeyEnv},
}

// WithDefaults returns a copy with each empty/zero byo-key field filled by its
// default. Mode is left untouched (llm.ResolveMode owns that fallback). It is
// exported so the llm package can normalize a config before building a provider.
func (c LLMConfig) WithDefaults() LLMConfig {
	if c.Provider == "" {
		c.Provider = defaultLLMProvider
	}
	preset, ok := providerPresets[c.Provider]
	if !ok {
		preset.baseURL, preset.keyEnv = defaultLLMBaseURL, defaultLLMKeyEnv
	}
	// Only the anthropic provider gets the catalog's default model (F-0311):
	// it would never exist on another vendor's endpoint.
	if c.Model == "" && c.Provider == defaultLLMProvider {
		c.Model = defaultModel()
	}
	if c.KeyEnv == "" {
		c.KeyEnv = preset.keyEnv
	}
	if c.BaseURL == "" {
		c.BaseURL = preset.baseURL
	}
	if c.MaxTokens == 0 {
		c.MaxTokens = defaultLLMMaxTokens
	}
	if c.ClaudeBin == "" {
		c.ClaudeBin = defaultLLMClaudeBin
	}
	return c
}

// SaveConfig writes <dir>/.cernerc as TOML. The [llm] block is omitted when it
// is the zero value, so a fresh project doesn't carry an empty table the user
// would collide with when adding their own [llm] config. It writes a whole
// file; edit an existing one via SetSetting/SetLLMMode.
func SaveConfig(dir string, c Config) error {
	if c.LLM.inherited {
		c.LLM = LLMConfig{}
	}
	type wire struct {
		ProjectID                string              `toml:"project_id"`
		Backend                  string              `toml:"backend"`
		DefaultScope             string              `toml:"default_scope"`
		OKF                      bool                `toml:"okf,omitempty"`
		SyncSkills               bool                `toml:"sync_skills,omitempty"`
		AutocommitLock           bool                `toml:"autocommit_lock,omitempty"`
		PinBranch                string              `toml:"pin_branch,omitempty"`
		PushPin                  bool                `toml:"push_pin,omitempty"`
		PinWriter                string              `toml:"pin_writer,omitempty"`
		CompileOnPush            bool                `toml:"compile_on_push,omitempty"`
		UnregisteredSourceIgnore []string            `toml:"unregistered_source_ignore,omitempty"`
		ModulePaths              map[string][]string `toml:"module_paths,omitempty"`
		ComponentPaths           map[string][]string `toml:"component_paths,omitempty"`
		TestRoots                []string            `toml:"test_roots,omitempty"`
		TestPatterns             []string            `toml:"test_patterns,omitempty"`
		StaleReadyDays           int                 `toml:"stale_ready_days,omitzero"`
		StaleWorkHours           int                 `toml:"stale_work_hours,omitzero"`
		StaleDecisionDays        int                 `toml:"stale_decision_days,omitzero"`
		RecentWorkDays           int                 `toml:"recent_work_days,omitzero"`
		Gates                    *GatesConfig        `toml:"gates,omitempty"`
		Activity                 *ActivityConfig     `toml:"activity,omitempty"`
		LLM                      *LLMConfig          `toml:"llm,omitempty"`
		Telemetry                *TelemetryConfig    `toml:"telemetry,omitempty"`
		Delivery                 *DeliveryConfig     `toml:"delivery,omitempty"`
		Webhook                  *WebhookConfig      `toml:"webhook,omitempty"`
		Agent                    *AgentConfig        `toml:"agent,omitempty"`
		Guard                    *GuardConfig        `toml:"guard,omitempty"`
		Skills                   *SkillsConfig       `toml:"skills,omitempty"`
		Git                      *GitConfig          `toml:"git,omitempty"`
		Knowledge                *wireKnowledge      `toml:"knowledge,omitempty"`
	}
	w := wire{ProjectID: c.ProjectID, Backend: c.Backend, DefaultScope: c.DefaultScope, OKF: c.OKF, SyncSkills: c.SyncSkills, AutocommitLock: c.AutocommitLock, PinBranch: c.PinBranch, PushPin: c.PushPin, PinWriter: c.PinWriter, CompileOnPush: c.CompileOnPush, UnregisteredSourceIgnore: c.UnregisteredSourceIgnore, ModulePaths: c.ModulePaths, ComponentPaths: c.ComponentPaths, TestRoots: c.TestRoots, TestPatterns: c.TestPatterns, StaleReadyDays: c.StaleReadyDays, StaleWorkHours: c.StaleWorkHours, StaleDecisionDays: c.StaleDecisionDays, RecentWorkDays: c.RecentWorkDays}
	if !c.Gates.isZero() {
		gates := c.Gates
		w.Gates = &gates
	}
	if c.Activity != (ActivityConfig{}) {
		activity := c.Activity
		w.Activity = &activity
	}
	if c.LLM != (LLMConfig{}) {
		llm := c.LLM
		w.LLM = &llm
	}
	if c.Telemetry != (TelemetryConfig{}) {
		tel := c.Telemetry
		w.Telemetry = &tel
	}
	if c.Delivery != (DeliveryConfig{}) {
		del := c.Delivery
		w.Delivery = &del
	}
	if c.Webhook != (WebhookConfig{}) {
		hook := c.Webhook
		w.Webhook = &hook
	}
	if c.Agent != (AgentConfig{}) {
		agent := c.Agent
		w.Agent = &agent
	}
	if c.Guard != (GuardConfig{}) {
		guard := c.Guard
		w.Guard = &guard
	}
	if c.Git != (GitConfig{}) {
		git := c.Git
		w.Git = &git
	}
	if c.Skills != (SkillsConfig{}) {
		sk := c.Skills
		w.Skills = &sk
	}
	rows, err := linkedRows(c.Knowledge)
	if err != nil {
		return fmt.Errorf("%s not written, fix %s in it first: %w", filepath.Join(dir, configFilename), BasesSetting, err)
	}
	if len(rows) > 0 {
		w.Knowledge = &wireKnowledge{Bases: inlineRecords{fields: fieldIDs(declared(BasesSetting)), rows: rows}}
	}
	data, err := toml.Marshal(w)
	if err != nil {
		return err
	}
	return WriteFileAtomic(dir, configFilename, data)
}

// SetLLMMode sets [llm] mode in <dir>/.cernerc by editing that one line, so
// comments and tables Config does not model survive (F-0314).
func SetLLMMode(dir, mode string) error {
	_, err := editTOMLFile(filepath.Join(dir, configFilename), "llm", "mode", mode)
	return err
}

// SuperpowersSkills reports whether <projDir>/.cernerc itself (no walk up)
// opted into the Superpowers-based skills (F-0542). An unreadable file is no.
func SuperpowersSkills(projDir string) bool {
	var c Config
	_, err := toml.DecodeFile(filepath.Join(projDir, configFilename), &c)
	return err == nil && c.Skills.Superpowers
}

// SuperpowersOff reports whether <projDir>/.cernerc itself reads cleanly and
// leaves the Superpowers-based skills off: the one case where an optional
// skill folder is a leftover to delete (F-0544). A missing or unreadable file
// (a merge conflict mid-pull) is neither on nor off.
func SuperpowersOff(projDir string) bool {
	var c Config
	_, err := toml.DecodeFile(filepath.Join(projDir, configFilename), &c)
	return err == nil && !c.Skills.Superpowers
}

// SetSuperpowersSkills records the choice in <projDir>/.cernerc, or removes
// it when on is false, editing that one line. A directory without .cernerc is
// ErrNoProject: the choice never creates a project file.
func SetSuperpowersSkills(projDir string, on bool) error {
	path := filepath.Join(projDir, configFilename)
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("%w: %s (run cerne init first)", ErrNoProject, path)
	}
	var v any // nil removes the line
	if on {
		v = true
	}
	_, err := editTOMLFile(path, "skills", "superpowers", v)
	return err
}

// LoadConfig walks up from startDir until a .cernerc is found and returns
// the decoded config plus the directory containing it. ErrNoProject when no
// .cernerc exists up to the filesystem root.
func LoadConfig(startDir string) (Config, string, error) {
	dir, err := findConfigDir(startDir)
	if err != nil {
		return Config{}, "", err
	}
	return readConfig(dir)
}

// configWarnings receives the config's non-fatal warnings (a var so tests
// capture them).
var configWarnings io.Writer = os.Stderr

// warnedStray dedupes the stray-key warning per file and key: the config is
// loaded many times per process (the UI server per request).
var warnedStray sync.Map

// warnStrayGatesKeys names every key decoded under [gates] that is not a
// gates key (F-0364): init ends .cernerc with [gates], so a top-level key
// appended at the end of the file lands inside the table and would otherwise
// be ignored silently. A warning, never a refusal.
func warnStrayGatesKeys(path string, md toml.MetaData) {
	for _, k := range md.Undecoded() {
		if len(k) != 2 || k[0] != "gates" {
			continue
		}
		if _, seen := warnedStray.LoadOrStore(path+"\x00"+k[1], true); seen {
			continue
		}
		fmt.Fprintf(configWarnings, "warning: %s: %q is not a [gates] key and is ignored there — move it above [gates] (top-level keys go before the first table)\n", path, k[1])
	}
}

func readConfig(dir string) (Config, string, error) {
	path := filepath.Join(dir, configFilename)
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, "", err
	}
	var c Config
	md, err := toml.Decode(string(data), &c)
	if err != nil {
		return Config{}, "", fmt.Errorf("%s: %w: %w", path, ErrConfigParse, err)
	}
	warnStrayGatesKeys(path, md)
	if err := c.Delivery.validate(); err != nil {
		return Config{}, "", fmt.Errorf("%s: %w", path, err)
	}
	fillLLMFromHost(&c.LLM)
	return c, dir, nil
}

// fillLLMFromHost completes each empty [llm] field of a project from the host
// settings.toml [llm] (F-0414): the AI agent chosen once for the machine reaches
// every caller of LoadConfig, and a project value always wins. A host value
// that is unreadable or invalid for its key is skipped (fail open).
func fillLLMFromHost(l *LLMConfig) {
	path, err := settingsFile("", ScopeHost)
	if err != nil {
		return
	}
	layer, err := readTOMLFile(path)
	if err != nil {
		return
	}
	tbl, _ := layer["llm"].(map[string]any)
	// The host [llm] is a tuple (F-0414): a project that chose a mode or a
	// provider stands alone, so a host endpoint never meets its credentials.
	if l.Mode != "" || l.Provider != "" {
		return
	}
	for field, dst := range map[string]*string{"mode": &l.Mode, "provider": &l.Provider, "model": &l.Model, "base_url": &l.BaseURL} {
		if v, ok := tbl[field]; ok && *dst == "" && hasSettingType(declared("llm."+field), v) {
			*dst = v.(string)
			l.inherited = true
		}
	}
}

// noProjectAtError is ErrNoProject for an explicit directory (F-0354); its text
// is the user-facing message, so it carries no sentinel prefix.
type noProjectAtError struct{ msg string }

func (e *noProjectAtError) Error() string        { return e.msg }
func (e *noProjectAtError) Is(target error) bool { return target == ErrNoProject }

// crossedGitRootError is ErrNoProject for a walk that found a .cernerc only
// above the first git root it crossed (F-0372): a clone, fixture or submodule
// living inside a cerne project is not that project unless the user says so.
type crossedGitRootError struct{ GitRoot, ProjectDir string }

func (e *crossedGitRootError) Error() string {
	return fmt.Sprintf("no cerne project in this git repository (%s); the nearest %s is at %s, outside it — use --dir \"%s\" (or set CERNE_ROOT=\"%s\") to work on that project on purpose", e.GitRoot, configFilename, e.ProjectDir, e.ProjectDir, e.ProjectDir)
}
func (e *crossedGitRootError) Is(target error) bool { return target == ErrNoProject }

// RequireConfigAt checks that <dir> holds a .cernerc, without walking up and
// without parsing it (F-0354): a directory the user named explicitly (--dir) is
// the project, never a place to start a search from. CERNE_ROOT does not apply
// either. The error names the nearest project above dir, if any, so the fix is
// one line.
func RequireConfigAt(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	_, err = os.Stat(filepath.Join(abs, configFilename))
	if err == nil {
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	msg := fmt.Sprintf("no %s in %s (--dir names the project directory; it does not search parent directories)", configFilename, abs)
	if parent := filepath.Dir(abs); parent != abs {
		if above := nearestProjectAbove(parent); above != "" {
			msg += fmt.Sprintf("\nnearest project above: %s — pass --dir %s to use it", above, above)
		}
	}
	return &noProjectAtError{msg}
}

// nearestProjectAbove is the project the single walk (walkToConfigDir) finds
// from dir, across a git boundary too: it only words a hint for a --dir the
// user named, never resolves a project to read or write. "" when none.
func nearestProjectAbove(dir string) string {
	found, err := walkToConfigDir(dir)
	var crossed *crossedGitRootError
	if errors.As(err, &crossed) {
		return crossed.ProjectDir
	}
	return found
}

// findConfigDir walks up from startDir to the directory holding a .cernerc,
// without decoding it, falling back to CERNE_ROOT when the walk finds none.
// The walk refuses a .cernerc above the first git root it crossed (F-0372);
// CERNE_ROOT, an explicit request, still wins there.
func findConfigDir(startDir string) (string, error) {
	dir, err := walkToConfigDir(startDir)
	if !errors.Is(err, ErrNoProject) {
		return dir, err
	}
	var crossed *crossedGitRootError
	if !errors.As(err, &crossed) {
		return rootFromEnv(startDir)
	}
	if os.Getenv("CERNE_ROOT") == "" {
		if crossed.sameRepo() {
			return crossed.ProjectDir, nil
		}
		return "", err
	}
	// A CERNE_ROOT without .cernerc keeps the boundary refusal, which names
	// the git root and the project above.
	root, envErr := rootFromEnv(startDir)
	if errors.Is(envErr, ErrNoProject) {
		if crossed.sameRepo() {
			return crossed.ProjectDir, nil
		}
		return "", err
	}
	return root, envErr
}

// FoundByWalk reports whether the upward walk from startDir alone, without
// CERNE_ROOT, resolves a project — so the CLI announces every adoption of
// CERNE_ROOT, including one at a git boundary inside the project (F-0372).
func FoundByWalk(startDir string) bool {
	_, err := walkToConfigDir(startDir)
	return err == nil
}

// LinkedWorktreeProject is the project the walk from startDir resolved by
// leaving a linked worktree of the same repository for the checkout that holds
// the .cernerc (B-0016); "" otherwise. The CLI announces it on stderr.
func LinkedWorktreeProject(startDir string) string {
	_, err := walkToConfigDir(startDir)
	var crossed *crossedGitRootError
	if errors.As(err, &crossed) && crossed.sameRepo() {
		return crossed.ProjectDir
	}
	return ""
}

// sameRepo reports whether the crossed git root is a linked worktree of the
// repository holding the .cernerc (B-0016): same git common dir, compared
// absolute and symlink-free. Clones and submodules have their own common dir.
// Only runs on the path that would refuse; no git or any failure means no.
func (e *crossedGitRootError) sameRepo() bool {
	a, b := gitCommonDir(e.GitRoot), gitCommonDir(e.ProjectDir)
	return a != "" && a == b
}

func gitCommonDir(dir string) string {
	p := gitRevParse(dir, "--git-common-dir")
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return ""
}

// gitCommand is `git -C dir args...`, killed when ctx ends.
func gitCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	// Inside a git hook these point at the outer repository and override -C,
	// which would make every repository look like the same one.
	for _, kv := range os.Environ() {
		switch name, _, _ := strings.Cut(kv, "="); name {
		case "GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_NAMESPACE":
		default:
			cmd.Env = append(cmd.Env, kv)
		}
	}
	return cmd
}

// gitRevParse is `git -C dir rev-parse arg`, "" on any failure.
func gitRevParse(dir, arg string) string {
	cmd := gitCommand(context.Background(), dir, "rev-parse", arg)
	done := telemetry.Git()
	out, err := cmd.Output()
	done()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// MainCheckout is dir as seen from the main working tree of its repository
// (F-0576): the main checkout root plus dir's path inside its own working tree,
// so a project in a subfolder, or in a linked worktree, maps onto the folder
// the main checkout would have. dir itself when it is not in a git repository
// or the repository is bare.
func MainCheckout(dir string) string {
	common := gitCommonDir(dir)
	top := gitRevParse(dir, "--show-toplevel")
	if filepath.Base(common) != ".git" || top == "" {
		return dir
	}
	real, err1 := filepath.EvalSymlinks(dir)
	top, err2 := filepath.EvalSymlinks(top)
	if err1 != nil || err2 != nil {
		return dir
	}
	rel, err := filepath.Rel(top, real)
	if err != nil {
		return dir
	}
	return filepath.Join(filepath.Dir(common), rel)
}

// walkToConfigDir walks up from startDir to the nearest .cernerc. It records
// the first git root it crosses (a .git directory or file, so worktrees and
// submodules are roots too) and a .cernerc above it is crossedGitRootError
// (F-0372). Plain ErrNoProject when none exists up to the filesystem root.
func walkToConfigDir(startDir string) (string, error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", err
	}
	gitRoot := ""
	for {
		_, err := os.Stat(filepath.Join(dir, configFilename))
		if err == nil {
			if gitRoot != "" {
				return "", &crossedGitRootError{GitRoot: gitRoot, ProjectDir: dir}
			}
			return dir, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if gitRoot == "" {
			// Any .git entry marks a root, as git's own discovery treats it.
			_, err := os.Lstat(filepath.Join(dir, ".git"))
			if err == nil {
				gitRoot = dir
			} else if !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ErrNoProject
		}
		dir = parent
	}
}

// rootFromEnv is the last resort of findConfigDir (F-0876): the upward walk
// from startDir found nothing, so CERNE_ROOT may name the project directory.
// The walk keeps priority, so a stray variable never hijacks a project the
// working directory already belongs to.
func rootFromEnv(startDir string) (string, error) {
	root := os.Getenv("CERNE_ROOT")
	if root == "" {
		return "", fmt.Errorf("%w: no %s from %s up to filesystem root (set CERNE_ROOT to the project directory)", ErrNoProject, configFilename, startDir)
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(root, configFilename)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: CERNE_ROOT=%s has no %s (and none from %s up to filesystem root)", ErrNoProject, root, configFilename, startDir)
		}
		return "", err
	}
	return root, nil
}

// WriteFileAtomic writes data to <dir>/<filename> atomically: temp file in
// the target's dir, then rename. A symlink is written through (its target is
// replaced, the link kept) and an existing file keeps its mode bits; a new
// one gets 0644 (F-0314, as git config does).
func WriteFileAtomic(dir, filename string, data []byte) error {
	path, mode, err := writeTarget(filepath.Join(dir, filename))
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// writeTarget resolves path through symlinks, so a rewrite lands on the
// link's target, and returns the mode the rewrite keeps: the existing file's,
// or 0644 for a new one.
func writeTarget(path string) (string, os.FileMode, error) {
	real, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, 0o644, nil
	}
	if err != nil {
		return "", 0, err
	}
	fi, err := os.Stat(real)
	if err != nil {
		return "", 0, err
	}
	return real, fi.Mode().Perm(), nil
}

// CacheDirAt is the cache root of the project LoadConfig finds from startDir,
// read from its project_id alone: no warning on stderr and no host settings,
// for a caller that must print nothing (the call log, F-0591).
func CacheDirAt(startDir string) (string, error) {
	dir, err := findConfigDir(startDir)
	if err != nil {
		return "", err
	}
	var c struct {
		ProjectID string `toml:"project_id"`
	}
	if _, err := toml.DecodeFile(filepath.Join(dir, configFilename), &c); err != nil {
		return "", err
	}
	if c.ProjectID == "" { // CacheDir("") would be every project's cache root
		return "", fmt.Errorf("%w: no project_id in %s", ErrNoProject, filepath.Join(dir, configFilename))
	}
	return CacheDir(c.ProjectID)
}
