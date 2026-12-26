package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
)

// F-0760 crit. 9: an image the caller never received is a conflict whatever its
// bytes read as (doccheck calls a lone heading a stub), and the diff never
// shows them.
func TestPlan3WayNewAssetAtBaseConflicts(t *testing.T) {
	_, repoDir, _, _ := reconcileFixture(t)
	writeBackendFile(t, repoDir, "content/assets/a.svg", "# theirs\n")
	base, err := gitback.CommitAndPush(repoDir, "asset")
	if err != nil {
		t.Fatal(err)
	}
	apply, conflicts, err := plan3Way(repoDir, base, base, []FileChange{{Path: "content/assets/a.svg", Content: []byte("mine"), New: true}})
	if err != nil || len(apply) != 0 || len(conflicts) != 1 {
		t.Fatalf("apply = %v, conflicts = %v, %v", apply, conflicts, err)
	}
	if d := conflicts[0].Diff; strings.Contains(d, "theirs\n# ") || strings.Contains(d, "mine") && !strings.Contains(d, "bytes") || !strings.Contains(d, "sha256") {
		t.Errorf("diff = %q", d)
	}
}

// F-0760 crit. 11: the write never follows a link the backend holds.
func TestReconcileAssetNeverWritesThroughSymlink(t *testing.T) {
	_, repoDir, projDir, _ := reconcileFixture(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(repoDir, "content", "assets")); err != nil {
		t.Skip(err)
	}
	base, err := gitback.CommitAndPush(repoDir, "link")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = ReconcileCommitPush(repoDir, projDir, base, "push", []FileChange{{Path: "content/assets/a.png", Content: testPNG, New: true}})
	if err == nil {
		t.Error("want a refusal")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("wrote through the link: %v", entries)
	}
}
