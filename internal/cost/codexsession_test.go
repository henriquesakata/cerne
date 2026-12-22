package cost

import (
	"os"
	"path/filepath"
	"testing"
)

// writeRollout writes the rollout of thread under home, dated day, with a
// session_meta naming the session it belongs to.
func writeRollout(t testing.TB, home, day, thread, session string) {
	t.Helper()
	dir := filepath.Join(home, "sessions", "2026", "12", day)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"session_meta","payload":{"id":"` + thread + `","session_id":"` + session + `"}}` + "\n"
	name := "rollout-2026-12-" + day + "T10-00-00-" + thread + ".jsonl"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

// B-0150
func TestCodexSession(t *testing.T) {
	const (
		root  = "019b0000-0000-7000-8000-000000000001"
		child = "019b0000-0000-7000-8000-000000000002"
		grand = "019b0000-0000-7000-8000-000000000003"
		bad   = "019b0000-0000-7000-8000-000000000004"
	)
	home := t.TempDir()
	writeRollout(t, home, "01", root, root)
	writeRollout(t, home, "02", child, root)
	writeRollout(t, home, "02", grand, root) // Codex keeps the root's id down the tree
	writeRollout(t, home, "03", bad, "../escape")
	for _, tc := range []struct{ name, id, want string }{
		{"a main thread is its own session", root, root},
		{"a child is its parent's", child, root},
		{"a grandchild is the root's", grand, root},
		{"an unsafe session_id is ignored", bad, bad},
		{"no rollout: the id stands for itself", "019b0000-0000-7000-8000-000000000009", "019b0000-0000-7000-8000-000000000009"},
	} {
		if got := CodexSession([]string{home}, tc.id); got != tc.want {
			t.Errorf("%s: CodexSession(%s) = %s, want %s", tc.name, tc.id, got, tc.want)
		}
	}
	if got := CodexSession([]string{filepath.Join(home, "absent")}, child); got != child {
		t.Errorf("missing home: got %s, want the id", got)
	}
}
