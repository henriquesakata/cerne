package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

const pinMoveMsg = "chore(docs): pin docs.lock"

func pinMoveConfig() project.Config {
	return project.Config{ProjectID: "demo", AutocommitLock: true, PinBranch: "main"}
}

// pinMoveWrite writes rel under repoDir and runs one backend mutation.
func pinMoveWrite(t *testing.T, repoDir, projDir, rel string) {
	t.Helper()
	p := filepath.Join(repoDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(rel+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mutateOnce(t, repoDir, projDir)
	FlushAutocommits()
}

// pinMoveSeed lands the pending.txt write (a document path) so the lock holds
// a real snapshot, and returns the lock bytes.
func pinMoveSeed(t *testing.T) (repoDir, projDir string, lock []byte) {
	t.Helper()
	repoDir, projDir, _ = newPushPinProject(t, pinMoveConfig())
	mutateOnce(t, repoDir, projDir)
	FlushAutocommits()
	return repoDir, projDir, readLockBytes(t, projDir)
}

func readLockBytes(t *testing.T, projDir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(projDir, "docs.lock"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// F-0645 crit. 1
func TestSnapshotHoldsPinOnOperationalWrite(t *testing.T) {
	repoDir, projDir, before := pinMoveSeed(t)
	commits := pinCommitCount(t, projDir)
	pinMoveWrite(t, repoDir, projDir, "entities/works/W-0001.json")
	if got := readLockBytes(t, projDir); string(got) != string(before) {
		t.Fatalf("docs.lock moved on an operational write:\n%s\nwas:\n%s", got, before)
	}
	if got := pinCommitCount(t, projDir); got != commits {
		t.Fatalf("pin commits = %d, want %d", got, commits)
	}
}

// F-0645 crit. 2
func TestSnapshotMovesPinOnDocumentWrite(t *testing.T) {
	repoDir, projDir, before := pinMoveSeed(t)
	commits := pinCommitCount(t, projDir)
	pinMoveWrite(t, repoDir, projDir, "content/notes/N-0001.md")
	head, _ := gitback.HeadSHA(repoDir)
	lock, _ := project.LoadLock(projDir)
	if lock.Snapshot != head || string(readLockBytes(t, projDir)) == string(before) {
		t.Fatalf("docs.lock snapshot = %q, want head %q", lock.Snapshot, head)
	}
	if got := pinCommitCount(t, projDir); got != commits+1 {
		t.Fatalf("pin commits = %d, want %d", got, commits+1)
	}
}

// F-0645 crit. 3
func TestSnapshotMovesPinWhenRemoteBroughtDocs(t *testing.T) {
	repoDir, projDir, _ := pinMoveSeed(t)
	cfg, _, _ := project.LoadConfig(projDir)
	other := filepath.Join(t.TempDir(), "other")
	if err := gitback.Clone(cfg.Backend, other); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(other, "content", "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "content", "notes", "N-0009.md"), []byte("remote\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(other, "remote note"); err != nil {
		t.Fatal(err)
	}
	pinMoveWrite(t, repoDir, projDir, "entities/works/W-0002.json")
	head, _ := gitback.HeadSHA(repoDir)
	lock, _ := project.LoadLock(projDir)
	if lock.Snapshot != head {
		t.Fatalf("snapshot = %q, want head %q (remote document arrived)", lock.Snapshot, head)
	}
}

// F-0645 crit. 4
func TestPinAdvancesFailsSafe(t *testing.T) {
	repoDir, projDir, _ := pinMoveSeed(t)
	base, _ := gitback.HeadSHA(repoDir)
	pinMoveWrite(t, repoDir, projDir, "entities/works/W-0003.json")
	op, _ := gitback.HeadSHA(repoDir)
	pinMoveWrite(t, repoDir, projDir, "content/notes/N-0003.md")
	doc, _ := gitback.HeadSHA(repoDir)
	cases := []struct {
		name               string
		repo, pinned, head string
		want               bool
	}{
		{"empty pin", repoDir, "", doc, true},
		{"unknown sha", repoDir, "0123456789012345678901234567890123456789", doc, true},
		{"diff error", filepath.Join(t.TempDir(), "missing"), base, doc, true},
		{"same sha", repoDir, doc, doc, false},
		{"operational only", repoDir, base, op, false},
		{"document in range", repoDir, base, doc, true},
	}
	for _, c := range cases {
		if got := PinAdvances(c.repo, c.pinned, c.head); got != c.want {
			t.Errorf("%s: PinAdvances = %v, want %v", c.name, got, c.want)
		}
	}
}

// F-0645 crit. 5
func TestSessionSnapshotAlwaysAdvances(t *testing.T) {
	repoDir, projDir, _ := pinMoveSeed(t)
	pinMoveWrite(t, repoDir, projDir, "entities/works/W-0004.json")
	head, _ := gitback.HeadSHA(repoDir)
	got, err := project.LoadSessionSnapshot(projDir)
	if err != nil || got != head {
		t.Fatalf("session snapshot = %q (%v), want head %q", got, err, head)
	}
}
