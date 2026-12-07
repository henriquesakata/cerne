package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// claudeShellWithoutHook is a Claude Code agent shell whose SessionStart hook
// never ran cerne: CLAUDECODE=1, an agent actor, no CERNE_SESSION and, with
// recovered, Claude Code's own CLAUDE_CODE_SESSION_ID.
func claudeShellWithoutHook(t *testing.T, recovered bool) {
	t.Helper()
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CERNE_ACTOR", "agent")
	t.Setenv("CERNE_SESSION", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	if recovered {
		t.Setenv("CLAUDE_CODE_SESSION_ID", "sess-claude")
	}
}

// TestDocWriteNoticesMissingSession (F-0588 crit. 4): a command that writes a
// document from a Claude Code shell without CERNE_SESSION prints the notice
// once, on stderr.
func TestDocWriteNoticesMissingSession(t *testing.T) { // F-0588 crit. 4
	projDir, _, _ := setupProject(t)
	claudeShellWithoutHook(t, false)
	spec := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(spec, []byte("## Problema\n\nAutoria some sem sessão.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err := execCerneSplit(t, "feature", "new", "Autoria sem sessão", "--file", spec, "--origin", "agent", "--component", "test", "--dir", projDir)
	if err != nil {
		t.Fatalf("feature new: %v\n%s%s", err, stdout, stderr)
	}
	line := app.MissingSessionNotice()
	if n := strings.Count(stderr, line); n != 1 || strings.Contains(stdout, line) {
		t.Fatalf("notice on stderr %d times (want 1), on stdout %v\nstderr:\n%s", n, strings.Contains(stdout, line), stderr)
	}
}

// TestNextNoticesMissingSession (F-0588 crit. 5, 6): cerne next prints the
// notice on stderr in a Claude Code shell without CERNE_SESSION, and not once
// the hook exported it.
func TestNextNoticesMissingSession(t *testing.T) { // F-0588 crit. 5, crit. 6
	projDir, _, _ := setupProject(t)
	claudeShellWithoutHook(t, true)
	line := app.MissingSessionNotice()
	if line == "" {
		t.Fatal("no notice line in a Claude Code shell without CERNE_SESSION")
	}
	stdout, stderr, err := execCerneSplit(t, "next", "--dir", projDir)
	if err != nil || !strings.Contains(stderr, line) || strings.Contains(stdout, line) {
		t.Fatalf("next: err %v; notice on stderr %v, on stdout %v\nstderr:\n%s", err, strings.Contains(stderr, line), strings.Contains(stdout, line), stderr)
	}
	t.Setenv("CERNE_SESSION", "sess-claude")
	if stdout, stderr, _ := execCerneSplit(t, "next", "--dir", projDir); strings.Contains(stdout+stderr, "CERNE_SESSION") {
		t.Fatalf("next with CERNE_SESSION set still notices:\n%s%s", stdout, stderr)
	}
}
