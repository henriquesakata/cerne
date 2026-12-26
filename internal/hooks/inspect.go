package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// This file is the read-only sister of Install (F-0251): it exposes the asset
// table and per-asset drift so the harness inventory can report state without
// a second copy of what "canonical" means. Nothing here writes.

// Asset is one managed Claude Code hook capability: the script cerne installs
// under .claude/hooks/ plus the settings.json wiring that makes it fire.
type Asset struct {
	Script  string // file name under .claude/hooks/
	Command string // settings.json command line
	Event   string // hook event the wiring registers under
	Matcher string // matcher, "" for matcher-less events
}

// Assets returns the managed hook capabilities, in install order.
func Assets() []Asset {
	return []Asset{
		{Script: hookScript, Command: hookCommand, Event: "PostToolUse", Matcher: "Bash"},
		{Script: registerScript, Command: registerCommand, Event: "SessionStart"},
		{Script: subagentScript, Command: subagentCommand, Event: "SubagentStart"},
		{Script: bindScript, Command: bindCommand, Event: "PostToolUse", Matcher: "Bash"},
		{Script: bindScript, Command: bindCommand, Event: "PostToolUseFailure", Matcher: "Bash"}, // F-0642
		{Script: gateScript, Command: gateCommand, Event: "PreToolUse", Matcher: gateMatcher},
		{Script: stopScript, Command: stopCommand, Event: "Stop"},
		{Script: precompactScript, Command: precompactCommand, Event: "PreCompact", Matcher: precompactMatcher},
		{Script: promptNotesScript, Command: promptNotesCommand, Event: "UserPromptSubmit"},
		{Script: toolNotesScript, Command: toolNotesCommand, Event: "PreToolUse", Matcher: toolNotesMatcher},
		{Script: afterNotesScript, Command: afterNotesCommand, Event: "PostToolUse", Matcher: afterNotesMatcher},
	}
}

// File states reported by the inspection — the managed-artifact vocabulary of
// the harness inventory.
const (
	FileOK        = "ok"
	FileDivergent = "divergent"
	FileMissing   = "missing"
)

// ScriptState compares the installed copy of script (under .claude/hooks/)
// against the canonical embed, byte for byte — the same equality writeIfChanged
// uses, without the write.
func ScriptState(projDir, script string) string {
	canonical := []byte(mustRead("assets/" + script))
	disk, err := os.ReadFile(filepath.Join(projDir, ".claude", "hooks", script))
	switch {
	case err != nil:
		return FileMissing
	case bytes.Equal(disk, canonical):
		return FileOK
	default:
		return FileDivergent
	}
}

// GeminiHooksState reads .gemini/settings.json as CodexHooksState reads the
// Codex file.
func GeminiHooksState(projDir string) string {
	return hooksFileState(filepath.Join(projDir, ".gemini", "settings.json"), geminiWanted())
}

// GeminiEnvState is the two markers of .gemini/.env: the install appends what
// is absent, so either absence is missing.
func GeminiEnvState(projDir string) string {
	return markerState(filepath.Join(projDir, ".gemini", ".env"), FileMissing, "CERNE_ACTOR", "CERNE_PROVIDER")
}

// hooksFileState compares the hook file at path with the wanted groups, by the
// installer's own rule of presence (groupWired).
func hooksFileState(path string, wanted map[string][]map[string]any) string {
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return FileMissing
	case err != nil:
		return FileOK // unreadable fails open
	}
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return FileDivergent
	}
	events, isMap := root["hooks"].(map[string]any)
	if _, has := root["hooks"]; has && !isMap {
		return FileDivergent
	}
	total, found := 0, 0
	for event, groups := range wanted {
		arr, _ := events[event].([]any)
		for _, g := range groups {
			total++
			if groupWired(arr, g) {
				found++
			}
		}
	}
	switch found {
	case 0:
		return FileMissing
	case total:
		return FileOK
	}
	return FileDivergent
}

// markerState is ok when the file holds every marker, missing when it is
// absent, lacking when it exists without one; unreadable fails open.
func markerState(path, lacking string, markers ...string) string {
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return FileMissing
	case err != nil:
		return FileOK
	}
	for _, m := range markers {
		if !strings.Contains(string(raw), m) {
			return lacking
		}
	}
	return FileOK
}

// GitHookState is the state of one managed git hook slot.
type GitHookState struct {
	Name     string // hook slot (prepare-commit-msg, commit-msg)
	State    string // FileOK / FileMissing / FileDivergent
	Detail   string
	Path     string // file read, relative to projDir when inside it (F-0360)
	External bool   // owned by a hook manager (core.hooksPath): install skips it
}

// GitHookStates inspects the two git hook slots Install manages. A foreign
// hook without our content/marker reports divergent with the manual snippet —
// install deliberately skips it, so "reinstall" is not the whole fix. With a
// core.hooksPath the slots belong to the hook manager (F-0360): each is ok when
// the file the manager runs carries the cerne invocation, missing otherwise.
func GitHookStates(projDir string) []GitHookState {
	if hp, set := GitHooksPath(projDir); set {
		return []GitHookState{
			managedSlot(projDir, hp, trailerHookName, trailerSnippet),
			managedSlot(projDir, hp, guardHookName, guardSnippet),
		}
	}
	out := make([]GitHookState, 0, 2)
	hooksDir, isRepo := GitHooksDir(projDir)
	if !isRepo {
		return nil
	}
	if rel, err := filepath.Rel(projDir, hooksDir); err == nil && !strings.HasPrefix(rel, "..") {
		hooksDir = rel // inside the project: report relative (F-0360)
	}

	trailerRel := filepath.Join(hooksDir, trailerHookName)
	if raw, err := os.ReadFile(absIn(projDir, trailerRel)); err != nil {
		out = append(out, GitHookState{Name: trailerHookName, State: FileMissing, Path: trailerRel})
	} else if string(raw) == trailerHookContent {
		out = append(out, GitHookState{Name: trailerHookName, State: FileOK, Path: trailerRel})
	} else {
		out = append(out, GitHookState{Name: trailerHookName, State: FileDivergent, Path: trailerRel, Detail: "foreign hook in slot — integrate manually: " + trailerSnippet})
	}

	guardRel := filepath.Join(hooksDir, guardHookName)
	if raw, err := os.ReadFile(absIn(projDir, guardRel)); err != nil {
		out = append(out, GitHookState{Name: guardHookName, State: FileMissing, Path: guardRel})
	} else if strings.Contains(string(raw), guardMarker) {
		out = append(out, GitHookState{Name: guardHookName, State: FileOK, Path: guardRel})
	} else {
		out = append(out, GitHookState{Name: guardHookName, State: FileDivergent, Path: guardRel, Detail: "foreign hook in slot — integrate manually: " + guardSnippet})
	}
	return out
}

// managedSlot looks for the cerne invocation of one slot under a hook
// manager's core.hooksPath: <hooksPath>/<slot>, and for husky 9 (hooksPath
// ending in .husky/_) first .husky/<slot>, the file its runner executes.
func managedSlot(projDir, hooksPath, slot, snippet string) GitHookState {
	dir := hooksPath
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(projDir, dir)
	}
	candidates := []string{filepath.Join(dir, slot)}
	if clean := filepath.Clean(dir); filepath.Base(clean) == "_" && filepath.Base(filepath.Dir(clean)) == ".husky" {
		candidates = append([]string{filepath.Join(filepath.Dir(dir), slot)}, candidates...)
	}
	invocation, _, _ := strings.Cut(snippet, ` "$1"`)
	st := GitHookState{Name: slot, State: FileMissing, External: true,
		Detail: "core.hooksPath=" + hooksPath + " — add to your hook manager: " + snippet}
	found := ""
	for _, c := range candidates {
		raw, err := os.ReadFile(c)
		if err != nil {
			continue
		}
		if found == "" {
			found = c
		}
		if callsCerne(string(raw), invocation) {
			found, st.State, st.Detail = c, FileOK, ""
			break
		}
	}
	if found == "" {
		found = candidates[len(candidates)-1]
	}
	st.Path = found
	if rel, ok := relInside(projDir, found); ok {
		st.Path = rel
	}
	return st
}

// relInside returns path relative to root when it lies inside it, resolving
// symlinks on both sides (/var vs /private/var on macOS) when the plain paths
// disagree.
func relInside(root, path string) (string, bool) {
	inside := func(r, p string) (string, bool) {
		rel, err := filepath.Rel(r, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", false
		}
		return rel, true
	}
	if rel, ok := inside(root, path); ok {
		return rel, true
	}
	r, err1 := filepath.EvalSymlinks(root)
	p, err2 := filepath.EvalSymlinks(path)
	if err1 != nil || err2 != nil {
		return "", false
	}
	return inside(r, p)
}

// callsCerne reports whether a hook body runs the invocation on a line that is
// not a shell comment.
func callsCerne(body, invocation string) bool {
	for _, line := range strings.Split(body, "\n") {
		if t := strings.TrimSpace(line); !strings.HasPrefix(t, "#") && strings.Contains(t, invocation) {
			return true
		}
	}
	return false
}

// Stale names the managed scripts that are missing or differ from the embed
// (F-0405). Read-only; same verdict as ScriptState, except an unreadable
// script is unknown and not listed. Claude Code's scripts are looked at only where
// a renewal would write them: .claude/ is there, or no agent is (B-0172).
func Stale(projDir string) []string {
	var out []string
	var scripts []Asset
	if Detected(projDir, ProviderClaude) || len(DetectProviders(projDir)) == 0 {
		scripts = Assets()
	}
	for _, a := range scripts {
		if ScriptState(projDir, a.Script) == FileOK {
			continue
		}
		// A read error other than not-exist is unknown, not stale.
		if _, err := os.ReadFile(filepath.Join(projDir, ".claude", "hooks", a.Script)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		out = append(out, a.Script)
	}
	// Copilot's hook file is only checked when it exists: a project that never
	// installed it is not nagged (F-0444).
	if CopilotHooksState(projDir) == FileDivergent {
		out = append(out, "copilot: "+copilotHooksFile)
	}
	// Cursor's rule file is only checked when it exists (F-0526): a project
	// without .cursor/rules/cerne.mdc is not nagged.
	if CursorRuleState(projDir) == FileDivergent {
		out = append(out, "cursor: .cursor/rules/cerne.mdc")
	}
	// Droid's hooks only when some are there: a team file is not nagged (F-0569).
	if DroidHooksState(projDir) == FileDivergent {
		out = append(out, "droid: .factory/settings.json")
	}
	return out
}

func absIn(projDir, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(projDir, p)
}
