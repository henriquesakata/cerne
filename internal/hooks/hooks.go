// Package hooks embeds cerne's canonical Claude Code hooks and installs them
// into a project's .claude/ tree — the hook script under .claude/hooks/ plus its
// wiring in .claude/settings.json. cerne owns these; clients consume them via
// `cerne hook install` instead of maintaining divergent copies. The provenance
// reminder (F-0103) fires on decision gates and nudges the agent to register the
// external sources that shaped a decision.
package hooks

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
)

//go:embed assets/register-reference-reminder.sh assets/cerne-register-reminder.sh assets/cerne-subagent-context.sh assets/cerne-work-bind.sh assets/cerne-work-gate.sh assets/cerne-stop-closeout.sh assets/cerne-precompact.sh assets/cerne-prompt-notes.sh assets/cerne-tool-notes.sh assets/cerne-after-tool-notes.sh
var files embed.FS

const (
	// hookScript is the installed file name under .claude/hooks/.
	hookScript = "register-reference-reminder.sh"
	// hookCommand is the settings.json command that runs the installed script.
	hookCommand = `bash "$CLAUDE_PROJECT_DIR/.claude/hooks/register-reference-reminder.sh"`
	// registerScript is the SessionStart registration reminder (F-0139): the
	// feature/work/human-gates rules injected at the start of every session.
	registerScript = "cerne-register-reminder.sh"
	// registerCommand is the settings.json command that runs registerScript.
	registerCommand = `bash "$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-register-reminder.sh"`
	// subagentScript is the SubagentStart context injector (F-0150): SessionStart
	// does not fire when a subagent starts, so this script hands every spawned subagent
	// the condensed cerne rules plus the live work list. It does fire after a
	// subagent compacts, and registerScript hands that one the same text (B-0201).
	subagentScript = "cerne-subagent-context.sh"
	// subagentCommand is the settings.json command that runs subagentScript.
	subagentCommand = `bash "$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-subagent-context.sh"`
	// bindScript is the PostToolUse session→work binder (F-0151): a successful
	// `cerne work start`/`feature start` seen in a Bash call binds the session
	// to the registered id, so the work gate recognizes it.
	bindScript = "cerne-work-bind.sh"
	// bindCommand is the settings.json command that runs bindScript.
	bindCommand = `bash "$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-bind.sh"`
	// gateScript is the PreToolUse work gate (F-0151): denies Edit/Write in a
	// session with no live registration when [gates] work_gate is on (the
	// toggle is evaluated by the Go subcommand at run time).
	gateScript = "cerne-work-gate.sh"
	// gateCommand is the settings.json command that runs gateScript.
	gateCommand = `bash "$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-gate.sh"`
	// gateMatcher limits the gate to the file-editing tools.
	gateMatcher = "Edit|Write"
	// stopScript is the Stop closeout reminder (F-0171): a session ending its
	// turn with a live W-/F- binding is reminded to close or sync it.
	stopScript = "cerne-stop-closeout.sh"
	// stopCommand is the settings.json command that runs stopScript.
	stopCommand = `bash "$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-stop-closeout.sh"`
	// precompactScript is the PreCompact handoff pointer (F-0368): the
	// compaction summary keeps the bound W- and its latest HO- code.
	precompactScript = "cerne-precompact.sh"
	// precompactCommand is the settings.json command that runs precompactScript.
	precompactCommand = `bash "$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-precompact.sh"`
	// precompactMatcher covers both compaction triggers.
	precompactMatcher = "manual|auto"
	// promptNotesScript is the UserPromptSubmit notes reminder (B-0020): the
	// active notes/runbooks whose titles the prompt matches, once per session.
	promptNotesScript = "cerne-prompt-notes.sh"
	// promptNotesCommand is the settings.json command that runs promptNotesScript.
	promptNotesCommand = `bash "$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-prompt-notes.sh"`
	// toolNotesScript is the PreToolUse/Bash notes injector (F-0457): the
	// active notes whose bash: trigger matches the command about to run.
	toolNotesScript = "cerne-tool-notes.sh"
	// toolNotesCommand is the settings.json command that runs toolNotesScript.
	toolNotesCommand = `bash "$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-tool-notes.sh"`
	// toolNotesMatcher limits it to the shell tool.
	toolNotesMatcher = "Bash"
	// afterNotesScript is the PostToolUse tool-notes for Cursor's third-party
	// import (F-0457): Cursor takes context only after a tool; the script
	// leaves at once outside Cursor.
	afterNotesScript = "cerne-after-tool-notes.sh"
	// afterNotesCommand is the settings.json command that runs afterNotesScript.
	afterNotesCommand = `bash "$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-after-tool-notes.sh"`
	// afterNotesMatcher covers shell commands and edits for Cursor, and the
	// Skill tool for Claude Code's skill-call log (F-0667).
	afterNotesMatcher = "Bash|Edit|Write|Skill"
	// legacyAfterNotesMatcher is what projects installed before F-0667 carry;
	// the merge upgrades exactly it.
	legacyAfterNotesMatcher = "Bash|Edit|Write"
	// promptNotesTimeout bounds the whole hook (process start included) at the
	// host, in seconds; the lookup's own budget is far smaller.
	promptNotesTimeout = 5
)

// Status is the outcome of installing one asset.
type Status string

const (
	StatusCreated   Status = "created"
	StatusUpdated   Status = "updated"
	StatusUnchanged Status = "unchanged"
	// StatusSkipped marks an asset deliberately not installed (F-0173): the
	// slot is taken or unavailable — never clobbered. Note carries the manual
	// integration step.
	StatusSkipped Status = "skipped"
	// StatusRemoved marks a file of an older release the install deleted.
	StatusRemoved Status = "removed"
)

// Result pairs an installed asset with what Install did to it. Note, when
// set, is a human-facing hint printed after the status (e.g. the snippet to
// integrate a skipped git hook manually).
type Result struct {
	Asset  string
	Status Status
	Note   string
}

// Provider identifies an agent harness cerne can install guardrails into
// (F-0174). Claude Code is the native default; the others receive the
// equivalents their extension surfaces support, with explicit degradation
// notes for what they cannot host.
type Provider string

const (
	ProviderClaude  Provider = "claude"
	ProviderCursor  Provider = "cursor"
	ProviderCodex   Provider = "codex"
	ProviderGemini  Provider = "gemini"
	ProviderCopilot Provider = "copilot"
	ProviderDroid   Provider = "droid"
)

// providerDir maps a provider to the project directory whose presence
// auto-detects it at install time.
var providerDir = map[Provider]string{
	ProviderCursor: ".cursor",
	ProviderCodex:  ".codex",
	ProviderGemini: ".gemini",
	// Copilot lives in .github, which every repo has for Actions: detection
	// goes by its own files instead (copilotMarkers).
	ProviderCopilot: ".github",
	ProviderDroid:   ".factory",
}

// copilotMarkers are the .github entries that mean the project uses Copilot.
var copilotMarkers = []string{"copilot-instructions.md", "hooks", "skills", "agents"}

// ConfigDir is the project directory whose presence detects a non-Claude
// provider ("" for Claude Code or an unknown name).
func ConfigDir(p Provider) string { return providerDir[p] }

// agentProviders is every non-Claude provider, in display order: the one list
// the detection, the installs, the inventory and the renewal walk.
var agentProviders = []Provider{ProviderCursor, ProviderCodex, ProviderGemini, ProviderCopilot, ProviderDroid}

// AgentProviders returns every non-Claude provider, in display order.
func AgentProviders() []Provider { return append([]Provider(nil), agentProviders...) }

// DetectProviders reports the non-Claude providers whose config directory
// exists under projDir, in stable order.
func DetectProviders(projDir string) []Provider {
	var found []Provider
	for _, p := range agentProviders {
		if Detected(projDir, p) {
			found = append(found, p)
		}
	}
	return found
}

// DetectionPaths is what Detected looks for, relative to the project: a
// trailing slash asks for a directory.
func DetectionPaths(p Provider) []string {
	switch p {
	case ProviderClaude:
		return []string{".claude/"}
	case ProviderCopilot:
		var out []string
		for _, m := range copilotMarkers {
			out = append(out, ".github/"+m)
		}
		return out
	}
	if d := providerDir[p]; d != "" {
		return []string{d + "/"}
	}
	return nil
}

// Detected reports whether projDir holds one of provider p's DetectionPaths.
func Detected(projDir string, p Provider) bool {
	for _, rel := range DetectionPaths(p) {
		fi, err := os.Stat(filepath.Join(projDir, filepath.FromSlash(rel)))
		if err == nil && (fi.IsDir() || !strings.HasSuffix(rel, "/")) {
			return true
		}
	}
	return false
}

// ErrUnknownProvider is returned for a provider name outside the known set.
var ErrUnknownProvider = errors.New("unknown provider")

// Install writes each requested provider's hook assets and wiring —
// idempotently and without disturbing existing files. No providers means
// Claude Code alone (the historical behavior). It reports, per asset, whether
// it was created, updated, already current, or deliberately skipped (with the
// manual step as the note). A corrupt config file is a fail-closed error for
// Claude Code; other providers degrade to skipped, never clobbering.
func Install(projDir string, providers ...Provider) ([]Result, error) {
	return install(projDir, false, false, providers...)
}

// InstallNetwork is the explicit `cerne hook install`: Install plus the files
// that widen an agent sandbox, which a renewal must never write (F-0512 review:
// .cernerc is writable from inside the sandbox, .cursor/*.json is not; the
// Codex block in .codex/config.toml follows the same rule, F-0562). With
// network, the Codex sandbox profile also opens the whole network (no domain
// list exists, F-0484), and the Cursor sandbox allows only the remote
// backend's host.
func InstallNetwork(projDir string, network bool, providers ...Provider) ([]Result, error) {
	return install(projDir, true, network, providers...)
}

func install(projDir string, explicit, network bool, providers ...Provider) ([]Result, error) {
	if len(providers) == 0 {
		providers = []Provider{ProviderClaude}
	}
	var results []Result
	for _, p := range providers {
		var (
			rs  []Result
			err error
		)
		switch p {
		case ProviderClaude:
			rs, err = installClaude(projDir)
		case ProviderCursor:
			rs = installCursor(projDir, explicit, network)
		case ProviderCodex:
			rs = installCodex(projDir, explicit, network)
		case ProviderGemini:
			rs = installGemini(projDir)
		case ProviderCopilot:
			rs = installCopilot(projDir)
		case ProviderDroid:
			rs = installDroid(projDir)
		default:
			return nil, fmt.Errorf("%w: %q", ErrUnknownProvider, p)
		}
		if err != nil {
			return nil, err
		}
		results = append(results, rs...)
	}
	// The git hooks depend on no agent (B-0146), so they go in once per install,
	// not per provider. An explicit install writes them for any of them; a
	// renewal only with Claude Code, so it never adds them to another agent's
	// project that did not ask. Outside a repository only Claude Code reports them.
	_, isRepo := GitHooksDir(projDir)
	if slices.Contains(providers, ProviderClaude) || explicit && isRepo {
		results = append(results, installCommitTrailerGitHook(projDir), installGuardCommitMsgGitHook(projDir))
		results = append(results, InstallSyncGitHooks(projDir)...)
	}
	return results, nil
}

// installClaude is the native Claude Code installation: hook scripts under
// .claude/hooks/ and settings.json wiring.
func installClaude(projDir string) ([]Result, error) {
	var results []Result

	scriptDst := filepath.Join(projDir, ".claude", "hooks", hookScript)
	st, err := writeIfChanged(scriptDst, []byte(mustRead("assets/"+hookScript)))
	if err != nil {
		return nil, err
	}
	results = append(results, Result{Asset: hookScript, Status: st})

	registerDst := filepath.Join(projDir, ".claude", "hooks", registerScript)
	st, err = writeIfChanged(registerDst, []byte(mustRead("assets/"+registerScript)))
	if err != nil {
		return nil, err
	}
	results = append(results, Result{Asset: registerScript, Status: st})

	subagentDst := filepath.Join(projDir, ".claude", "hooks", subagentScript)
	st, err = writeIfChanged(subagentDst, []byte(mustRead("assets/"+subagentScript)))
	if err != nil {
		return nil, err
	}
	results = append(results, Result{Asset: subagentScript, Status: st})

	for _, script := range []string{bindScript, gateScript, stopScript, precompactScript, promptNotesScript, toolNotesScript, afterNotesScript} {
		dst := filepath.Join(projDir, ".claude", "hooks", script)
		st, err = writeIfChanged(dst, []byte(mustRead("assets/"+script)))
		if err != nil {
			return nil, err
		}
		results = append(results, Result{Asset: script, Status: st})
	}

	settingsDst := filepath.Join(projDir, ".claude", "settings.json")
	st, err = mergeSettingsFile(settingsDst)
	if err != nil {
		return nil, err
	}
	results = append(results, Result{Asset: "settings.json", Status: st})

	return results, nil
}

// guardHookName is the git hook slot the commit guard uses (F-0225).
const guardHookName = "commit-msg"

// guardSnippet is the one-liner a project with its own hook manager (husky,
// custom core.hooksPath) adds to integrate the guard.
const guardSnippet = `cerne guard commit-msg "$1"`

// guardMarker delimits the guard's own block inside a shared commit-msg hook,
// so a second install recognizes it instead of appending a duplicate.
const guardMarker = "# --- cerne guard (F-0225) — managed by `cerne hook install`, do not edit below ---"

// guardHookBody is the wrapper appended after guardMarker. Fail-open: with
// the cerne binary absent (or the guard command erroring for any reason
// other than a real block) the commit proceeds.
const guardHookBody = `
command -v cerne >/dev/null 2>&1 || exit 0
cerne guard commit-msg "$1"
`

// guardHookContent is the full file written into a FREE .git/hooks slot.
const guardHookContent = "#!/usr/bin/env sh\n" +
	"# commit-msg guard installed by 'cerne hook install' (F-0225). Blocks a\n" +
	"# commit citing an F-/T-/E- id still candidate/approved or already closed.\n" +
	"# Tool-managed — do not edit; fix it upstream in internal/hooks/ and\n" +
	"# re-run 'cerne hook install'.\n" +
	guardMarker + "\n" + guardHookBody

// installGuardCommitMsgGitHook writes the commit-msg guard into a project's
// .git/hooks (F-0225): a missing .git or a custom core.hooksPath is skipped
// with the manual integration snippet, same as the trailer hook. Unlike the
// trailer hook, a FOREIGN existing commit-msg hook is not skipped — the
// guard's block is appended below a marker, since letting a project's own
// husky/lefthook commit-msg hook run first is exactly what everyone wants,
// and the guard command itself is fail-open on any real infra problem.
func installGuardCommitMsgGitHook(projDir string) Result {
	return installMarkedGitHook(projDir, guardHookName, guardSnippet, guardMarker, guardHookContent, guardHookBody)
}

// installMarkedGitHook is the F-0225 slot rule for one git hook: fresh is the
// whole file for a free slot; a foreign hook keeps its content and gains
// marker + body at the end; a slot already carrying the marker is left as it
// is. Not a repo or a custom core.hooksPath is skipped with the snippet.
func installMarkedGitHook(projDir, name, snippet, marker, fresh, body string) Result {
	skipped := func(note string) Result {
		return Result{Asset: name, Status: StatusSkipped, Note: note}
	}
	hooksDir, isRepo := GitHooksDir(projDir)
	if !isRepo {
		return skipped("not a git repository — integrate manually: " + snippet)
	}
	if _, set := GitHooksPath(projDir); set {
		return skipped("custom core.hooksPath — add to your hook manager: " + snippet)
	}
	dst := filepath.Join(hooksDir, name)
	existing, err := os.ReadFile(dst)
	switch {
	case err != nil:
		if mkErr := os.MkdirAll(filepath.Dir(dst), 0o755); mkErr != nil {
			return skipped("cannot create .git/hooks: " + mkErr.Error())
		}
		if wErr := writeFileAtomic(dst, []byte(fresh), 0o755); wErr != nil {
			return skipped("cannot write hook: " + wErr.Error())
		}
		return Result{Asset: name, Status: StatusCreated}
	case strings.Contains(string(existing), marker):
		return Result{Asset: name, Status: StatusUnchanged}
	default:
		if why := appendRefusal(dst, string(existing)); why != "" {
			return skipped(why + " — add to it by hand: " + snippet)
		}
		content := string(existing)
		if !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		content += marker + "\n" + body
		if wErr := writeFileAtomic(dst, []byte(content), 0o755); wErr != nil {
			return skipped("cannot write hook: " + wErr.Error())
		}
		return Result{Asset: name, Status: StatusUpdated}
	}
}

// appendRefusal says why a block of sh must not go at the end of the foreign
// hook at dst ("" when it may, F-0545 critic): a symlink would be replaced by
// a copy, a hook git does not run (not executable) would start running, and
// another interpreter's script (Overcommit's Ruby, Python) would break.
func appendRefusal(dst, content string) string {
	if fi, err := os.Lstat(dst); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "existing hook is a symlink"
	}
	if fi, err := os.Stat(dst); err == nil && runtime.GOOS != "windows" && fi.Mode()&0o111 == 0 {
		return "existing hook is not executable"
	}
	first, _, _ := strings.Cut(content, "\n")
	f := strings.Fields(strings.TrimPrefix(first, "#!"))
	if !strings.HasPrefix(first, "#!") || len(f) == 0 {
		return "" // no interpreter named: git runs it with sh
	}
	prog := filepath.Base(f[0])
	if prog == "env" {
		prog = ""
		for _, a := range f[1:] {
			if !strings.HasPrefix(a, "-") {
				prog = filepath.Base(a)
				break
			}
		}
	}
	switch prog {
	case "sh", "bash", "dash", "ksh", "zsh", "ash":
		return ""
	}
	return "existing hook is not a shell script (" + prog + ")"
}

// syncHookNames are the git hook slots that sync the optional skills with
// the committed skills.superpowers (F-0545): post-merge for a pull that merges
// or fast-forwards, post-checkout for a checkout, a switch, a worktree add and
// the start of a rebase, post-rewrite for the end of a pull --rebase.
var syncHookNames = []string{"post-merge", "post-checkout", "post-rewrite"}

// syncSnippet is the line a project with its own hook manager adds to each
// of those slots.
const syncSnippet = "cerne skill sync-optional"

// syncMarker delimits the sync block inside a shared hook (F-0545).
const syncMarker = "# --- cerne skill sync (F-0545) — managed by `cerne hook install`, do not edit below ---"

// syncHookBody keeps the exit status of whatever ran above it (git takes a
// post-checkout's as the checkout's own) and is fail-open: without cerne on
// PATH, or with the sync failing, git ends as it would (N-0021).
const syncHookBody = `
cerne_status=$?
if command -v cerne >/dev/null 2>&1; then
	cerne skill sync-optional || true
else
	echo "cerne: not on PATH — the Superpowers skills were not synced with skills.superpowers" >&2
fi
exit $cerne_status
`

// syncHookContent is the full file written into a FREE .git/hooks slot.
const syncHookContent = "#!/usr/bin/env sh\n" +
	"# Installed by 'cerne hook install' (F-0545): makes the Superpowers-based\n" +
	"# skills match the committed skills.superpowers right at git pull/checkout,\n" +
	"# before the next agent session lists its skills. Tool-managed — do not\n" +
	"# edit; fix it upstream in internal/hooks/ and re-run 'cerne hook install'.\n" +
	syncMarker + "\n" + syncHookBody

// InstallSyncGitHooks writes the three sync hooks into the repository at
// projDir by the F-0225 slot rule, one result per slot (F-0545). Every
// failure is a skipped result: the session start still syncs the skills.
func InstallSyncGitHooks(projDir string) []Result {
	out := make([]Result, 0, len(syncHookNames))
	for _, name := range syncHookNames {
		out = append(out, installMarkedGitHook(projDir, name, syncSnippet, syncMarker, syncHookContent, syncHookBody))
	}
	return out
}

// trailerHookName is the git hook slot the commit trailer uses (F-0173).
const trailerHookName = "prepare-commit-msg"

// trailerSnippet is the one-liner a project with its own hook manager (husky,
// custom core.hooksPath, an existing hook) adds to integrate the trailer.
const trailerSnippet = `cerne hook commit-trailer "$1"`

// trailerHookContent is the wrapper written into a FREE .git/hooks slot.
const trailerHookContent = `#!/usr/bin/env sh
# prepare-commit-msg hook installed by 'cerne hook install' (F-0173). Stamps
# the 'Cerne: <id>' trailer when the project opts in ([gates] commit_trailer)
# and this machine holds exactly one live registration binding. Fail-open:
# with the cerne binary absent (or anything unexpected) the commit proceeds
# unstamped. Tool-managed — do not edit; fix it upstream in
# internal/hooks/assets/ and re-run 'cerne hook install'.

command -v cerne >/dev/null 2>&1 || exit 0
cerne hook commit-trailer "$1" 2>/dev/null || true
exit 0
`

// installCommitTrailerGitHook writes the prepare-commit-msg wrapper ONLY into
// a free slot of a plain git repo (F-0173): a missing .git, a custom
// core.hooksPath, or a foreign hook already in the slot is never touched —
// the result is skipped with the manual integration snippet as the note. The
// worst outcome of any failure here is an unstamped commit, so every error
// path degrades to skipped rather than failing the install.
func installCommitTrailerGitHook(projDir string) Result {
	skipped := func(note string) Result {
		return Result{Asset: trailerHookName, Status: StatusSkipped, Note: note}
	}
	hooksDir, isRepo := GitHooksDir(projDir)
	if !isRepo {
		return skipped("not a git repository — integrate manually: " + trailerSnippet)
	}
	if _, set := GitHooksPath(projDir); set {
		return skipped("custom core.hooksPath — add to your hook manager: " + trailerSnippet)
	}
	dst := filepath.Join(hooksDir, trailerHookName)
	existing, err := os.ReadFile(dst)
	switch {
	case err == nil && string(existing) == trailerHookContent:
		return Result{Asset: trailerHookName, Status: StatusUnchanged}
	case err == nil:
		return skipped("existing hook preserved — add to it: " + trailerSnippet)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return skipped("cannot create .git/hooks: " + err.Error())
	}
	if err := writeFileAtomic(dst, []byte(trailerHookContent), 0o755); err != nil {
		return skipped("cannot write hook: " + err.Error())
	}
	return Result{Asset: trailerHookName, Status: StatusCreated}
}

func mustRead(name string) string {
	b, err := files.ReadFile(name)
	if err != nil {
		panic("hooks: embedded file missing: " + name)
	}
	return string(b)
}

// writeIfChanged writes content to dst (creating parent dirs), reporting whether
// it was created, updated, or left unchanged (byte-identical).
func writeIfChanged(dst string, content []byte) (Status, error) {
	existing, err := os.ReadFile(dst)
	if err == nil {
		if bytes.Equal(existing, content) {
			return StatusUnchanged, nil
		}
		if err := writeFileAtomic(dst, content, 0o644); err != nil {
			return "", err
		}
		return StatusUpdated, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if err := writeFileAtomic(dst, content, 0o644); err != nil {
		return "", err
	}
	return StatusCreated, nil
}

// mergeSettingsFile folds the hook wiring into the settings.json at dst,
// preserving every other key and hook. Absent → created; already wired →
// unchanged; corrupt JSON → fail-closed error (dst untouched).
func mergeSettingsFile(dst string) (Status, error) {
	existing, err := os.ReadFile(dst)
	switch {
	case err == nil:
		merged, changed, mErr := mergeSettings(existing)
		if mErr != nil {
			return "", mErr
		}
		if !changed {
			return StatusUnchanged, nil
		}
		if err := writeFileAtomic(dst, merged, 0o644); err != nil {
			return "", err
		}
		return StatusUpdated, nil
	case os.IsNotExist(err):
		fresh, _, mErr := mergeSettings(nil)
		if mErr != nil {
			return "", mErr
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		if err := writeFileAtomic(dst, fresh, 0o644); err != nil {
			return "", err
		}
		return StatusCreated, nil
	default:
		return "", err
	}
}

// mergeSettings folds the PostToolUse/Bash hook entry and the
// env.CERNE_ACTOR=agent marker (F-0131 crit. 11) into raw Claude Code
// settings JSON (nil/empty → a fresh document). It returns the new content, a
// changed flag (false when both are already present), and an error only when
// raw is present but not valid JSON (fail-closed — the caller must not write).
//
// To keep tracked settings.json diffs honest, each entry is spliced into the
// raw bytes surgically: existing key order, indentation, and escaping are
// preserved, and only the new entry (plus a comma on the previous last
// element) is added — not the whole-file reformat a map round-trip through
// json.MarshalIndent causes. Each splice is verified to be semantically
// identical to the map-based merge; on any mismatch the whole merge falls
// back to a clean re-render (correct, just a coarser diff), so a splicing bug
// can never write invalid or wrong JSON.
func mergeSettings(raw []byte) ([]byte, bool, error) {
	root := map[string]any{}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 {
		if err := json.Unmarshal(raw, &root); err != nil {
			return nil, false, fmt.Errorf("hooks: invalid settings.json, will not overwrite: %w", err)
		}
		if root == nil { // the document is null
			return nil, false, errors.New("hooks: settings.json is not a JSON object, will not overwrite")
		}
	}

	// Detect structure + idempotency from the parsed map (this is also the
	// validity gate: an invalid document already failed above).
	hooksVal, hasHooks := root["hooks"]
	var hooksMap map[string]any
	if hasHooks {
		m, ok := hooksVal.(map[string]any)
		if !ok {
			return nil, false, errors.New(`hooks: settings.json has "hooks" with an unexpected type`)
		}
		hooksMap = m
	}
	var post []any
	hasPTU := false
	if hooksMap != nil {
		if pv, ok := hooksMap["PostToolUse"]; ok {
			arr, ok := pv.([]any)
			if !ok {
				return nil, false, errors.New(`hooks: settings.json has "PostToolUse" with an unexpected type`)
			}
			post = arr
			hasPTU = true
		}
	}
	needHook := !hookPresent(post)
	needBind := !scriptWired(post, bindScript)
	needAfterNotes := !scriptWired(post, afterNotesScript)
	needAfterMatcher := upgradeAfterMatcher(post, false)

	var pre []any
	hasPre := false
	if hooksMap != nil {
		if pv, ok := hooksMap["PreToolUse"]; ok {
			arr, ok := pv.([]any)
			if !ok {
				return nil, false, errors.New(`hooks: settings.json has "PreToolUse" with an unexpected type`)
			}
			pre = arr
			hasPre = true
		}
	}
	needGate := !scriptWired(pre, gateScript)
	needToolNotes := !scriptWired(pre, toolNotesScript)

	var sessionStart []any
	hasSS := false
	if hooksMap != nil {
		if sv, ok := hooksMap["SessionStart"]; ok {
			arr, ok := sv.([]any)
			if !ok {
				return nil, false, errors.New(`hooks: settings.json has "SessionStart" with an unexpected type`)
			}
			sessionStart = arr
			hasSS = true
		}
	}
	needRegister := !scriptWired(sessionStart, registerScript)

	var subagentStart []any
	hasSub := false
	if hooksMap != nil {
		if sv, ok := hooksMap["SubagentStart"]; ok {
			arr, ok := sv.([]any)
			if !ok {
				return nil, false, errors.New(`hooks: settings.json has "SubagentStart" with an unexpected type`)
			}
			subagentStart = arr
			hasSub = true
		}
	}
	needSubagent := !scriptWired(subagentStart, subagentScript)

	var stopArr []any
	hasStop := false
	if hooksMap != nil {
		if sv, ok := hooksMap["Stop"]; ok {
			arr, ok := sv.([]any)
			if !ok {
				return nil, false, errors.New(`hooks: settings.json has "Stop" with an unexpected type`)
			}
			stopArr = arr
			hasStop = true
		}
	}
	needStop := !scriptWired(stopArr, stopScript)

	var pcArr []any
	hasPC := false
	if hooksMap != nil {
		if sv, ok := hooksMap["PreCompact"]; ok {
			arr, ok := sv.([]any)
			if !ok {
				return nil, false, errors.New(`hooks: settings.json has "PreCompact" with an unexpected type`)
			}
			pcArr = arr
			hasPC = true
		}
	}
	needPC := !scriptWired(pcArr, precompactScript)

	var pfArr []any
	hasPF := false
	if hooksMap != nil {
		if sv, ok := hooksMap["PostToolUseFailure"]; ok {
			arr, ok := sv.([]any)
			if !ok {
				return nil, false, errors.New(`hooks: settings.json has "PostToolUseFailure" with an unexpected type`)
			}
			pfArr = arr
			hasPF = true
		}
	}
	needBindFailure := !scriptWired(pfArr, bindScript) // F-0642

	var upArr []any
	hasUP := false
	if hooksMap != nil {
		if sv, ok := hooksMap["UserPromptSubmit"]; ok {
			arr, ok := sv.([]any)
			if !ok {
				return nil, false, errors.New(`hooks: settings.json has "UserPromptSubmit" with an unexpected type`)
			}
			upArr = arr
			hasUP = true
		}
	}
	needPN := !scriptWired(upArr, promptNotesScript)

	envVal, hasEnv := root["env"]
	var envMap map[string]any
	if hasEnv {
		m, ok := envVal.(map[string]any)
		if !ok {
			return nil, false, errors.New(`hooks: settings.json has an "env" of an unexpected type`)
		}
		envMap = m
	}
	needActor := !actorPresent(envMap)

	if !needHook && !needBind && !needAfterNotes && !needAfterMatcher && !needGate && !needToolNotes && !needRegister && !needSubagent && !needStop && !needPC && !needPN && !needBindFailure && !needActor {
		return nil, false, nil
	}

	unit := detectIndentUnit(raw)

	// Fresh document: nothing to preserve, emit a clean (escape-safe) render.
	if len(trimmed) == 0 {
		fresh := map[string]any{}
		if needHook {
			fresh = withHookEntry(fresh)
		}
		if needBind {
			fresh = withMatcherEntry(fresh, "PostToolUse", "Bash", bindCommand)
		}
		if needAfterNotes {
			fresh = withMatcherEntry(fresh, "PostToolUse", afterNotesMatcher, afterNotesCommand)
		}
		if needRegister {
			fresh = withEventEntry(fresh, "SessionStart", registerCommand)
		}
		if needSubagent {
			fresh = withEventEntry(fresh, "SubagentStart", subagentCommand)
		}
		if needGate {
			fresh = withMatcherEntry(fresh, "PreToolUse", gateMatcher, gateCommand)
		}
		if needToolNotes {
			fresh = withMatcherEntry(fresh, "PreToolUse", toolNotesMatcher, toolNotesCommand)
		}
		if needStop {
			fresh = withEventEntry(fresh, "Stop", stopCommand)
		}
		if needPC {
			fresh = withMatcherEntry(fresh, "PreCompact", precompactMatcher, precompactCommand)
		}
		if needPN {
			fresh = withTimedEventEntry(fresh, "UserPromptSubmit", promptNotesCommand, promptNotesTimeout)
		}
		if needBindFailure {
			fresh = withMatcherEntry(fresh, "PostToolUseFailure", "Bash", bindCommand)
		}
		if needActor {
			fresh = withActorEntry(fresh)
		}
		out, err := marshalIndentNoHTML(fresh, "", unit)
		if err != nil {
			return nil, false, err
		}
		return append(out, '\n'), true, nil
	}

	// Surgical splice on the raw bytes, verified against the canonical merge,
	// one entry at a time (each re-parses the previous splice's output so the
	// second splice sees the first's result). Any failure at any step falls
	// back to a single clean re-render of the full expected document.
	expected := map[string]any{}
	for k, v := range root {
		expected[k] = v
	}
	if needAfterMatcher {
		upgradeAfterMatcher(post, true)
	}
	if needHook {
		expected = withHookEntry(expected)
	}
	if needBind {
		expected = withMatcherEntry(expected, "PostToolUse", "Bash", bindCommand)
	}
	if needAfterNotes {
		expected = withMatcherEntry(expected, "PostToolUse", afterNotesMatcher, afterNotesCommand)
	}
	if needRegister {
		expected = withEventEntry(expected, "SessionStart", registerCommand)
	}
	if needSubagent {
		expected = withEventEntry(expected, "SubagentStart", subagentCommand)
	}
	if needGate {
		expected = withMatcherEntry(expected, "PreToolUse", gateMatcher, gateCommand)
	}
	if needToolNotes {
		expected = withMatcherEntry(expected, "PreToolUse", toolNotesMatcher, toolNotesCommand)
	}
	if needStop {
		expected = withEventEntry(expected, "Stop", stopCommand)
	}
	if needPC {
		expected = withMatcherEntry(expected, "PreCompact", precompactMatcher, precompactCommand)
	}
	if needPN {
		expected = withTimedEventEntry(expected, "UserPromptSubmit", promptNotesCommand, promptNotesTimeout)
	}
	if needBindFailure {
		expected = withMatcherEntry(expected, "PostToolUseFailure", "Bash", bindCommand)
	}
	if needActor {
		expected = withActorEntry(expected)
	}

	cur := raw
	ok := true
	if needAfterMatcher {
		// One literal in the file means it is ours; two (a third-party entry
		// with the same matcher) go to the verified re-render instead.
		old := []byte(`"` + legacyAfterNotesMatcher + `"`)
		if bytes.Count(cur, old) == 1 {
			cur = bytes.Replace(cur, old, []byte(`"`+afterNotesMatcher+`"`), 1)
		} else {
			ok = false
		}
	}
	if ok && needHook {
		spliced, spliceOK := spliceMatcherEntry(cur, "PostToolUse", newMatcherEntry("Bash", hookCommand), hasHooks, hasPTU, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok && needBind {
		curHasHooks, curHasPTU := reDetectEvent(cur, "PostToolUse", hasHooks, hasPTU)
		spliced, spliceOK := spliceMatcherEntry(cur, "PostToolUse", newMatcherEntry("Bash", bindCommand), curHasHooks, curHasPTU, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok && needAfterNotes {
		curHasHooks, curHasPTU := reDetectEvent(cur, "PostToolUse", hasHooks, hasPTU)
		spliced, spliceOK := spliceMatcherEntry(cur, "PostToolUse", newMatcherEntry(afterNotesMatcher, afterNotesCommand), curHasHooks, curHasPTU, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok && needRegister {
		// Re-detect structure: the hook splice above may have created "hooks".
		curHasHooks, curHasSS := reDetectEvent(cur, "SessionStart", hasHooks, hasSS)
		spliced, spliceOK := spliceEventEntry(cur, "SessionStart", newEventEntry(registerCommand), curHasHooks, curHasSS, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok && needSubagent {
		// Re-detect again: the splices above may have created "hooks".
		curHasHooks, curHasSub := reDetectEvent(cur, "SubagentStart", hasHooks, hasSub)
		spliced, spliceOK := spliceEventEntry(cur, "SubagentStart", newEventEntry(subagentCommand), curHasHooks, curHasSub, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok && needGate {
		curHasHooks, curHasPre := reDetectEvent(cur, "PreToolUse", hasHooks, hasPre)
		spliced, spliceOK := spliceMatcherEntry(cur, "PreToolUse", newMatcherEntry(gateMatcher, gateCommand), curHasHooks, curHasPre, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok && needToolNotes {
		curHasHooks, curHasPre := reDetectEvent(cur, "PreToolUse", hasHooks, hasPre)
		spliced, spliceOK := spliceMatcherEntry(cur, "PreToolUse", newMatcherEntry(toolNotesMatcher, toolNotesCommand), curHasHooks, curHasPre, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok && needStop {
		curHasHooks, curHasStop := reDetectEvent(cur, "Stop", hasHooks, hasStop)
		spliced, spliceOK := spliceEventEntry(cur, "Stop", newEventEntry(stopCommand), curHasHooks, curHasStop, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok && needPC {
		curHasHooks, curHasPC := reDetectEvent(cur, "PreCompact", hasHooks, hasPC)
		spliced, spliceOK := spliceMatcherEntry(cur, "PreCompact", newMatcherEntry(precompactMatcher, precompactCommand), curHasHooks, curHasPC, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok && needPN {
		curHasHooks, curHasUP := reDetectEvent(cur, "UserPromptSubmit", hasHooks, hasUP)
		spliced, spliceOK := spliceEventEntry(cur, "UserPromptSubmit", newTimedEventEntry(promptNotesCommand, promptNotesTimeout), curHasHooks, curHasUP, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok && needBindFailure {
		curHasHooks, curHasPF := reDetectEvent(cur, "PostToolUseFailure", hasHooks, hasPF)
		spliced, spliceOK := spliceMatcherEntry(cur, "PostToolUseFailure", newMatcherEntry("Bash", bindCommand), curHasHooks, curHasPF, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok && needActor {
		spliced, spliceOK := spliceActor(cur, hasEnv, detectNewline(cur), unit)
		if !spliceOK {
			ok = false
		} else {
			cur = spliced
		}
	}
	if ok {
		var got map[string]any
		if json.Unmarshal(cur, &got) == nil && reflect.DeepEqual(got, expected) {
			return cur, true, nil
		}
	}
	// Fallback: correct but coarser diff (escaping still preserved).
	out, err := marshalIndentNoHTML(expected, "", unit)
	if err != nil {
		return nil, false, err
	}
	return append(out, '\n'), true, nil
}

// withHookEntry ensures root carries the provenance PostToolUse/Bash wiring.
// It is the canonical (key-order-agnostic) merge: used to seed a fresh
// document, to build the fallback render, and as the oracle the surgical
// splice is verified against.
func withHookEntry(root map[string]any) map[string]any {
	return withMatcherEntry(root, "PostToolUse", "Bash", hookCommand)
}

// withMatcherEntry ensures root carries a matcher-ful hook entry under the
// given event, creating the hooks object and the event array as needed.
// Canonical merge — seed, fallback render and splice oracle.
func withMatcherEntry(root map[string]any, event, matcher, command string) map[string]any {
	hooksMap, _ := root["hooks"].(map[string]any)
	if hooksMap == nil {
		hooksMap = map[string]any{}
	}
	arr, _ := hooksMap[event].([]any)
	arr = append(arr, map[string]any{
		"matcher": matcher,
		"hooks":   []any{map[string]any{"type": "command", "command": command}},
	})
	hooksMap[event] = arr
	root["hooks"] = hooksMap
	return root
}

// withEventEntry ensures root carries the wiring for a matcher-less hook event
// (SessionStart for the registration reminder F-0139, SubagentStart for the
// subagent context injector F-0150), creating the hooks object and the event
// array as needed. Canonical merge — seed, fallback render and splice oracle.
func withEventEntry(root map[string]any, event, command string) map[string]any {
	return withTimedEventEntry(root, event, command, 0)
}

// withTimedEventEntry is withEventEntry with a host-side timeout in seconds
// (0 = none).
func withTimedEventEntry(root map[string]any, event, command string, timeout int) map[string]any {
	hooksMap, _ := root["hooks"].(map[string]any)
	if hooksMap == nil {
		hooksMap = map[string]any{}
	}
	arr, _ := hooksMap[event].([]any)
	h := map[string]any{"type": "command", "command": command}
	if timeout > 0 {
		h["timeout"] = float64(timeout) // as json.Unmarshal reads it: the splice is verified with DeepEqual
	}
	arr = append(arr, map[string]any{"hooks": []any{h}})
	hooksMap[event] = arr
	root["hooks"] = hooksMap
	return root
}

// sessionEntry renders a new matcher-less event entry (fires on every session
// or subagent start) with conventional field order.
type sessionEntry struct {
	Hooks []hookCmd `json:"hooks"`
}

func newEventEntry(command string) sessionEntry {
	return newTimedEventEntry(command, 0)
}

func newTimedEventEntry(command string, timeout int) sessionEntry {
	return sessionEntry{Hooks: []hookCmd{{Type: "command", Command: command, Timeout: timeout}}}
}

// reDetectEvent re-parses cur (the output of a previous splice) and reports
// whether "hooks" and hooks.<event> now exist, falling back to the caller's
// pre-splice knowledge when cur does not parse.
func reDetectEvent(cur []byte, event string, hadHooks, hadEvent bool) (hasHooks, hasEvent bool) {
	hasHooks, hasEvent = hadHooks, hadEvent
	var curRoot map[string]any
	if json.Unmarshal(cur, &curRoot) == nil {
		hm, _ := curRoot["hooks"].(map[string]any)
		hasHooks = hm != nil
		if hm != nil {
			_, hasEvent = hm[event]
		}
	}
	return hasHooks, hasEvent
}

// spliceEventEntry returns raw with a matcher-less event entry surgically
// inserted: appended to hooks.<event> when it exists, else <event> added to
// the hooks object, else hooks added to the root. ok=false when the target
// span cannot be located (caller falls back to a render).
func spliceEventEntry(raw []byte, event string, entry sessionEntry, hasHooks, hasEvent bool, nl, unit string) ([]byte, bool) {
	entryText, err := marshalIndentNoHTML(entry, "", unit)
	if err != nil {
		return nil, false
	}
	switch {
	case hasEvent:
		start, end, empty, ok := findSpan(raw, "hooks", event)
		if !ok {
			return nil, false
		}
		return spliceArrayAppend(raw, start, end, empty, string(entryText), nl, unit), true
	case hasHooks:
		start, end, empty, ok := findSpan(raw, "hooks")
		if !ok {
			return nil, false
		}
		arrText, err := marshalIndentNoHTML([]sessionEntry{entry}, "", unit)
		if err != nil {
			return nil, false
		}
		return spliceObjectAppend(raw, start, end, empty, event, string(arrText), nl, unit), true
	default:
		start, end, empty, ok := findSpan(raw)
		if !ok {
			return nil, false
		}
		hooksText, err := marshalIndentNoHTML(map[string][]sessionEntry{event: {entry}}, "", unit)
		if err != nil {
			return nil, false
		}
		return spliceObjectAppend(raw, start, end, empty, "hooks", string(hooksText), nl, unit), true
	}
}

// actorEnvKey/actorEnvValue are the env marker `cerne hook install` writes
// (F-0131 crit. 11): CERNE_ACTOR=agent, so app.EventActor/CheckHumanGate can
// tell an agent session apart from a human terminal (which never loads this
// settings.json).
const (
	actorEnvKey   = "CERNE_ACTOR"
	actorEnvValue = "agent"
)

// withActorEntry ensures root carries env.CERNE_ACTOR=agent, creating the env
// object as needed and preserving any other env key already present.
func withActorEntry(root map[string]any) map[string]any {
	envMap, _ := root["env"].(map[string]any)
	if envMap == nil {
		envMap = map[string]any{}
	} else {
		clone := make(map[string]any, len(envMap)+1)
		for k, v := range envMap {
			clone[k] = v
		}
		envMap = clone
	}
	envMap[actorEnvKey] = actorEnvValue
	root["env"] = envMap
	return root
}

// actorPresent reports whether env already carries CERNE_ACTOR=agent — the
// idempotency check for the actor merge.
func actorPresent(envMap map[string]any) bool {
	if envMap == nil {
		return false
	}
	v, ok := envMap[actorEnvKey]
	if !ok {
		return false
	}
	s, ok := v.(string)
	return ok && s == actorEnvValue
}

// spliceActor returns raw with env.CERNE_ACTOR=agent surgically inserted:
// appended to the existing env object when present, else a new top-level env
// object added to the root. ok=false if the target span cannot be located
// (caller falls back to a render).
func spliceActor(raw []byte, hasEnv bool, nl, unit string) ([]byte, bool) {
	if hasEnv {
		start, end, empty, ok := findSpan(raw, "env")
		if !ok {
			return nil, false
		}
		valText, err := marshalIndentNoHTML(actorEnvValue, "", unit)
		if err != nil {
			return nil, false
		}
		return spliceObjectAppendRaw(raw, start, end, empty, quoteKey(actorEnvKey)+": "+string(valText), nl, unit), true
	}
	start, end, empty, ok := findSpan(raw)
	if !ok {
		return nil, false
	}
	envVal := map[string]string{actorEnvKey: actorEnvValue}
	envText, err := marshalIndentNoHTML(envVal, "", unit)
	if err != nil {
		return nil, false
	}
	return spliceObjectAppend(raw, start, end, empty, "env", string(envText), nl, unit), true
}

// spliceObjectAppendRaw is spliceObjectAppend for a caller that already
// rendered the full "key": value member text (spliceObjectAppend renders the
// value only and prefixes the key itself).
func spliceObjectAppendRaw(raw []byte, start, end int, empty bool, member, nl, unit string) []byte {
	objIndent := lineIndent(raw, start)
	memberIndent := objIndent + unit
	member = indentBlock(member, memberIndent)
	var newObj string
	if empty {
		newObj = "{" + nlify("\n"+memberIndent+member+"\n"+objIndent, nl) + "}"
	} else {
		inner := string(raw[start+1 : end-1])
		kept := strings.TrimRight(inner, " \t\r\n")
		origTrail := inner[len(kept):]
		frag := nlify(","+"\n"+memberIndent+member, nl)
		newObj = "{" + kept + frag + origTrail + "}"
	}
	return concat(raw, start, end, newObj)
}

// hookCmd and matcherEntry render the new PostToolUse entry with conventional
// field order (matcher before hooks; type before command) — a map would sort the
// keys alphabetically. Field order affects only the emitted bytes, not the
// semantic verification (which compares parsed maps).
type hookCmd struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	// Timeout is the seconds the host lets the hook run; 0 leaves its default.
	Timeout int `json:"timeout,omitempty"`
}

type matcherEntry struct {
	Matcher string    `json:"matcher"`
	Hooks   []hookCmd `json:"hooks"`
}

func newMatcherEntry(matcher, command string) matcherEntry {
	return matcherEntry{
		Matcher: matcher,
		Hooks:   []hookCmd{{Type: "command", Command: command}},
	}
}

// hookPresent reports whether any PostToolUse entry already wires our script (by
// command substring), which makes install idempotent.
func hookPresent(entries []any) bool {
	return scriptWired(entries, hookScript)
}

// upgradeAfterMatcher reports whether a PostToolUse entry of ours still has the
// matcher installs wrote before F-0667 (exactly the legacy one; a matcher the
// person edited stays) and, when set, moves it to the current matcher.
func upgradeAfterMatcher(entries []any, set bool) bool {
	found := false
	for _, e := range entries {
		m, ok := e.(map[string]any)
		if !ok || m["matcher"] != legacyAfterNotesMatcher || !scriptWired([]any{m}, afterNotesScript) {
			continue
		}
		found = true
		if set {
			m["matcher"] = afterNotesMatcher
		}
	}
	return found
}

// scriptWired reports whether any hook entry in entries already runs script
// (by command substring) — the shared idempotency check for hook wiring.
func scriptWired(entries []any, script string) bool {
	for _, e := range entries {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		hs, ok := m["hooks"].([]any)
		if !ok {
			continue
		}
		for _, h := range hs {
			hm, ok := h.(map[string]any)
			if !ok {
				continue
			}
			if cmd, ok := hm["command"].(string); ok && strings.Contains(cmd, script) {
				return true
			}
		}
	}
	return false
}

// spliceMatcherEntry returns raw with a matcher-ful event entry surgically
// inserted, choosing the insertion site from the existing structure: append to
// hooks.<event> when it exists, else add <event> to the hooks object, else add
// hooks to the root. ok=false if the target span cannot be located (caller
// falls back to a render).
func spliceMatcherEntry(raw []byte, event string, entry matcherEntry, hasHooks, hasEvent bool, nl, unit string) ([]byte, bool) {
	entryText, err := marshalIndentNoHTML(entry, "", unit)
	if err != nil {
		return nil, false
	}
	switch {
	case hasEvent:
		start, end, empty, ok := findSpan(raw, "hooks", event)
		if !ok {
			return nil, false
		}
		return spliceArrayAppend(raw, start, end, empty, string(entryText), nl, unit), true
	case hasHooks:
		start, end, empty, ok := findSpan(raw, "hooks")
		if !ok {
			return nil, false
		}
		arrText, err := marshalIndentNoHTML([]matcherEntry{entry}, "", unit)
		if err != nil {
			return nil, false
		}
		return spliceObjectAppend(raw, start, end, empty, event, string(arrText), nl, unit), true
	default:
		start, end, empty, ok := findSpan(raw)
		if !ok {
			return nil, false
		}
		hooksText, err := marshalIndentNoHTML(map[string][]matcherEntry{event: {entry}}, "", unit)
		if err != nil {
			return nil, false
		}
		return spliceObjectAppend(raw, start, end, empty, "hooks", string(hooksText), nl, unit), true
	}
}

// findSpan locates the JSON value at the given object-key path (empty path = the
// root value) and returns the byte offset of its opening delimiter (start), the
// offset just past its closing delimiter (end), and whether the container is
// empty. It walks tokens with a json.Decoder, so arbitrary whitespace is handled
// correctly. ok=false if the path is absent. raw must be valid JSON (the caller
// validates it before calling).
func findSpan(raw []byte, path ...string) (start, end int, empty, ok bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	type frame struct {
		isObj     bool
		expectKey bool // object: the next scalar token is a key, not a value
		childSeen bool // container held at least one child token
		openOff   int
		pushedKey bool // this frame appended to keyPath
	}
	var stack []frame
	var keyPath []string
	var pendingKey string // key most recently read in the innermost object
	haveTarget := false
	targetDepth := 0
	targetOpen := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, false, false
		}
		off := int(dec.InputOffset())
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{', '[':
				hasKey := false
				var key string
				if len(stack) > 0 {
					top := &stack[len(stack)-1]
					top.childSeen = true
					if top.isObj {
						key = pendingKey
						hasKey = true
					}
				}
				if hasKey {
					keyPath = append(keyPath, key)
				}
				if !haveTarget && pathEqual(keyPath, path) {
					haveTarget = true
					targetDepth = len(stack) + 1
					targetOpen = off - 1
				}
				stack = append(stack, frame{isObj: t == '{', expectKey: t == '{', openOff: off - 1, pushedKey: hasKey})
			case '}', ']':
				top := stack[len(stack)-1]
				if haveTarget && len(stack) == targetDepth {
					return targetOpen, off, !top.childSeen, true
				}
				stack = stack[:len(stack)-1]
				if top.pushedKey {
					keyPath = keyPath[:len(keyPath)-1]
				}
				if len(stack) > 0 && stack[len(stack)-1].isObj {
					stack[len(stack)-1].expectKey = true
				}
			}
		default:
			if len(stack) > 0 {
				top := &stack[len(stack)-1]
				top.childSeen = true
				if top.isObj {
					if top.expectKey {
						pendingKey, _ = tok.(string)
						top.expectKey = false
					} else {
						top.expectKey = true
					}
				}
			}
		}
	}
	return 0, 0, false, false
}

func pathEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// spliceArrayAppend appends elemText as a new last element of the array spanning
// [start,end), reusing the existing element bytes verbatim (only the previous
// last element gains a trailing comma). elemText is rendered at base indentation;
// it is re-indented to sit one unit deeper than the array's own line.
func spliceArrayAppend(raw []byte, start, end int, empty bool, elemText, nl, unit string) []byte {
	keyIndent := lineIndent(raw, start)
	elementIndent := keyIndent + unit
	block := indentBlock(elemText, elementIndent)
	var newArr string
	if empty {
		newArr = "[" + nlify("\n"+elementIndent+block+"\n"+keyIndent, nl) + "]"
	} else {
		inner := string(raw[start+1 : end-1])
		kept := strings.TrimRight(inner, " \t\r\n")
		origTrail := inner[len(kept):]
		frag := nlify(","+"\n"+elementIndent+block, nl)
		newArr = "[" + kept + frag + origTrail + "]"
	}
	return concat(raw, start, end, newArr)
}

// spliceObjectAppend inserts a "key": valueText member as the last entry of the
// object spanning [start,end), reusing existing member bytes verbatim (only the
// previous last member gains a trailing comma). valueText is rendered at base
// indentation and re-indented to the object's member level.
func spliceObjectAppend(raw []byte, start, end int, empty bool, key, valueText, nl, unit string) []byte {
	objIndent := lineIndent(raw, start)
	memberIndent := objIndent + unit
	member := quoteKey(key) + ": " + indentBlock(valueText, memberIndent)
	var newObj string
	if empty {
		newObj = "{" + nlify("\n"+memberIndent+member+"\n"+objIndent, nl) + "}"
	} else {
		inner := string(raw[start+1 : end-1])
		kept := strings.TrimRight(inner, " \t\r\n")
		origTrail := inner[len(kept):]
		frag := nlify(","+"\n"+memberIndent+member, nl)
		newObj = "{" + kept + frag + origTrail + "}"
	}
	return concat(raw, start, end, newObj)
}

// concat replaces raw[start:end) with mid.
func concat(raw []byte, start, end int, mid string) []byte {
	out := make([]byte, 0, len(raw)-(end-start)+len(mid))
	out = append(out, raw[:start]...)
	out = append(out, mid...)
	out = append(out, raw[end:]...)
	return out
}

// quoteKey renders a JSON object key (no HTML escaping).
func quoteKey(k string) string {
	b, _ := marshalIndentNoHTML(k, "", "")
	return string(b)
}

// marshalIndentNoHTML is json.MarshalIndent with HTML escaping disabled (so &, <,
// > survive as literals) and without the trailing newline json.Encoder appends.
func marshalIndentNoHTML(v any, prefix, indent string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent(prefix, indent)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// detectNewline reports the newline the file uses ("\r\n" or "\n").
func detectNewline(raw []byte) string {
	if i := bytes.IndexByte(raw, '\n'); i > 0 && raw[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// detectIndentUnit infers one indentation level from the first indented line
// (default two spaces).
func detectIndentUnit(raw []byte) string {
	for _, ln := range bytes.Split(raw, []byte("\n")) {
		ln = bytes.TrimRight(ln, "\r")
		body := bytes.TrimLeft(ln, " \t")
		if len(body) > 0 && len(body) < len(ln) {
			return string(ln[:len(ln)-len(body)])
		}
	}
	return "  "
}

// lineIndent returns the leading whitespace of the line containing byte off.
func lineIndent(raw []byte, off int) string {
	ls := bytes.LastIndexByte(raw[:off], '\n') + 1
	i := ls
	for i < len(raw) && (raw[i] == ' ' || raw[i] == '\t') {
		i++
	}
	return string(raw[ls:i])
}

// indentBlock prefixes every line after the first with indent.
func indentBlock(s, indent string) string {
	return strings.ReplaceAll(s, "\n", "\n"+indent)
}

// nlify rewrites "\n" to the file's newline (no-op for "\n").
func nlify(s, nl string) string {
	if nl == "\n" {
		return s
	}
	return strings.ReplaceAll(s, "\n", nl)
}
