package app

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// deliveryClone is a clone of a bare origin with main pushed (the pin base is
// origin/main) and the checkout on main.
func deliveryClone(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	origin, work := filepath.Join(root, "origin.git"), filepath.Join(root, "work")
	riskGit(t, root, "init", "-q", "--bare", "-b", "main", origin)
	riskGit(t, root, "clone", "-q", origin, work)
	riskGit(t, work, "checkout", "-q", "-b", "main")
	riskWrite(t, work, "base.txt", "base\n")
	riskGit(t, work, "add", ".")
	riskGit(t, work, "commit", "-q", "-m", "base")
	riskGit(t, work, "push", "-q", "-u", "origin", "main")
	return work
}

// deliveryCommit commits on branch (created off main when new) a commit citing F-9001.
func deliveryCommit(t *testing.T, work, branch, file string) {
	t.Helper()
	deliveryCommitFor(t, work, "F-9001", branch, file)
}

func deliveryCommitFor(t *testing.T, work, id, branch, file string) {
	t.Helper()
	if err := exec1(work, "rev-parse", "--verify", "-q", branch); err != nil {
		riskGit(t, work, "checkout", "-q", "-b", branch, "main")
	} else {
		riskGit(t, work, "checkout", "-q", branch)
	}
	riskWrite(t, work, file, file+"\n")
	riskGit(t, work, "add", ".")
	riskGit(t, work, "commit", "-q", "-m", "feat: "+file+" ("+id+")")
	riskGit(t, work, "checkout", "-q", "main")
}

func exec1(dir string, args ...string) error {
	return exec.Command("git", append([]string{"-C", dir}, args...)...).Run()
}

const dBranch = "feat/F-9001-x"

// F-0658 crit. 3
func TestDeliveryRefNoBranchIsEmpty(t *testing.T) {
	work := deliveryClone(t)
	_, _, f := gateFixture(t, "")
	if ref, _, err := DeliveryRef(t.TempDir(), work, f); ref != "" || err != nil {
		t.Errorf("DeliveryRef = %q, %v; want empty", ref, err)
	}
}

// F-0658 crit. 1, 5
func TestDeliveryRefFindsTheOnlyBranch(t *testing.T) {
	_, _, f := gateFixture(t, "")
	push := func(t *testing.T, work string) { riskGit(t, work, "push", "-q", "origin", dBranch) }
	tests := []struct {
		name  string
		setup func(t *testing.T, work string)
		want  string
	}{
		{"one local", func(t *testing.T, w string) { deliveryCommit(t, w, dBranch, "a.txt") }, dBranch},
		{"only on origin", func(t *testing.T, w string) {
			deliveryCommit(t, w, dBranch, "a.txt")
			push(t, w)
			riskGit(t, w, "branch", "-q", "-D", dBranch)
		}, "origin/" + dBranch},
		{"local behind origin", func(t *testing.T, w string) {
			deliveryCommit(t, w, dBranch, "a.txt")
			deliveryCommit(t, w, dBranch, "b.txt")
			push(t, w)
			riskGit(t, w, "branch", "-q", "-f", dBranch, dBranch+"~1")
		}, "origin/" + dBranch},
		{"local ahead of origin", func(t *testing.T, w string) {
			deliveryCommit(t, w, dBranch, "a.txt")
			push(t, w)
			deliveryCommit(t, w, dBranch, "b.txt")
		}, dBranch},
		{"local equal to origin", func(t *testing.T, w string) {
			deliveryCommit(t, w, dBranch, "a.txt")
			push(t, w)
		}, dBranch},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			work := deliveryClone(t)
			tc.setup(t, work)
			if ref, _, err := DeliveryRef(t.TempDir(), work, f); ref != tc.want || err != nil {
				t.Errorf("DeliveryRef = %q, %v; want %q", ref, err, tc.want)
			}
		})
	}
}

// F-0658 crit. 5
func TestDeliveryRefDivergedTwinsAsk(t *testing.T) {
	work := deliveryClone(t)
	_, _, f := gateFixture(t, "")
	deliveryCommit(t, work, dBranch, "a.txt")
	deliveryCommit(t, work, dBranch, "b.txt")
	riskGit(t, work, "push", "-q", "origin", dBranch)
	riskGit(t, work, "branch", "-q", "-f", dBranch, dBranch+"~1")
	deliveryCommit(t, work, dBranch, "c.txt")
	ref, _, err := DeliveryRef(t.TempDir(), work, f)
	if !errors.Is(err, ErrDeliveryBranchAmbiguous) || ref != "" {
		t.Fatalf("DeliveryRef = %q, %v; want ErrDeliveryBranchAmbiguous", ref, err)
	}
	for _, want := range []string{dBranch, "origin/" + dBranch, "--ref"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

// F-0658 crit. 2
func TestDeliveryRefTwoBranchesAsk(t *testing.T) {
	work := deliveryClone(t)
	_, _, f := gateFixture(t, "")
	deliveryCommit(t, work, dBranch, "a.txt")
	deliveryCommit(t, work, "work/other", "b.txt")
	ref, _, err := DeliveryRef(t.TempDir(), work, f)
	if !errors.Is(err, ErrDeliveryBranchAmbiguous) || ref != "" {
		t.Fatalf("DeliveryRef = %q, %v; want ErrDeliveryBranchAmbiguous", ref, err)
	}
	for _, want := range []string{dBranch, "work/other", "--ref"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

// F-0658 crit. 4
func TestDeliveryRefLeavesTheCheckoutWhenHeadCitesOrEpic(t *testing.T) {
	_, _, f := gateFixture(t, "")
	work := deliveryClone(t)
	deliveryCommit(t, work, dBranch, "a.txt")
	riskGit(t, work, "checkout", "-q", dBranch) // HEAD cites the card
	if ref, _, err := DeliveryRef(t.TempDir(), work, f); ref != "" || err != nil {
		t.Errorf("HEAD citing: DeliveryRef = %q, %v; want empty", ref, err)
	}
	riskGit(t, work, "checkout", "-q", "main")
	repoDir, _, epic := epicGateFixture(t, "")
	deliveryCommitFor(t, work, epic.ID, "feat/E-9100-x", "e.txt") // a branch that cites the epic
	if ref, _, err := DeliveryRef(repoDir, work, epic); ref != "" || err != nil {
		t.Errorf("epic: DeliveryRef = %q, %v; want empty", ref, err)
	}
}
