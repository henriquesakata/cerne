package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0546 crit. 6, widened by F-0551: cerne next suggests the pin when the
// project has none, its repository has a default branch and an origin remote,
// with any number of worktrees, and names the command that turns it on.
// F-0551 crit. 1, F-0551 crit. 2
func TestNextSuggestsPinBranch(t *testing.T) {
	const suggestion = `cerne settings set pin_branch trunk --scope project`
	run := func(t *testing.T, pinned, worktree, remote bool) string {
		projDir, _, _ := setupProject(t)
		gitRun(t, projDir, "init", "-q", "-b", "trunk")
		gitRun(t, projDir, "add", ".cernerc")
		gitRun(t, projDir, "commit", "-q", "-m", "init")
		if remote {
			gitRun(t, projDir, "remote", "add", "origin", t.TempDir())
		}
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
	if out := run(t, false, true, true); !strings.Contains(out, suggestion) {
		t.Errorf("no pin_branch, two worktrees, origin: missing suggestion:\n%s", out)
	}
	if out := run(t, false, false, true); !strings.Contains(out, suggestion) {
		t.Errorf("no pin_branch, one worktree, origin: missing suggestion:\n%s", out)
	}
	if out := run(t, false, true, false); strings.Contains(out, "pin_branch") {
		t.Errorf("no origin: unexpected suggestion:\n%s", out)
	}
	if out := run(t, true, true, true); strings.Contains(out, "settings set pin_branch") {
		t.Errorf("pin_branch set: unexpected suggestion:\n%s", out)
	}
}
