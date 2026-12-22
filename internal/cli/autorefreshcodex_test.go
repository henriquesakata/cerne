package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B-0145: the automatic renewal rewrites a Codex Stop hook a release wrote
// before the flag, and leaves that one Stop hook.
func TestAutoRefreshRenewsCodexStop(t *testing.T) {
	projDir, _, _ := setupProject(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	if out, err := execCerne(t, "hook", "install", "--dir", projDir, "--provider", "codex"); err != nil {
		t.Fatalf("hook install: %v\n%s", err, out)
	}
	path := filepath.Join(projDir, ".codex", "hooks.json")
	stops := func() (string, int, int) {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		s := string(raw)
		return s, strings.Count(s, "cerne hook stop-check"), strings.Count(s, "cerne hook stop-check --format codex")
	}
	current, _, _ := stops()
	old := strings.Replace(current, "cerne hook stop-check --format codex", "cerne hook stop-check", 1)
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}

	if line, left := autoRefresh(projDir); !strings.Contains(line, "renewed codex") || !strings.Contains(line, "/hooks") {
		t.Fatalf("line = %q, left = %v", line, left)
	}
	if s, all, flagged := stops(); all != 1 || flagged != 1 {
		t.Fatalf("want one Stop hook, with --format codex:\n%s", s)
	}
}
