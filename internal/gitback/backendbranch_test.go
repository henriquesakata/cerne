package gitback

import (
	"errors"
	"path/filepath"
	"testing"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// bareRef is the sha refs/heads/<branch> points at in the bare origin; "" when
// the branch does not exist there.
func bareRef(t *testing.T, origin, branch string) string {
	t.Helper()
	repo, err := git.PlainOpen(origin)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return ref.Hash().String()
}

// pushOnBranch clones origin on branch, commits one file and pushes, every
// step through the branch-following primitives; it returns the clone and sha.
func pushOnBranch(t *testing.T, origin, branch, file string) (string, string) {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "clone")
	if err := CloneBranch(origin, clone, branch); err != nil {
		t.Fatalf("CloneBranch %s: %v", branch, err)
	}
	if got, err := CurrentBranch(clone); err != nil || got != branch {
		t.Fatalf("clone on %q (%v), want %q", got, err, branch)
	}
	writeFile(t, clone, file, file)
	sha, err := CommitAndPush(clone, "cerne: "+file)
	if err != nil {
		t.Fatalf("CommitAndPush on %s: %v", branch, err)
	}
	return clone, sha
}

// TestCloneBranchOnEmptyRemote: on an empty remote the clone starts the
// configured branch, and the push creates that branch and no main.
// F-0557 crit. 7
func TestCloneBranchOnEmptyRemote(t *testing.T) {
	origin := filepath.Join(t.TempDir(), "origin.git")
	if err := InitBare(origin); err != nil {
		t.Fatal(err)
	}
	_, sha := pushOnBranch(t, origin, "feature/cerne", "a.txt")
	if got := bareRef(t, origin, "feature/cerne"); got != sha {
		t.Errorf("origin feature/cerne = %q, want %s", got, sha)
	}
	if got := bareRef(t, origin, "main"); got != "" {
		t.Errorf("origin main = %s, want no main at all", got)
	}
}

// TestCloneBranchMissingOnRemote: a remote that has main but not the branch
// (a docs repository the backend now shares) gets the branch created beside
// main, which does not move.
// F-0557 crit. 7
func TestCloneBranchMissingOnRemote(t *testing.T) {
	origin, _, mainSHA := fixture(t)
	_, sha := pushOnBranch(t, origin, "feature/cerne", "b.txt")
	if got := bareRef(t, origin, "feature/cerne"); got != sha {
		t.Errorf("origin feature/cerne = %q, want %s", got, sha)
	}
	if got := bareRef(t, origin, "main"); got != mainSHA {
		t.Errorf("origin main moved to %s, want %s", got, mainSHA)
	}
}

// TestCloneBranchFollowsExistingBranch: on a remote with both branches, the
// clone reads and advances only its own — tracking head, remote head, fetch
// after another clone's push — and main never moves.
// F-0557 crit. 7
func TestCloneBranchFollowsExistingBranch(t *testing.T) {
	origin, _, mainSHA := fixture(t)
	first, sha1 := pushOnBranch(t, origin, "feature/cerne", "c.txt")
	second, sha2 := pushOnBranch(t, origin, "feature/cerne", "d.txt")
	_ = second
	if sha2 == sha1 {
		t.Fatal("second clone did not commit")
	}
	if got, err := RemoteHeadSHA(first); err != nil || got != sha2 {
		t.Errorf("RemoteHeadSHA = %q (%v), want %s", got, err, sha2)
	}
	if err := Fetch(first); err != nil {
		t.Fatal(err)
	}
	if got, err := TrackingHeadSHA(first); err != nil || got != sha2 {
		t.Errorf("TrackingHeadSHA = %q (%v), want %s", got, err, sha2)
	}
	if err := SafePullNow(first); err != nil {
		t.Fatal(err)
	}
	if got := headOf(t, first); got != sha2 {
		t.Errorf("after SafePullNow HEAD = %s, want %s", got, sha2)
	}
	if got := bareRef(t, origin, "main"); got != mainSHA {
		t.Errorf("origin main moved to %s, want %s", got, mainSHA)
	}
}

// TestCloneDefaultsToMain: Clone, with no branch named, is CloneBranch main.
// F-0557 crit. 8
func TestCloneDefaultsToMain(t *testing.T) {
	origin, clone, sha := fixture(t)
	if got, _ := CurrentBranch(clone); got != "main" {
		t.Errorf("Clone checked out %q, want main", got)
	}
	if got := bareRef(t, origin, "main"); got != sha {
		t.Errorf("origin main = %q, want %s", got, sha)
	}
}

// TestCheckBranch: a clone on another branch than the project's is refused
// with ErrBranchMismatch; its own branch passes.
// F-0557 crit. 9
func TestCheckBranch(t *testing.T) {
	_, clone, _ := fixture(t)
	if err := CheckBranch(clone, "main"); err != nil {
		t.Errorf("CheckBranch main on a main clone: %v", err)
	}
	if err := CheckBranch(clone, "feature/cerne"); !errors.Is(err, ErrBranchMismatch) {
		t.Errorf("CheckBranch feature/cerne on a main clone: err = %v, want ErrBranchMismatch", err)
	}
}

// TestCloneBranchGoGitPath: without the git binary the go-git push and fetch
// follow the branch too.
// F-0557 crit. 7
func TestCloneBranchGoGitPath(t *testing.T) {
	origin, _, mainSHA := fixture(t)
	withoutGitBin(t)
	first, _ := pushOnBranch(t, origin, "feature/cerne", "e.txt")
	_, sha := pushOnBranch(t, origin, "feature/cerne", "f.txt")
	if err := Fetch(first); err != nil {
		t.Fatal(err)
	}
	if got, err := TrackingHeadSHA(first); err != nil || got != sha {
		t.Errorf("TrackingHeadSHA = %q (%v), want %s", got, err, sha)
	}
	if got := bareRef(t, origin, "feature/cerne"); got != sha {
		t.Errorf("origin feature/cerne = %q, want %s", got, sha)
	}
	if got := bareRef(t, origin, "main"); got != mainSHA {
		t.Errorf("origin main moved to %s, want %s", got, mainSHA)
	}
}
