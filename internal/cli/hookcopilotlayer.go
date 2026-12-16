package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/spf13/cobra"
)

// The Copilot also runs the cerne hooks of .claude/settings.json, so a surface
// that loads .github/hooks fires every event twice, with different payloads
// and no call id in common (F-0625). The session's "Copilot layer is live"
// marker settles it: any --format copilot call writes it, and from then on the
// same hook reached through the .claude layer exits before any effect. A
// surface that loads no .github/hooks never writes it, and its .claude layer
// stays the one that records — but, since Copilot ignores that output, marks
// nothing as delivered (copilotRunsClaudeHooks).

const (
	// copilotLiveSubdir holds one empty file per session whose Copilot layer ran.
	copilotLiveSubdir = "copilot-live"
	// copilotLiveTTL is how long a marker lives; older ones are pruned.
	copilotLiveTTL = 24 * time.Hour
)

// copilotRunsClaudeHooks reports a process the Copilot started to run the
// .claude hooks: COPILOT_CLI is set, and CLAUDECODE is not, since a Claude
// Code opened from a Copilot shell inherits the first.
func copilotRunsClaudeHooks() bool {
	return os.Getenv("COPILOT_CLI") == "1" && os.Getenv("CLAUDECODE") != "1"
}

// copilotSessionName is sess as a marker file name, "" when it is not safe.
func copilotSessionName(sess string) string {
	if sess == "" || strings.ContainsAny(sess, `/\.`) {
		return ""
	}
	return sess
}

// markCopilotLayer records that the session's Copilot layer is live, and
// prunes the markers past their TTL. Best effort (N-0021).
func markCopilotLayer(cacheDir, sess string) {
	name := copilotSessionName(sess)
	if name == "" {
		return
	}
	dir := filepath.Join(cacheDir, copilotLiveSubdir)
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > copilotLiveTTL {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	now := time.Now()
	path := filepath.Join(dir, name)
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		f.Close()
		_ = os.Chtimes(path, now, now)
	}
}

// copilotLayerLive reports whether a --format copilot call of the session ran
// within the TTL.
func copilotLayerLive(cacheDir, sess string) bool {
	name := copilotSessionName(sess)
	if name == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(cacheDir, copilotLiveSubdir, name))
	return err == nil && time.Since(info.ModTime()) <= copilotLiveTTL
}

// skipClaudeLayer reports a call to exit before any effect: not a Copilot or
// Cursor call, made by the Copilot through the .claude layer, for a session
// whose Copilot layer is live.
func skipClaudeLayer(cacheDir string, in hookInput, format string) bool {
	return format != "copilot" && !in.cursor() && copilotRunsClaudeHooks() && copilotLayerLive(cacheDir, in.SessionID)
}

// layerGate is the entry of every hook command that has the project's cache
// dir: a --format copilot call marks the layer live, and the call is skipped
// (true) when it is the duplicate of a live Copilot layer.
func layerGate(cacheDir string, in hookInput, format string) bool {
	if format == "copilot" {
		markCopilotLayer(cacheDir, in.SessionID)
		return false
	}
	return skipClaudeLayer(cacheDir, in, format)
}

// layerGateAt is layerGate for a command that has only the working directory.
func layerGateAt(dir string, in hookInput, format string) bool {
	cfg, _, err := project.LoadConfig(dir)
	if err != nil {
		return false
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	return err == nil && layerGate(cacheDir, in, format)
}

// deliversContext reports whether what a hook prints reaches the agent: not
// when the Copilot runs it through the .claude layer and ignores its output,
// where marking anything as delivered would spend it unread.
func deliversContext(format string) bool {
	return format == "copilot" || !copilotRunsClaudeHooks()
}

// noteCopilotTrust prints app.CopilotTrustNotice on stderr, once per command,
// in a Copilot agent shell whose session's Copilot layer is not live (when it
// is, the hooks ran, whatever trustedFolders says). Not for hook, ui and mcp:
// a hook's stderr goes to the Copilot, not to the agent (F-0638).
func noteCopilotTrust(cmd *cobra.Command) {
	if !copilotRunsClaudeHooks() {
		return
	}
	top := cmd
	for top.Parent() != nil && top.Parent() != cmd.Root() {
		top = top.Parent()
	}
	switch top.Name() {
	case "hook", "ui", "mcp":
		return
	}
	start := ""
	if f := cmd.Flag("dir"); f != nil {
		start = f.Value.String()
	}
	if start == "" {
		start, _ = os.Getwd()
	}
	cfg, projDir, err := project.LoadConfig(start)
	if err != nil {
		return
	}
	if cacheDir, err := project.CacheDir(cfg.ProjectID); err == nil && copilotLayerLive(cacheDir, os.Getenv("COPILOT_AGENT_SESSION_ID")) {
		return
	}
	if line := app.CopilotTrustNotice(projDir); line != "" {
		fmt.Fprintln(cmd.ErrOrStderr(), line)
	}
}

// fromCopilotPlugin reports a process the Copilot plugin's hooks started
// (CERNE_PLUGIN=copilot). Its own value keeps it apart from the Claude plugin's
// CERNE_PLUGIN=1 branches (F-0626).
func fromCopilotPlugin() bool { return os.Getenv("CERNE_PLUGIN") == "copilot" }

// copilotPluginYields reports a plugin hook call to end before any effect: the
// directory is no cerne project (the plugin may be installed for every repo),
// or the project has its own .github/hooks/cerne.json, which then runs the
// same hooks. dir is the payload's cwd; empty falls back to the host env and
// the process cwd. Always false outside the plugin.
func copilotPluginYields(dir string) bool {
	if !fromCopilotPlugin() {
		return false
	}
	if dir == "" {
		dir = os.Getenv("COPILOT_PROJECT_DIR")
	}
	if dir == "" {
		dir, _ = os.Getwd()
	}
	_, projDir, err := project.LoadConfig(dir)
	return err != nil || hooks.CopilotHooksState(projDir) != hooks.FileMissing
}
