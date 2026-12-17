package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

func copilotSessionContext(t *testing.T, projDir string) string {
	t.Helper()
	return runHook(t, `{"sessionId":"sess-plugin","cwd":`+jsonString(projDir)+`,"source":"new"}`, "hook", "session-context", "--format", "copilot")
}

// TestCopilotPluginRefreshCreatesNoCopilotCopies (F-0626 crit. 10): under the
// Copilot plugin the automatic refresh leaves the Copilot copies the project
// lacks uncreated, and still names a present copy that diverges.
func TestCopilotPluginRefreshCreatesNoCopilotCopies(t *testing.T) { // F-0626 crit. 10
	t.Setenv("HOME", t.TempDir())
	projDir, _, _ := setupProject(t)
	setSyncSkills(t, projDir, false) // the refresh owns the guide too
	if _, err := hooks.Install(projDir, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	if _, err := skills.InstallProviders(projDir, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	// The plugin delivers hooks, instructions and MCP; the project keeps its skills.
	absent := []string{".github/hooks/cerne.json", ".github/instructions/cerne.instructions.md", ".mcp.json"}
	for _, p := range absent {
		if err := os.Remove(filepath.Join(projDir, filepath.FromSlash(p))); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	t.Setenv("CERNE_PLUGIN", "copilot")
	copilotSessionContext(t, projDir)
	for _, p := range absent {
		if _, err := os.Stat(filepath.Join(projDir, filepath.FromSlash(p))); !os.IsNotExist(err) {
			t.Errorf("%s was created under the plugin (stat err %v)", p, err)
		}
	}

	// Claude Code is connected, so Copilot reads .claude/skills (F-0630).
	skill := filepath.Join(projDir, ".claude", "skills", "cerne-authoring", "SKILL.md")
	if err := os.WriteFile(skill, []byte("# local edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := copilotSessionContext(t, projDir); !strings.Contains(out, "cerne-authoring") {
		t.Errorf("a present diverging copy was not named: %q", out)
	}
}

// TestCopilotPluginIsNotTheClaudePlugin (F-0626 crit. 10): CERNE_PLUGIN=copilot
// does not switch on the Claude plugin's branches.
func TestCopilotPluginIsNotTheClaudePlugin(t *testing.T) { // F-0626 crit. 10
	t.Setenv("CERNE_PLUGIN", "copilot")
	if fromPlugin() || !fromCopilotPlugin() {
		t.Fatalf("fromPlugin = %v, fromCopilotPlugin = %v", fromPlugin(), fromCopilotPlugin())
	}
	projDir, _, _ := setupProject(t)
	env := filepath.Join(t.TempDir(), "env.sh")
	t.Setenv("CLAUDE_ENV_FILE", env)
	if out, err := execCerneStdin(t, sessionStartJSON(t, "s-copilot", projDir), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatalf("hook channel: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(env); string(got) != "export CERNE_SESSION=s-copilot\n" {
		t.Fatalf("env file = %q, want the session only (no CERNE_ACTOR)", got)
	}
}
