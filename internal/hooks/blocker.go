package hooks

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// This file answers, without writing, whether an install would leave a file as
// it is (F-0662): a command is only offered as a repair when it repairs. Every
// answer comes from the installer's own refusal rules.

// ClaudeInstallBlocker says why `cerne hook install` would fail for Claude Code
// ("" when it would not): a settings.json it will not overwrite fails the whole
// install.
func ClaudeInstallBlocker(projDir string) string {
	raw, err := os.ReadFile(filepath.Join(projDir, ".claude", "settings.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err == nil {
		_, _, err = mergeSettings(raw)
	}
	if err == nil {
		return ""
	}
	return ".claude/settings.json: " + strings.TrimPrefix(err.Error(), "hooks: ")
}

// InstallBlocker says why `cerne hook install` would leave the project file rel
// as it is, naming the file at fault, and what to paste when there is something
// to paste. Both empty when the install writes it.
func InstallBlocker(projDir, rel string) (why, paste string) {
	path := filepath.Join(projDir, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	mcpSkip := func(server map[string]any, replaces func(any) bool) string {
		return mergeMCPServer(rel, path, server, replaces, "edit it by hand", true).skipNote()
	}
	var note string
	switch rel {
	case ".factory/settings.json":
		if _, err := os.Stat(filepath.Join(projDir, ".factory", "hooks.json")); err == nil {
			return ".factory/hooks.json exists and outranks settings.json in Droid: add the cerne hooks to it by hand", ""
		}
		_, _, note = decodeHookConfig(raw, err == nil)
	case ".codex/hooks.json", ".gemini/settings.json", ".cursor/hooks.json":
		_, _, note = decodeHookConfig(raw, err == nil)
		// The install writes beside an entry it does not understand, but
		// CursorHooksState cannot read the file with it.
		if note == "" && err == nil && rel == ".cursor/hooks.json" {
			if _, err := cursorHookEvents(raw); err != nil {
				note = "cerne cannot read it, an entry has an unexpected type — fix it by hand"
			}
		}
	case copilotHooksFile:
		if err == nil && !json.Valid(raw) {
			note = "existing file is not valid JSON — fix or delete it"
		}
	case ".mcp.json":
		// The Copilot install stops at a hook file it leaves alone.
		if why, _ := InstallBlocker(projDir, copilotHooksFile); why != "" {
			return why, ""
		}
		note = mcpSkip(copilotMCPServer(), copilotOwnEntry)
	case ".cursor/mcp.json":
		note = mcpSkip(cursorMCPServer(), nil)
	case ".factory/mcp.json":
		note = mcpSkip(droidMCPServer(), nil)
	case ".cursor/sandbox.json":
		// The note ends with the block to merge, on the lines after it.
		why, paste, _ = strings.Cut(installCursorSandbox(projDir, false, true).skipNote(), "\n")
		if why == "" {
			return "", ""
		}
		return rel + ": " + strings.TrimSuffix(why, ":"), paste
	case ".codex/config.toml":
		return CodexSandboxByHand(projDir)
	}
	if note == "" {
		return "", ""
	}
	return rel + ": " + note, ""
}

// skipNote is the reason of a skipped result, "" for any other.
func (r Result) skipNote() string {
	if r.Status != StatusSkipped {
		return ""
	}
	return r.Note
}
