package harness

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

// Gap is one artifact or capability a provider does not get (F-0259).
// Kind "degraded" = the provider does not get it (no fix);
// kind "missing" = installable, with the command that installs it.
type Gap struct {
	Name   string `json:"name"`
	Class  string `json:"class"`
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
}

// Coverage states of one provider (F-0662): the same rule for all of them.
const (
	CoverageNotDetected = "not_detected"
	CoverageIncomplete  = "incomplete"
	CoverageConfigured  = "configured"
)

// Step kinds: a command cerne offers, or what only the person can do.
const (
	StepRun         = "run"
	StepManual      = "manual"
	StepTrust       = "trust"
	StepReviewHooks = "review_hooks"
	StepRestart     = "restart"
)

// Step is one instruction of the setup sequence. Command is what to copy: a
// command line, or the text to add by hand.
type Step struct {
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Command string `json:"command,omitempty"`
}

// Counts splits the gaps by what the person can do about them; the three are
// never added up (F-0662).
type Counts struct {
	Installable   int `json:"installable"`
	Unsupported   int `json:"unsupported"`
	OtherSurfaces int `json:"otherSurfaces"`
}

// ProviderCoverage summarizes one provider's slice of the inventory.
type ProviderCoverage struct {
	Provider string `json:"provider"`
	Detected bool   `json:"detected"`
	Total    int    `json:"total"`
	Gaps     []Gap  `json:"gaps"`
	// State is one of the Coverage* values; DetectedBy the project paths whose
	// presence detects the provider.
	State      string   `json:"state"`
	DetectedBy []string `json:"detectedBy"`
	Counts     Counts   `json:"counts"`
	Assets     []Item   `json:"assets"`
	Steps      []Step   `json:"steps"`
}

// coverage computes the per-provider summary over annotated classes.
// Hybrid by design (spec F-0259): the installable gaps are the provider's own
// assets (F-0662), the unsupported ones the F-0174 parity matrix, and every
// other class contributes item-level gaps for provider-bound surfaces. The
// hooks class is excluded from item gaps — its cross-provider story is the
// matrix and the assets.
func coverage(opts Options, classes []Class) []ProviderCoverage {
	var out []ProviderCoverage
	for _, p := range allProviders() {
		agent := hooks.Provider(p)
		pc := ProviderCoverage{Provider: p, Detected: hooks.Detected(opts.ProjDir, agent), DetectedBy: hooks.DetectionPaths(agent)}
		for _, c := range classes {
			for _, it := range c.Items {
				switch {
				case consumes(it, p):
					pc.Total++
				case c.Name != "providers" && c.Name != "hooks":
					pc.Gaps = append(pc.Gaps, Gap{
						Name: it.Name, Class: c.Name, Kind: StateDegraded,
						Detail: "bound to a surface " + p + " does not read",
					})
					pc.Counts.OtherSurfaces++
				}
			}
		}

		blocked := map[string]bool{}
		for _, it := range providerAssets(opts, agent, classes) {
			it.Consumers = []string{p}
			// Without --provider the installs take only the agents the project
			// has, so an undetected one has to be named.
			if !pc.Detected && (it.Fix == fixHookInstall || it.Fix == fixSkillInstall) {
				it.Fix += " --provider " + p
			}
			// A command the install would refuse is no repair: the row says what
			// is wrong with the file, and the command comes back once it is
			// repaired.
			if why, paste := blocker(opts.ProjDir, it); why != "" {
				text := why + " — once repaired, run `" + it.Fix + "`"
				it.State, it.Detail, it.Fix = StateBroken, text, paste
				blocked[text] = true
			}
			pc.Assets = append(pc.Assets, it)
			// A managed file of the install that is missing or divergent
			// (F-0444, F-0526) is a gap the command repairs.
			if it.Fix != "" && (it.State == StateMissing || it.State == StateDivergent) {
				detail := it.Path + " is " + it.State
				if it.Detail != "" {
					detail += " — " + it.Detail
				}
				pc.Gaps = append(pc.Gaps, Gap{Name: it.Name, Class: it.Class, Kind: StateMissing, Detail: detail, Fix: it.Fix})
				pc.Counts.Installable++
			}
		}

		for _, row := range hooks.ParityRows() {
			if missed, reason := row.Unsupported(agent); missed {
				pc.Gaps = append(pc.Gaps, Gap{Name: row.Capability, Class: "providers", Kind: StateDegraded, Detail: reason})
				pc.Counts.Unsupported++
			}
		}

		pc.State = coverageState(pc)
		pc.Steps = steps(opts.ProjDir, agent, pc, blocked)
		out = append(out, pc)
	}
	return out
}

func needsRepair(it Item) bool {
	return it.State == StateMissing || it.State == StateDivergent || it.State == StateBroken
}

func coverageState(pc ProviderCoverage) string {
	switch {
	case !pc.Detected:
		return CoverageNotDetected
	case slices.ContainsFunc(pc.Assets, needsRepair):
		return CoverageIncomplete
	}
	return CoverageConfigured
}

// blocker says why the command in it.Fix would leave the row as it is, and what
// to paste when something can be.
func blocker(projDir string, it Item) (why, paste string) {
	if it.State != StateMissing && it.State != StateDivergent {
		return "", ""
	}
	switch {
	// The environment row shares the sandbox profile's file, and an absent file
	// is always written.
	case filepath.ToSlash(it.Path) == ".codex/config.toml" && it.Name != "codex: sandbox profile":
	case strings.HasPrefix(it.Fix, fixHookInstall):
		claude := strings.HasSuffix(it.Fix, "--provider claude") ||
			it.Fix == fixHookInstall && slices.Contains(hooks.DefaultProviders(projDir), hooks.ProviderClaude)
		if claude {
			if why = hooks.ClaudeInstallBlocker(projDir); why != "" {
				return why, ""
			}
			// The install writes beside an entry it does not understand, but
			// the rows read from this file stay as they are.
			path := filepath.Join(projDir, ".claude", "settings.json")
			if raw, err := os.ReadFile(path); err == nil && strings.HasPrefix(filepath.ToSlash(it.Path), ".claude/") {
				if _, _, err := parseSettings(raw, OriginProject); err != nil {
					return ".claude/settings.json: cerne cannot read it, an entry has an unexpected type — fix it by hand", ""
				}
			}
		}
		return hooks.InstallBlocker(projDir, filepath.ToSlash(it.Path))
	case strings.HasPrefix(it.Fix, fixSkillInstall) && !strings.HasPrefix(filepath.ToSlash(it.Path), ".claude/"):
		return skills.InstallBlocker(projDir, it.Path), ""
	}
	return "", ""
}

// steps is the setup sequence: the files to repair before a command can work;
// each command once, in the order of the assets; then what no command repairs;
// then, on Codex, what cerne cannot check. blocked holds the details of the
// rows of the first group, each of them one step however many rows share it.
func steps(projDir string, p hooks.Provider, pc ProviderCoverage, blocked map[string]bool) []Step {
	var first, run, manual []Step
	add := func(to *[]Step, s Step) {
		if !slices.Contains(*to, s) {
			*to = append(*to, s)
		}
	}
	for _, it := range pc.Assets {
		switch {
		case !needsRepair(it):
		case blocked[it.Detail]:
			add(&first, Step{Kind: StepManual, Text: it.Detail, Command: it.Fix})
		case it.State != StateBroken && strings.HasPrefix(it.Fix, "cerne "):
			add(&run, Step{Kind: StepRun, Text: "run in the project", Command: it.Fix})
		default:
			text := it.Name
			if it.Detail != "" {
				text += ": " + it.Detail
			}
			manual = append(manual, Step{Kind: StepManual, Text: text, Command: it.Fix})
		}
	}
	out := slices.Concat(first, run, manual)
	if p != hooks.ProviderCodex {
		return out
	}
	todo := len(out) > 0
	out = append(out,
		Step{Kind: StepTrust, Text: "trust the project: add this table to ~/.codex/config.toml (cerne does not check it)", Command: hooks.CodexTrustSnippet(projDir)},
		Step{Kind: StepReviewHooks, Text: "inside Codex, review and trust the cerne hooks (cerne does not check it)", Command: "/hooks"},
	)
	if todo {
		out = append(out, Step{Kind: StepRestart, Text: "restart Codex so it reads the new files"})
	}
	return out
}

func consumes(it Item, provider string) bool {
	return slices.Contains(it.Consumers, provider)
}
