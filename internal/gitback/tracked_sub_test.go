package gitback

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	git "github.com/go-git/go-git/v5"
)

// B-0099: a project in a subfolder of a larger repository: the index is
// looked up with the project-relative prefix.
func TestTrackedProjectInSubfolder(t *testing.T) {
	root := t.TempDir()
	repo, err := git.PlainInit(root, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, _ := repo.Worktree()
	for _, f := range []string{"sub/.claude/hooks/x.sh", "sub/.claude/hooks/y.sh", "other/.claude/z"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"sub/.claude/hooks/x.sh", "other/.claude/z"} {
		if _, err := wt.Add(f); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Tracked(filepath.Join(root, "sub"), []string{".claude/hooks/x.sh", ".claude/hooks/y.sh", ".claude/z"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".claude/hooks/x.sh"}; !slices.Equal(got, want) {
		t.Fatalf("Tracked = %v, want %v", got, want)
	}
}
