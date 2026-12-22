package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// Synthetic Codex thread ids: a session's main thread and a subagent's.
const (
	cxParent = "019b0000-0000-7000-8000-000000000001"
	cxChild  = "019b0000-0000-7000-8000-000000000002"
)

// codexEnv sets up a Codex tool shell of thread, over a fake Codex home that
// holds the rollouts of the parent and of the child, and nothing of another
// agent's shell.
func codexEnv(t *testing.T, thread string) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "2026", "12", "01")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{cxParent, cxChild} {
		line := `{"type":"session_meta","payload":{"id":"` + id + `","session_id":"` + cxParent + `"}}` + "\n"
		if err := os.WriteFile(filepath.Join(dir, "rollout-2026-12-01T10-00-00-"+id+".jsonl"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range []string{"CERNE_SESSION", "CLAUDE_CODE_SESSION_ID", "CLAUDECODE", "CURSOR_AGENT", "CURSOR_CONVERSATION_ID", "COPILOT_CLI", "COPILOT_AGENT_SESSION_ID"} {
		t.Setenv(k, "")
	}
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CODEX_THREAD_ID", thread)
}

// B-0150
func TestCurrentSessionCodex(t *testing.T) {
	for _, tc := range []struct{ name, thread, want string }{
		{"the main thread", cxParent, cxParent},
		{"a subagent resolves to its parent", cxChild, cxParent},
		{"no rollout: its own id", "019b0000-0000-7000-8000-000000000009", "019b0000-0000-7000-8000-000000000009"},
		{"unsafe id", "../x", ""},
		{"unsafe id with a dot", "a.b", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			codexEnv(t, tc.thread)
			if got := CurrentSession(); got != tc.want {
				t.Fatalf("CurrentSession() = %q, want %q", got, tc.want)
			}
		})
	}
}

// B-0150: a CLI launched from another inherits CODEX_THREAD_ID; the shell that
// has its own marker keeps its own answer.
func TestCurrentSessionCodexPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"CERNE_SESSION", map[string]string{"CERNE_SESSION": "claude-a"}, "claude-a"},
		{"Claude Code's own id", map[string]string{"CLAUDECODE": "1", "CLAUDE_CODE_SESSION_ID": "claude-b"}, "claude-b"},
		{"Cursor", map[string]string{"CURSOR_AGENT": "1", "CURSOR_CONVERSATION_ID": "cursor-a"}, "cursor-a"},
		{"Copilot", map[string]string{"COPILOT_CLI": "1", "COPILOT_AGENT_SESSION_ID": "copilot-a"}, "copilot-a"},
		{"Claude Code with no id", map[string]string{"CLAUDECODE": "1"}, ""},
		{"Cursor with no id", map[string]string{"CURSOR_AGENT": "1"}, ""},
		{"Copilot with no id", map[string]string{"COPILOT_CLI": "1"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			codexEnv(t, cxParent)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if got := CurrentSession(); got != tc.want {
				t.Fatalf("CurrentSession() = %q, want %q", got, tc.want)
			}
		})
	}
}

// B-0150: a Codex write names its session and takes no model from a Claude
// transcript: the author is still what the shell declares, else unknown.
func TestDocAuthorCodexShell(t *testing.T) {
	codexEnv(t, cxChild)
	t.Setenv("CERNE_ACTOR", "agent")
	t.Setenv("CERNE_PROVIDER", "")
	t.Setenv("CERNE_MODEL", "")
	a := docAuthor(t.TempDir())
	if a.Model != "unknown" && a.Model != "" || a.Source == "transcript" {
		t.Errorf("author = %+v, want no transcript model", a)
	}
	if got := a.payload()["session"]; got != cxParent {
		t.Errorf("payload session = %q, want the parent's %q", got, cxParent)
	}
}

// B-0150: a work this session opened is its own, from the main thread and from
// a subagent of it.
func TestParallelGuardCodexShellOwnWork(t *testing.T) {
	for _, thread := range []string{cxParent, cxChild} {
		codexEnv(t, thread)
		repoDir := filepath.Join(t.TempDir(), "repo")
		if err := store.InitLayout(repoDir, store.Project{Name: "Demo"}); err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		if err := store.SaveWork(repoDir, store.Work{ID: "W-0001", Title: "t", State: domain.WorkActive,
			Actor: "agent:other", Refs: []string{"F-0001"}, Session: cxParent, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := guardParallelStart(repoDir, t.TempDir(), "F-0001", false); err != nil {
			t.Errorf("thread %s: own work refused: %v", thread, err)
		}
	}
}
