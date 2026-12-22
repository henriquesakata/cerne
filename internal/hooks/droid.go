package hooks

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
)

// ─────────────────────── Droid (Factory, F-0569) ───────────────────────
//
// Droid reads Claude Code's hook shape from .factory/settings.json (R-0184):
// {matcher, hooks: [{type, command}]} per event, Claude's output envelope, its
// own tool names (Execute, Edit, Create, ApplyPatch) in the payload. Its MCP
// servers live in .factory/mcp.json (R-0186). The authoring guide shares
// Codex's .agents/skills and AGENTS.md (R-0185), see internal/skills.

// droidMCPServer is the cerne server as .factory/mcp.json wants it: the binary
// run directly, never through a shell (N-0104); stdio needs no type.
func droidMCPServer() map[string]any {
	return map[string]any{"command": "cerne", "args": []any{"mcp"}}
}

// droidHooks is every hook cerne wires for Droid. The notes after a tool go on
// PostToolUse: a PreToolUse additionalContext never reaches Droid's model.
var droidHooks = []struct{ event, matcher, invocation string }{
	{"SessionStart", "", "cerne hook session-context --format droid"},
	{"UserPromptSubmit", "", "cerne hook prompt-notes"},
	{"PreToolUse", "Edit|Create|ApplyPatch", "cerne hook work-gate --format droid"},
	{"PostToolUse", "Execute", "cerne hook bind-work --format droid"},
	{"PostToolUse", "Execute", "cerne hook provenance"},
	{"PostToolUse", "Execute|Edit|Create|ApplyPatch", "cerne hook tool-notes --after --format droid"},
	{"Stop", "", "cerne hook stop-check"},
}

func droidWanted() map[string][]map[string]any {
	w := map[string][]map[string]any{}
	for _, h := range droidHooks {
		w[h.event] = append(w[h.event], eventGroup(h.matcher, h.invocation))
	}
	return w
}

func installDroid(projDir string) []Result {
	settings := filepath.Join(projDir, ".factory", "settings.json")
	var hooksRes Result
	// In one folder Droid ranks hooks.json above settings.json (R-0184), and
	// the docs do not say whether their hooks add up: writing ours under a
	// team hooks.json could hide either side, so neither is touched.
	if _, err := os.Stat(filepath.Join(projDir, ".factory", "hooks.json")); err == nil {
		hooksRes = Result{Asset: ".factory/settings.json", Status: StatusSkipped, Note: ".factory/hooks.json exists and outranks settings.json in Droid — add the cerne entries of `cerne hook install --provider droid` to it by hand"}
	} else {
		hooksRes = mergeProviderJSON(settings, map[string]any{}, droidWanted())
		if hooksRes.Note == "" {
			hooksRes.Note = "the Droid TUI runs project hooks only in a trusted folder (droid exec does not ask)"
		}
	}
	mcpRes := mergeMCPServer("droid: mcp.json", filepath.Join(projDir, ".factory", "mcp.json"), droidMCPServer(), nil,
		`add the cerne server by hand: {"mcpServers": {"cerne": {"command": "cerne", "args": ["mcp"]}}}`, false)
	return []Result{hooksRes, mcpRes,
		{Asset: "droid: subagent-context", Status: StatusSkipped, Note: "Droid has no SubagentStart hook — subagents start without the live board"},
		{Asset: "droid: precompact", Status: StatusSkipped, Note: "PreCompact output is not validated live — the handoff code is not kept through compaction"},
		{Asset: "droid: CERNE_PROVIDER", Status: StatusSkipped, Note: "Droid exposes neither the model nor its vendor (Factory Router, own keys) — documents written from Droid record no provider"},
		{Asset: "droid: cost", Status: StatusSkipped, Note: "cerne cost reads Claude Code transcripts, Copilot CLI session logs and Codex rollouts only — Droid sessions carry no cost"},
		{Asset: "droid: wake", Status: StatusSkipped, Note: "an idle session is not woken by a channel message addressed to it (F-0491): no documented way to open a turn in it — the message waits for the next contact point"},
	}
}

// DroidHooksState reads .factory/settings.json for the cerne hooks: none is
// missing, all is ok, some (or a file that is not JSON) is divergent. An
// unreadable file fails open, as the other agents' checks do.
func DroidHooksState(projDir string) string {
	raw, err := os.ReadFile(filepath.Join(projDir, ".factory", "settings.json"))
	if os.IsNotExist(err) {
		return FileMissing
	}
	if err != nil {
		return FileOK
	}
	if !json.Valid(raw) {
		return FileDivergent
	}
	found := 0
	for _, h := range droidHooks {
		if bytes.Contains(raw, []byte(h.invocation)) {
			found++
		}
	}
	switch found {
	case 0:
		return FileMissing
	case len(droidHooks):
		return FileOK
	}
	return FileDivergent
}

// DroidMCPState compares the cerne server of .factory/mcp.json with the one
// the install writes.
func DroidMCPState(projDir string) string {
	return mcpServerState(filepath.Join(projDir, ".factory", "mcp.json"), droidMCPServer())
}
