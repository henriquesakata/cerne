package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0546 crit. 6: cerne next suggests pin_branch when the project has none and
// the repository has more than one worktree.
func TestNextSuggestsPinBranch(t *testing.T) {
	const suggestion = `add pin_branch = "trunk" and autocommit_lock = true above the first [table] of .cernerc`
	run := func(t *testing.T, pinned, worktree bool) string {
		projDir, _, _ := setupProject(t)
		gitRun(t, projDir, "init", "-q", "-b", "trunk")
		gitRun(t, projDir, "add", ".cernerc")
		gitRun(t, projDir, "commit", "-q", "-m", "init")
		if worktree {
			gitRun(t, projDir, "worktree", "add", "-q", filepath.Join(t.TempDir(), "wt"), "-b", "other")
		}
		if pinned {
			cfg, _, err := project.LoadConfig(projDir)
			if err != nil {
				t.Fatal(err)
			}
			cfg.PinBranch = "trunk"
			if err := project.SaveConfig(projDir, cfg); err != nil {
				t.Fatal(err)
			}
		}
		out, err := execCerne(t, "next", "--dir", projDir)
		if err != nil {
			t.Fatalf("next: %v\n%s", err, out)
		}
		return out
	}
	if out := run(t, false, true); !strings.Contains(out, suggestion) {
		t.Errorf("no pin_branch and two worktrees: missing suggestion:\n%s", out)
	}
	if out := run(t, false, false); strings.Contains(out, "pin_branch") {
		t.Errorf("one worktree: unexpected suggestion:\n%s", out)
	}
	if out := run(t, true, true); strings.Contains(out, "add pin_branch") {
		t.Errorf("pin_branch set: unexpected suggestion:\n%s", out)
	}
}
