package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// codexShell turns the test into a Codex tool shell of thread, a subagent of
// session when the two differ, over a fake Codex home.
func codexShell(t *testing.T, thread, session string) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "2026", "12", "01")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"session_meta","payload":{"id":"` + thread + `","session_id":"` + session + `"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "rollout-2026-12-01T10-00-00-"+thread+".jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_SESSION", "")
	t.Setenv("CERNE_ACTOR", "agent")
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CODEX_THREAD_ID", thread)
}

// B-0150: msg send and work handoff know the session of a Codex shell, the
// parent's from a subagent's.
func TestCodexShellMsgSendAndHandoff(t *testing.T) {
	const parent = "019b0000-0000-7000-8000-000000000001"
	for _, tc := range []struct{ name, thread string }{
		{"main thread", parent},
		{"subagent", "019b0000-0000-7000-8000-000000000002"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			codexShell(t, tc.thread, parent)
			startBoundWork(t, projDir, repoDir, parent, "Codex work")
			b := startBoundWork(t, projDir, repoDir, "sess-other", "Other work", "--agent", "other")

			out, err := execCerne(t, "msg", "send", "hi", "--dir", projDir)
			if err != nil || !strings.Contains(out, "sent #1") || !strings.Contains(out, b) {
				t.Fatalf("msg send: %v\n%s", err, out)
			}
			mustCerne(t, "work", "handoff", "W-0001", "--file", writeBrief(t, "Brief."), "--next", "n", "--dir", projDir)
			h, err := store.LoadHandoff(repoDir, "HO-0001")
			if err != nil {
				t.Fatal(err)
			}
			if h.FromSession != parent {
				t.Errorf("from_session = %q, want %q", h.FromSession, parent)
			}
		})
	}
}

// B-0150: what a command of a Codex shell prints from the channel is not
// delivered again by the session's hooks, which read the same watermark.
func TestCodexShellChannelDeliveredOnce(t *testing.T) {
	const parent = "019b0000-0000-7000-8000-000000000001"
	projDir, _, repoDir := setupProject(t)
	codexShell(t, parent, parent)
	startBoundWork(t, projDir, repoDir, parent, "Codex work")
	startBoundWork(t, projDir, repoDir, "sess-other", "Other work", "--agent", "other")
	mustCerne(t, "msg", "send", "hold internal/server", "--session", "sess-other", "--dir", projDir)

	out := mustCerne(t, "status", "--active", "--dir", projDir)
	if !strings.Contains(out, "hold internal/server") {
		t.Fatalf("status --active misses the message:\n%s", out)
	}
	left, err := app.ChannelInject(filepath.Dir(repoDir), repoDir, parent, false, time.Now().UTC())
	if err != nil || strings.Contains(left, "hold internal/server") {
		t.Fatalf("the hooks would deliver it again: %v\n%s", err, left)
	}
}
