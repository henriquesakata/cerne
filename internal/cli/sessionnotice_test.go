package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"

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
	for _, quiet := range []struct{ name, key, val string }{
		{"CERNE_SESSION set", "CERNE_SESSION", "sess-claude"},
		{"a human", "CERNE_ACTOR", "human"},
		{"not a Claude Code shell", "CLAUDECODE", ""},
	} {
		t.Run(quiet.name, func(t *testing.T) {
			claudeShellWithoutHook(t, true)
			t.Setenv(quiet.key, quiet.val)
			if stdout, stderr, _ := execCerneSplit(t, "next", "--dir", projDir); strings.Contains(stdout+stderr, line) {
				t.Fatalf("next still notices:\n%s%s", stdout, stderr)
			}
		})
	}
}

// TestSessionNoticeInstall (F-0588 crit. 4, crit. 6): a CLI command prints the
// notice once however many writes (concurrent ones included) hand it over;
// cerne ui installs none — its writes are a person's, in a browser.
func TestSessionNoticeInstall(t *testing.T) { // F-0588 crit. 4, crit. 6
	old := app.SessionNotice
	t.Cleanup(func() { app.SessionNotice = old })
	push := &cobra.Command{Use: "push"}
	errOut := &bytes.Buffer{}
	push.SetErr(errOut)
	installSessionNotice(push)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); app.SessionNotice("the line") }()
	}
	wg.Wait()
	if got := errOut.String(); got != "the line\n" {
		t.Fatalf("push stderr = %q, want the line once", got)
	}
	installSessionNotice(&cobra.Command{Use: "ui"})
	if app.SessionNotice != nil {
		t.Fatal("cerne ui installed a session notice")
	}
}
