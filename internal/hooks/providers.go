package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/mcp"
)

// Provider adapters (F-0174): each install function writes the assets and
// wiring the provider's extension surface supports, per the researched
// capability matrix (R-0035 Codex, R-0036 Gemini, R-0037 Cursor). Every
// capability the surface cannot host (or that awaits live validation)
// becomes an explicit StatusSkipped result with the limitation or manual
// step as the note — degradation is reported, never silent. Unlike the
// Claude Code install, a corrupt provider config never fails the run: the
// asset degrades to skipped, because these files belong to the provider's
// user base first.

// failOpenCmd wraps a cerne hook invocation in the standard fail-open shell:
// a missing binary or a crashing hook must never break the host session.
func failOpenCmd(invocation string) string {
	return "sh -c 'command -v cerne >/dev/null 2>&1 || PATH=\"${PATH:+$PATH:}$HOME/go/bin:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin\"; command -v cerne >/dev/null 2>&1 || exit 0; " + invocation + " 2>/dev/null || true'"
}

// commandEntry is the {type, command} leaf shared by the Claude-style hook
// schemas (Claude, Codex, Gemini all nest it under {matcher?, hooks: [...]}).
func commandEntry(invocation string) map[string]any {
	return map[string]any{"type": "command", "command": failOpenCmd(invocation)}
}

// eventGroup builds one hooks.<Event> array member.
func eventGroup(matcher string, invocations ...string) map[string]any {
	var leaves []any
	for _, inv := range invocations {
		leaves = append(leaves, commandEntry(inv))
	}
	g := map[string]any{"hooks": leaves}
	if matcher != "" {
		g["matcher"] = matcher
	}
	return g
}

// decodeHookConfig reads an agent's hook file into its root and "hooks" table
// (both new for an absent file). why is set when the install has to leave the
// file as it is.
func decodeHookConfig(raw []byte, exists bool) (root, events map[string]any, why string) {
	root = map[string]any{}
	if exists {
		if err := json.Unmarshal(raw, &root); err != nil && json.Valid(raw) {
			return nil, nil, "existing file is not a JSON object — add the cerne hook entries manually"
		} else if err != nil {
			return nil, nil, "existing file is not valid JSON — add the cerne hook entries manually"
		}
		if root == nil { // the document is null
			return nil, nil, "existing file is not a JSON object — add the cerne hook entries manually"
		}
	}
	events, _ = root["hooks"].(map[string]any)
	if events == nil {
		if _, has := root["hooks"]; has {
			return nil, nil, `existing "hooks" key has an unexpected type — add the cerne hook entries manually`
		}
		events = map[string]any{}
		root["hooks"] = events
	}
	return root, events, ""
}

// mergeProviderJSON folds wanted event groups into the JSON file at path
// (creating it from base when absent). Presence is detected by invocation
// substring, so a re-run is idempotent and a hand-edited file keeps every
// byte the user wrote plus our appended entries (coarse re-marshal diff — a
// provider config is not expected to be as diff-sensitive as the tracked
// Claude settings.json). A corrupt file degrades to skipped.
func mergeProviderJSON(path string, base map[string]any, wanted map[string][]map[string]any, replaced ...hookReplacement) Result {
	asset := filepath.Base(filepath.Dir(path)) + "/" + filepath.Base(path)
	raw, err := os.ReadFile(path)
	exists := err == nil
	root, hooksVal, why := decodeHookConfig(raw, exists)
	if why != "" {
		return Result{Asset: asset, Status: StatusSkipped, Note: why}
	}
	if !exists {
		for k, v := range base {
			root[k] = v
		}
	}

	changed := !exists
	for _, r := range replaced {
		changed = replaceHooks(hooksVal, r) || changed
	}
	for event, groups := range wanted {
		arr, _ := hooksVal[event].([]any)
		for _, g := range groups {
			if groupWired(arr, g) {
				continue
			}
			arr = append(arr, g)
			changed = true
		}
		hooksVal[event] = arr
	}
	if !changed {
		return Result{Asset: asset, Status: StatusUnchanged}
	}

	out, err := marshalIndentNoHTML(root, "", "  ")
	if err != nil {
		return Result{Asset: asset, Status: StatusSkipped, Note: "cannot render config: " + err.Error()}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return Result{Asset: asset, Status: StatusSkipped, Note: "cannot create directory: " + err.Error()}
	}
	if err := writeFileAtomic(path, append(out, '\n'), 0o644); err != nil {
		return Result{Asset: asset, Status: StatusSkipped, Note: "cannot write: " + err.Error()}
	}
	if exists {
		return Result{Asset: asset, Status: StatusUpdated}
	}
	return Result{Asset: asset, Status: StatusCreated}
}

// groupWired reports whether any existing entry already carries the wanted
// group's invocation (substring match on the command). Handles both shapes:
// nested {matcher, hooks:[{command}]} (Claude/Codex/Gemini) and flat
// {command} (Cursor).
func groupWired(arr []any, wanted map[string]any) bool {
	needle, _ := wanted["command"].(string)
	if wantedLeaves, ok := wanted["hooks"].([]any); ok && len(wantedLeaves) > 0 {
		if first, ok := wantedLeaves[0].(map[string]any); ok {
			needle, _ = first["command"].(string)
		}
	}
	if needle == "" {
		return true
	}
	// The distinctive part is the cerne invocation, not the shell wrapper.
	if i := strings.Index(needle, "cerne hook"); i >= 0 {
		needle = strings.TrimSuffix(needle[i:], " 2>/dev/null || true'")
	}
	raw, _ := json.Marshal(arr)
	return strings.Contains(string(raw), needle)
}

// ─────────────────────────── Cursor (R-0037) ───────────────────────────

// cursorRules is the always-applied project rule carrying the registration
// floor (.cursor/rules/*.mdc, alwaysApply: true → injected at context start).
const cursorRules = `---
description: cerne project rules — work registration discipline
alwaysApply: true
---

` + RegisterRules + `
`

// flatCursorEntryWithMatcher builds a Cursor flat hook entry with an optional
// matcher. For events that always apply, matcher is "".
func flatCursorEntryWithMatcher(matcher, invocation string) map[string]any {
	e := map[string]any{"command": failOpenCmd(invocation)}
	if matcher != "" {
		e["matcher"] = matcher
	}
	return e
}

// isCerneManaged reports whether a Cursor flat hook entry is managed by
// cerne — its command contains "cerne hook " (regardless of the fail-open
// shell wrapper). Used to strip stale cerne entries on upgrade.
func isCerneManaged(entry map[string]any) bool {
	cmd, _ := entry["command"].(string)
	return strings.Contains(cmd, "cerne hook ")
}

// cursorWanted returns the cerne-managed entries for each Cursor event (F-0527).
// Every event cerne manages in .cursor/hooks.json is listed here.
func cursorWanted() map[string][]map[string]any {
	return map[string][]map[string]any{
		"sessionStart": {
			flatCursorEntryWithMatcher("", cursorSessionStartCmd), // what CursorHooksState looks for
		},
		"preToolUse": {
			flatCursorEntryWithMatcher("Write", "cerne hook work-gate"),
			flatCursorEntryWithMatcher("Shell", "cerne hook tool-notes"),
		},
		"postToolUse": {
			flatCursorEntryWithMatcher("Shell", "cerne hook bind-work"),
			flatCursorEntryWithMatcher("Shell", "cerne hook provenance"),
			flatCursorEntryWithMatcher("Shell|Write", "cerne hook tool-notes --after --format cursor"),
		},
		"preCompact": {
			flatCursorEntryWithMatcher("", "cerne hook precompact"),
		},
		"stop": {
			flatCursorEntryWithMatcher("", "cerne hook stop-check"),
		},
	}
}

// mergeCursorHooksJSON manages cerne's entries in <projDir>/.cursor/hooks.json
// (F-0527). For each managed event it replaces all cerne-managed entries
// (those whose command contains "cerne hook ") with the current set, prepending
// them before any third-party entries. Reports StatusUnchanged when nothing
// changed.
func mergeCursorHooksJSON(path string, wanted map[string][]map[string]any) Result {
	asset := filepath.Base(filepath.Dir(path)) + "/" + filepath.Base(path)
	raw, err := os.ReadFile(path)
	exists := err == nil
	root, hooksVal, why := decodeHookConfig(raw, exists)
	if why != "" {
		return Result{Asset: asset, Status: StatusSkipped, Note: why}
	}
	if !exists {
		root["version"] = 1
	}

	changed := !exists
	for event, newEntries := range wanted {
		arr, _ := hooksVal[event].([]any)

		// Collect third-party entries (non-cerne).
		var thirdParty []any
		for _, item := range arr {
			if m, ok := item.(map[string]any); ok && isCerneManaged(m) {
				continue
			}
			thirdParty = append(thirdParty, item)
		}

		// Build target: cerne entries first, then third-party.
		target := make([]any, 0, len(newEntries)+len(thirdParty))
		for _, e := range newEntries {
			target = append(target, any(e))
		}
		target = append(target, thirdParty...)

		// Detect change via JSON comparison (map keys sort stably in
		// json.Marshal since Go 1.12, so this round-trip is deterministic).
		oldJSON, _ := json.Marshal(arr)
		newJSON, _ := json.Marshal(target)
		if !bytes.Equal(oldJSON, newJSON) {
			changed = true
		}
		hooksVal[event] = target
	}

	if !changed {
		return Result{Asset: asset, Status: StatusUnchanged}
	}
	out, err := marshalIndentNoHTML(root, "", "  ")
	if err != nil {
		return Result{Asset: asset, Status: StatusSkipped, Note: "cannot render config: " + err.Error()}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return Result{Asset: asset, Status: StatusSkipped, Note: "cannot create directory: " + err.Error()}
	}
	if err := writeFileAtomic(path, append(out, '\n'), 0o644); err != nil {
		return Result{Asset: asset, Status: StatusSkipped, Note: "cannot write: " + err.Error()}
	}
	if exists {
		return Result{Asset: asset, Status: StatusUpdated}
	}
	return Result{Asset: asset, Status: StatusCreated}
}

func installCursor(projDir string, explicit, network bool) []Result {
	var results []Result

	rulesDst := filepath.Join(projDir, ".cursor", "rules", "cerne.mdc")
	st, err := writeIfChanged(rulesDst, []byte(cursorRules))
	if err != nil {
		results = append(results, Result{Asset: "cursor: rules/cerne.mdc", Status: StatusSkipped, Note: err.Error()})
	} else {
		results = append(results, Result{Asset: "cursor: rules/cerne.mdc", Status: st})
	}

	// F-0527: full standalone hook set — all events natively in .cursor/hooks.json.
	results = append(results, mergeCursorHooksJSON(
		filepath.Join(projDir, ".cursor", "hooks.json"),
		cursorWanted(),
	))
	if explicit { // never on a renewal: see InstallNetwork
		results = append(results, installCursorSandbox(projDir, network, false), cursorMCP(projDir))
	}

	// Not installed: reported, with their reason, never silent.
	results = append(results,
		Result{Asset: "cursor: CERNE_ACTOR", Status: StatusSkipped, Note: "nothing to install: Cursor marks its agent shells with CURSOR_AGENT=1 (seen in Cursor 3.25.6, undocumented), which cerne's human gates read as an agent (F-0428)"},
		Result{Asset: "cursor: subagent-context", Status: StatusSkipped, Note: "subagentStart output has no additional_context — subagents start without the live board"},
		Result{Asset: "cursor: prompt-notes", Status: StatusSkipped, Note: "notes matching the prompt are only injected on Claude Code (UserPromptSubmit); no verified equivalent prompt-submit event that adds context is wired here (B-0020)"},
		Result{Asset: "cursor: wake", Status: StatusSkipped, Note: "an idle session is not woken by a channel message addressed to it (F-0491): no documented way to open a turn in it — the message waits for the next contact point"},
	)
	return results
}

// ─────────────────────────── Codex (R-0035) ───────────────────────────

// CodexEnvFragment opts the project's Codex sessions into CERNE_ACTOR=agent
// so cerne's human gates recognize them (shell_environment_policy, R-0035),
// and declares CERNE_PROVIDER for the documents they write (F-0375): openai is
// Codex's default provider; no CERNE_MODEL, which Codex does not expose.
const CodexEnvFragment = `# cerne (F-0174): human gates recognize agent sessions; F-0375: documents record their provider.
[shell_environment_policy]
set = { CERNE_ACTOR = "agent", CERNE_PROVIDER = "openai" }
`

// hookReplacement is a cerne invocation that changed: olds are the exact
// commands that ran it before, invocation is what runs now.
type hookReplacement struct {
	olds       []string
	invocation string
}

// codexStop is the Codex Stop hook before and since B-0145: the two commands
// releases wrote (v0.4.0 to v0.11.0, then v0.12.0 to v0.20.6) and the bare
// one, which left beside the new hook would silence it. Literals, so a later
// change of failOpenCmd does not forget them. Any other command is the
// person's.
var codexStop = hookReplacement{
	olds: []string{
		"sh -c 'command -v cerne >/dev/null 2>&1 || exit 0; cerne hook stop-check 2>/dev/null || true'",
		"sh -c 'command -v cerne >/dev/null 2>&1 || PATH=\"${PATH:+$PATH:}$HOME/go/bin:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin\"; command -v cerne >/dev/null 2>&1 || exit 0; cerne hook stop-check 2>/dev/null || true'",
		"cerne hook stop-check",
	},
	invocation: "cerne hook stop-check --format codex",
}

// replaceHooks rewrites, where it sits, each hook whose command is one of
// r.olds, and keeps one hook per event with the new command.
// mergeProviderJSON only appends, so without it a changed invocation would
// leave the old hook beside the new one. It reports whether it changed
// anything.
func replaceHooks(events map[string]any, r hookReplacement) (changed bool) {
	current := failOpenCmd(r.invocation)
	for event, v := range events {
		groups, _ := v.([]any)
		kept, seen := groups[:0:0], false
		for _, g := range groups {
			m, _ := g.(map[string]any)
			leaves, _ := m["hooks"].([]any)
			keptLeaves := leaves[:0:0]
			for _, l := range leaves {
				leaf, _ := l.(map[string]any)
				cmd, _ := leaf["command"].(string)
				if slices.Contains(r.olds, cmd) {
					leaf["command"], cmd, changed = current, current, true
				}
				if cmd == current {
					if seen {
						changed = true
						continue
					}
					seen = true
				}
				keptLeaves = append(keptLeaves, l)
			}
			if len(keptLeaves) < len(leaves) {
				if len(keptLeaves) == 0 {
					continue
				}
				m["hooks"] = keptLeaves
			}
			kept = append(kept, g)
		}
		if len(kept) < len(groups) {
			events[event] = kept
		}
	}
	return changed
}

// codexWanted is what cerne wires in .codex/hooks.json: the install writes it
// and CodexHooksState reads it.
func codexWanted() map[string][]map[string]any {
	return map[string][]map[string]any{
		"SessionStart": {eventGroup("", "cerne hook session-context --format codex")},
		// F-0491: Codex documents additionalContext on UserPromptSubmit, in
		// Claude Code's envelope (R-0035): the channel and the prompt notes.
		"UserPromptSubmit": {eventGroup("", "cerne hook prompt-notes")},
		"PreToolUse": {
			eventGroup("Edit|Write", "cerne hook work-gate"),
			eventGroup("Bash", "cerne hook tool-notes --format codex"), // F-0457
		},
		"PostToolUse": {
			eventGroup("Bash", "cerne hook bind-work"),
			eventGroup("Bash", "cerne hook provenance"),
		},
		"Stop": {eventGroup("", codexStop.invocation)},
		// F-0660: Codex hands a PreCompact hook's output to neither the
		// summary nor the model, so this one only records; the resume is the
		// SessionStart above, which also fires for source=compact.
		"PreCompact": {eventGroup("", "cerne hook precompact --format codex")},
		// F-0661: a subagent gets the rules and its parent's work as a
		// developer message of its own; the parent's SessionStart never
		// reaches it.
		"SubagentStart": {eventGroup("", "cerne hook subagent-context --format codex")},
	}
}

func installCodex(projDir string, explicit, network bool) []Result {
	var results []Result

	r := mergeProviderJSON(
		filepath.Join(projDir, ".codex", "hooks.json"),
		map[string]any{},
		codexWanted(),
		codexStop,
	)
	if r.Note == "" {
		r.Note = "requires a trusted project (projects.<path>.trust_level) and per-hook trust review (/hooks)"
	}
	results = append(results, r)

	envDst := filepath.Join(projDir, ".codex", "config.toml")
	results = append(results, ensureLineFile(envDst, "codex: config.toml (CERNE_ACTOR, CERNE_PROVIDER)", "CERNE_PROVIDER", CodexEnvFragment, false))

	if explicit { // never on a renewal: see InstallNetwork (F-0562)
		results = append(results, installCodexSandbox(projDir, network, false)...)
	}

	results = append(results, Result{Asset: "codex: wake", Status: StatusSkipped, Note: "an idle session is not woken by a channel message addressed to it (F-0491): only the app-server connection's owner starts a turn, and cerne does not own the TUI's — the message waits for the next contact point"})
	return results
}

// ─────────────────────────── Gemini (R-0036) ───────────────────────────

// geminiWanted is what cerne wires in .gemini/settings.json.
func geminiWanted() map[string][]map[string]any {
	return map[string][]map[string]any{
		"SessionStart": {eventGroup("", "cerne hook session-context --format gemini")},
		"BeforeTool":   {eventGroup("write_file|replace", "cerne hook work-gate --format gemini")},
		"AfterTool": {
			eventGroup("run_shell_command", "cerne hook bind-work --format gemini"),
			eventGroup("run_shell_command|write_file|replace", "cerne hook tool-notes --after --format gemini"), // F-0457
		},
	}
}

func installGemini(projDir string) []Result {
	var results []Result

	results = append(results, mergeProviderJSON(
		filepath.Join(projDir, ".gemini", "settings.json"),
		map[string]any{},
		geminiWanted(),
	))

	envDst := filepath.Join(projDir, ".gemini", ".env")
	results = append(results, ensureLineFile(envDst, "gemini: .env (CERNE_ACTOR)", "CERNE_ACTOR",
		"# cerne (F-0174): human gates recognize agent sessions.\nCERNE_ACTOR=agent\n", true))
	// F-0375: the provider of the documents Gemini writes; Gemini CLI exposes
	// no model to the shell, so no CERNE_MODEL.
	results = append(results, ensureLineFile(envDst, "gemini: .env (CERNE_PROVIDER)", "CERNE_PROVIDER",
		"# cerne (F-0375): documents record their provider.\nCERNE_PROVIDER=google\n", true))

	results = append(results,
		Result{Asset: "gemini: stop-closeout", Status: StatusSkipped, Note: "AfterAgent deny+reason forces a retry (stronger than advisory) — deferred pending live validation; the end-of-turn incomplete card reminder waits with it"},
		Result{Asset: "gemini: lifecycle/provenance reminders", Status: StatusSkipped, Note: "AfterTool context envelope pending live validation"},
		Result{Asset: "gemini: subagent-context", Status: StatusSkipped, Note: "subagents are a preview feature — hook reach unvalidated"},
		Result{Asset: "gemini: prompt-notes", Status: StatusSkipped, Note: "notes matching the prompt are only injected on Claude Code (UserPromptSubmit); no verified equivalent prompt-submit event that adds context is wired here (B-0020)"},
		Result{Asset: "gemini: wake", Status: StatusSkipped, Note: "an idle session is not woken by a channel message addressed to it (F-0491): no documented way to open a turn in it — the message waits for the next contact point"},
	)
	return results
}

// ensureLineFile guarantees a config file carries a marker (e.g. CERNE_ACTOR):
// absent file → created with content; marker present → unchanged; marker
// absent → appended when appendable, otherwise skipped with the manual step.
func ensureLineFile(path, asset, marker, content string, appendable bool) Result {
	raw, err := os.ReadFile(path)
	switch {
	case err == nil && strings.Contains(string(raw), marker):
		return Result{Asset: asset, Status: StatusUnchanged}
	case err == nil && appendable:
		out := string(raw)
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		if wErr := writeFileAtomic(path, []byte(out+content), 0o644); wErr != nil {
			return Result{Asset: asset, Status: StatusSkipped, Note: "cannot write: " + wErr.Error()}
		}
		return Result{Asset: asset, Status: StatusUpdated}
	case err == nil:
		return Result{Asset: asset, Status: StatusSkipped, Note: "file exists — add manually:\n" + content}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return Result{Asset: asset, Status: StatusSkipped, Note: "cannot create directory: " + err.Error()}
	}
	if err := writeFileAtomic(path, []byte(content), 0o644); err != nil {
		return Result{Asset: asset, Status: StatusSkipped, Note: "cannot write: " + err.Error()}
	}
	return Result{Asset: asset, Status: StatusCreated}
}

// ─────────────────────────── Copilot (F-0444) ───────────────────────────

// copilotHooksFile is cerne's own hook file; other files under .github/hooks/
// belong to the team and are never read or touched.
const copilotHooksFile = ".github/hooks/cerne.json"

// copilotEntry builds one flat Copilot hook entry: bash and powershell are both
// fail-open (the cloud agent honors bash only), and the env block declares the
// agent actor and the document provider.
func copilotEntry(matcher, invocation string) map[string]any {
	return copilotEntryFor(false, matcher, invocation)
}

// copilotEntryFor is copilotEntry for the project file (plugin false) or for
// the plugin's hooks file (plugin true): the plugin marks its processes with
// CERNE_PLUGIN=copilot so the hooks can yield to a project install (F-0626).
func copilotEntryFor(plugin bool, matcher, invocation string) map[string]any {
	e := map[string]any{
		"type":       "command",
		"bash":       failOpenCmd(invocation),
		"powershell": "if (Get-Command cerne -ErrorAction SilentlyContinue) { " + invocation + " 2>$null }; exit 0",
		"env":        map[string]any{"CERNE_ACTOR": "agent", "CERNE_PROVIDER": "copilot"},
	}
	if plugin {
		e["env"].(map[string]any)["CERNE_PLUGIN"] = "copilot"
	}
	if matcher != "" {
		e["matcher"] = matcher
	}
	return e
}

// copilotNoBinaryHint is the SessionStart hint when the cerne CLI is missing;
// the same text as .claude-plugin/run.sh, which a test keeps in step. It holds
// no single quote: it is spliced inside sh -c '…'.
const copilotNoBinaryHint = "cerne plugin: the cerne CLI is not installed. Install it with `brew install henriquesakata/tap/cerne` (macOS/Linux) or, on Windows, `irm https://raw.githubusercontent.com/henriquesakata/cerne/main/install.ps1 | iex`; other ways: https://github.com/henriquesakata/cerne/blob/main/INSTALL.md"

// errFailOpenShape: failOpenCmd no longer ends in the exit the hint replaces.
var errFailOpenShape = errors.New("fail-open command changed shape")

// copilotHintEntry is the plugin's SessionStart entry: the usual fail-open
// command, but a missing binary prints the hint as additionalContext, once per
// session and only in a cerne project (.cernerc).
func copilotHintEntry(invocation string) (map[string]any, error) {
	e := copilotEntryFor(true, "", invocation)
	hint, err := marshalIndentNoHTML(map[string]string{"additionalContext": copilotNoBinaryHint}, "", "")
	if err != nil {
		return nil, err
	}
	bash := e["bash"].(string)
	const exit = "|| exit 0; "
	if strings.Count(bash, exit) != 1 {
		return nil, errFailOpenShape
	}
	// '\'' closes and reopens the sh -c quote, so the JSON and its backticks stay literal.
	say := `|| { [ -f .cernerc ] && printf '\''%s\n'\'' '\''` + string(hint) + `'\''; exit 0; }; `
	e["bash"] = strings.Replace(bash, exit, say, 1)
	e["powershell"] = "if (Get-Command cerne -ErrorAction SilentlyContinue) { " + invocation + " 2>$null } elseif (Test-Path .cernerc) { '" + string(hint) + "' }; exit 0"
	return e, nil
}

// copilotEditTools is the matcher of Copilot's file edits, by the raw toolName
// of the camelCase payload: create, edit (Claude models) and apply_patch (GPT
// models, which edit only by patch). A view has a path too and is not one.
const copilotEditTools = "create|edit|apply_patch"

// copilotHooksBytes is the exact content of .github/hooks/cerne.json: the
// camelCase event names the Copilot hook reference documents (F-0625).
func copilotHooksBytes() ([]byte, error) { return copilotHooksDoc(false) }

// CopilotPluginHooks is the content of com.github.copilot/hooks/hooks.json:
// the project file's hooks from the same source, in plugin mode (F-0626).
func CopilotPluginHooks() ([]byte, error) { return copilotHooksDoc(true) }

func copilotHooksDoc(plugin bool) ([]byte, error) {
	copilotEntry := func(matcher, invocation string) map[string]any { return copilotEntryFor(plugin, matcher, invocation) }
	start := copilotEntry("", "cerne hook session-context --format copilot")
	if plugin {
		var err error
		if start, err = copilotHintEntry("cerne hook session-context --format copilot"); err != nil {
			return nil, err
		}
	}
	doc := map[string]any{
		"version": 1,
		"hooks": map[string]any{
			"sessionStart": []any{start},
			"preToolUse":   []any{copilotEntry(copilotEditTools, "cerne hook work-gate --format copilot")},
			"postToolUse": []any{
				copilotEntry("bash", "cerne hook bind-work --format copilot"),
				copilotEntry("bash", "cerne hook provenance --format copilot"),
				copilotEntry("bash", "cerne hook tool-notes --after --format copilot"),           // F-0457
				copilotEntry(copilotEditTools, "cerne hook tool-notes --after --format copilot"), // F-0457
			},
			"agentStop": []any{copilotEntry("", "cerne hook stop-check --format copilot")},
			// Probed to reach the model on CLI 1.0.128 and app 1.8.0 (2026-12-16, F-0631).
			"userPromptSubmitted": []any{copilotEntry("", "cerne hook prompt-notes --format copilot")},
			"preCompact":          []any{copilotEntry("", "cerne hook precompact --format copilot")},
			"subagentStart":       []any{copilotEntry("", "cerne hook subagent-context --format copilot")},
		},
	}
	out, err := marshalIndentNoHTML(doc, "", "  ")
	return append(out, '\n'), err
}

func installCopilot(projDir string) []Result {
	asset := "copilot: hooks/cerne.json"
	dst := filepath.Join(projDir, filepath.FromSlash(copilotHooksFile))
	out, err := copilotHooksBytes()
	if err != nil {
		return []Result{{Asset: asset, Status: StatusSkipped, Note: "cannot render config: " + err.Error()}}
	}
	// The file is cerne's, rewritten whole — unless an existing one is not JSON,
	// which the user may be mid-edit on: leave it (fail-closed, F-0174).
	if raw, rErr := os.ReadFile(dst); rErr == nil && !json.Valid(raw) {
		return []Result{{Asset: asset, Status: StatusSkipped, Note: "existing file is not valid JSON — fix or delete it, then rerun"}}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return []Result{{Asset: asset, Status: StatusSkipped, Note: "cannot create directory: " + err.Error()}}
	}
	st, err := writeIfChanged(dst, out)
	r := Result{Asset: asset, Status: st}
	if st == StatusUpdated {
		r.Note = "cerne-managed file rewritten whole — local edits are not kept; put team hooks in their own file under .github/hooks/"
	}
	if err != nil {
		r = Result{Asset: asset, Status: StatusSkipped, Note: "cannot write: " + err.Error()}
	}
	mcpRes, block := copilotMCP(projDir)
	res := []Result{r, mcpRes}
	if t, ok := copilotTrustResult(projDir); ok { // F-0638
		res = append(res, t)
	}
	return append(res,
		Result{Asset: "copilot: cloud agent MCP", Status: StatusSkipped, Note: "the cloud agent does not read .mcp.json and starts without the cerne binary — run 'cerne hook install --provider copilot --cloud' to write .github/workflows/copilot-setup-steps.yml and print this block with the env the cloud needs:\n" + block},
		installCopilotExtension(projDir),
	)
}

// copilotTrustResult is the install line about the folder trust (F-0638): the
// Copilot skips the repository hooks until it trusts the folder. No line when
// the folder is trusted. Read-only: the person decides to trust.
func copilotTrustResult(projDir string) (Result, bool) {
	home, _ := os.UserHomeDir()
	state, cfg := CopilotTrust(projDir, CopilotHomeDir(home))
	r := Result{Asset: "copilot: folder trust", Status: StatusSkipped}
	switch state {
	case TrustUntrusted:
		r.Note = "Copilot does not list " + projDir + " in trustedFolders (" + cfg + "), so it skips the hooks installed here until the folder is trusted — " + CopilotTrustFix()
	case TrustUnknown:
		r.Note = "cannot read trustedFolders from " + cfg + ": Copilot asks to trust the folder in its first session, and only a permanent trust makes the app run the repository hooks — " + CopilotTrustFix()
	default:
		return r, false
	}
	return r, true
}

// copilotMCPServer is the cerne server as Copilot's .mcp.json wants it: the
// CLI requires the explicit tools list (F-0444), the reading and the write
// tools (F-0530).
func copilotMCPServer() map[string]any {
	return copilotMCPServerWith(append(append([]string(nil), mcp.ToolNames...), mcp.WriteToolNames...))
}

func copilotMCPServerWith(names []string) map[string]any {
	tools := make([]any, len(names))
	for i, n := range names {
		tools[i] = n
	}
	return map[string]any{"type": "stdio", "command": "cerne", "args": []any{"mcp"}, "tools": tools}
}

// copilotMCP merges the cerne server into the root .mcp.json; it returns the
// result and the JSON block for the repository settings (the cloud agent's only
// MCP source). An entry an older release wrote is replaced: it is cerne's own,
// not a server the user declared (copilotOwnEntry).
func copilotMCP(projDir string) (Result, string) {
	server := copilotMCPServer()
	blockRaw, _ := marshalIndentNoHTML(map[string]any{"mcpServers": map[string]any{"cerne": server}}, "", "  ")
	r := mergeMCPServer("copilot: .mcp.json", filepath.Join(projDir, ".mcp.json"), server, copilotOwnEntry, "add the cerne server by hand (block below)", false)
	if r.Status == StatusCreated || r.Status == StatusUpdated {
		r.Note = "cerne server (reads, and writes notes, references and runbooks), also read by Claude Code from this file"
	}
	return r, string(blockRaw)
}

// copilotOwnEntry reports whether cur is an entry some cerne release wrote:
// the stdio server `cerne mcp` naming only tools cerne serves. Each release
// added tools, so an older entry names fewer of them (B-0118: 0.17.6 had no
// gaps). `--read-only` or a tool cerne never served is the user's choice
// (F-0530 crit. 8), and the entry stays.
func copilotOwnEntry(cur any) bool {
	m, ok := cur.(map[string]any)
	if !ok || len(m) != 4 || m["type"] != "stdio" || m["command"] != "cerne" || !reflect.DeepEqual(m["args"], []any{"mcp"}) {
		return false
	}
	tools, ok := m["tools"].([]any)
	if !ok || len(tools) == 0 {
		return false
	}
	known := map[string]bool{}
	for _, n := range append(append([]string(nil), mcp.ToolNames...), mcp.WriteToolNames...) {
		known[n] = true
	}
	for _, t := range tools {
		if s, ok := t.(string); !ok || !known[s] {
			return false
		}
	}
	return true
}

// decodeObject reads a JSON object keeping each number as written
// (json.Number): a float64 round trip changes a large integer on rewrite.
// Anything but exactly one object is not ok.
func decodeObject(raw []byte) (map[string]any, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var root map[string]any
	if dec.Decode(&root) != nil || root == nil || dec.Decode(&struct{}{}) != io.EOF {
		return nil, false
	}
	return root, true
}

// mergeMCPServer merges server as mcpServers.cerne into the JSON file at path,
// keeping every other server and key (Copilot F-0444, Cursor F-0512). A cerne
// entry replaces accepts (an older form cerne wrote; nil for none) is
// updated; any other different cerne entry or an unreadable file stays
// untouched, reported skipped with manual, the step to do by hand.
func mergeMCPServer(asset, path string, server map[string]any, replaces func(any) bool, manual string, dry bool) Result {
	skip := func(note string) Result { return Result{Asset: asset, Status: StatusSkipped, Note: note} }
	root := map[string]any{}
	raw, err := os.ReadFile(path)
	exists := err == nil
	if exists {
		var ok bool
		if root, ok = decodeObject(raw); !ok {
			return skip("existing file is not valid JSON — " + manual)
		}
	} else if !os.IsNotExist(err) {
		return skip("cannot read: " + err.Error())
	}
	servers, _ := root["mcpServers"].(map[string]any)
	if servers == nil {
		if _, has := root["mcpServers"]; has {
			return skip(`existing "mcpServers" key has an unexpected type — ` + manual)
		}
		servers = map[string]any{}
		root["mcpServers"] = servers
	}
	if cur, has := servers["cerne"]; has {
		// Compare through JSON so both sides carry the same dynamic types.
		same := func(m map[string]any) bool {
			raw, _ := json.Marshal(m)
			want, _ := decodeObject(raw)
			return reflect.DeepEqual(cur, any(want))
		}
		if same(server) {
			return Result{Asset: asset, Status: StatusUnchanged}
		}
		if replaces == nil || !replaces(cur) {
			return skip(`a different "cerne" server is already declared — left as is; ` + manual)
		}
	}
	servers["cerne"] = server
	out, err := marshalIndentNoHTML(root, "", "  ")
	if err != nil {
		return skip("cannot render config: " + err.Error())
	}
	if dry {
		return Result{Asset: asset, Status: StatusUpdated}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return skip("cannot create directory: " + err.Error())
	}
	if err := writeFileAtomic(path, append(out, '\n'), 0o644); err != nil {
		return skip("cannot write: " + err.Error())
	}
	if exists {
		return Result{Asset: asset, Status: StatusUpdated}
	}
	return Result{Asset: asset, Status: StatusCreated}
}

// mcpServerState compares mcpServers.cerne of the JSON file at path with
// server: absent file or entry is missing, a file that is not JSON or another
// entry is divergent, an unreadable file fails open (ok).
func mcpServerState(path string, server map[string]any) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return FileMissing
		}
		return FileOK
	}
	var doc struct {
		Servers map[string]any `json:"mcpServers"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return FileDivergent
	}
	cur, has := doc.Servers["cerne"]
	if !has {
		return FileMissing
	}
	var want any
	wantRaw, _ := json.Marshal(server)
	_ = json.Unmarshal(wantRaw, &want)
	if reflect.DeepEqual(cur, want) {
		return FileOK
	}
	return FileDivergent
}
