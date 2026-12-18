package app

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// refProject makes projDir a repository on main (one unrelated test file) with
// a branch feat that adds a_test.go (body) in a commit with message msg, and
// leaves the checkout on main.
func refProject(t *testing.T, projDir, body, msg string) {
	t.Helper()
	riskGit(t, projDir, "init", "-q", "-b", "main")
	riskWrite(t, projDir, "other_test.go", "package x\n")
	riskGit(t, projDir, "add", "-A")
	riskGit(t, projDir, "commit", "-q", "-m", "base")
	riskGit(t, projDir, "checkout", "-q", "-b", "feat")
	riskWrite(t, projDir, "a_test.go", body)
	riskGit(t, projDir, "add", "-A")
	riskGit(t, projDir, "commit", "-q", "-m", msg)
	riskGit(t, projDir, "checkout", "-q", "main")
}

// F-0592 crit. 5
func TestCheckCriterionTestsAt_ReadsTheRefsTree(t *testing.T) {
	repoDir, projDir, f := gateFixture(t, "")
	refProject(t, projDir, "package x\n// F-9001 crit. 1, 2\n", "feat (F-9001)")
	if err := CheckCriterionTests(repoDir, projDir, f); !errors.Is(err, ErrCriterionTestMissing) {
		t.Fatalf("without a ref the checkout has no mark: %v", err)
	}
	if err := CheckCriterionTestsAt(repoDir, projDir, f, "feat"); err != nil {
		t.Errorf("a mark only on feat must cover: %v", err)
	}
}

// F-0592 crit. 5
func TestCheckCriterionTestsAt_IgnoresTheDisk(t *testing.T) {
	repoDir, projDir, f := gateFixture(t, "")
	refProject(t, projDir, "package x\n// F-9001 crit. 1\n", "feat (F-9001)")
	riskWrite(t, projDir, "untracked_test.go", "package x\n// F-9001 crit. 1, 2\n")
	if err := CheckCriterionTests(repoDir, projDir, f); err != nil {
		t.Fatalf("the disk covers both: %v", err)
	}
	err := CheckCriterionTestsAt(repoDir, projDir, f, "feat")
	if !errors.Is(err, ErrCriterionTestMissing) || !strings.Contains(err.Error(), "2") {
		t.Errorf("a mark only on the disk must not cover: %v", err)
	}
}

// F-0592 crit. 5
func TestCheckCriterionTestsAt_TestRootInsideTheRepo(t *testing.T) {
	repoDir, projDir, f := gateFixture(t, "")
	riskWrite(t, projDir, ".cernerc", "project_id = \"p\"\nbackend = \"b\"\ntest_roots = [\"tests\"]\n")
	riskGit(t, projDir, "init", "-q", "-b", "main")
	riskWrite(t, projDir, "other_test.go", "package x\n")
	riskGit(t, projDir, "add", "-A")
	riskGit(t, projDir, "commit", "-q", "-m", "base")
	riskGit(t, projDir, "checkout", "-q", "-b", "feat")
	riskWrite(t, projDir, "tests/e2e.spec.ts", "// F-9001 crit. 1, 2\n")
	riskGit(t, projDir, "add", "-A")
	riskGit(t, projDir, "commit", "-q", "-m", "feat (F-9001)")
	riskGit(t, projDir, "checkout", "-q", "main")
	if err := CheckCriterionTestsAt(repoDir, projDir, f, "feat"); err != nil {
		t.Errorf("a mark in a test root on feat must cover: %v", err)
	}
}

// F-0592 crit. 7
func TestCheckCriterionTestsAt_HintsWhenNoCommitCitesTheID(t *testing.T) {
	repoDir, projDir, f := gateFixture(t, "")
	refProject(t, projDir, "package x\n// F-9001 crit. 1\n", "feat (F-9002)")
	err := CheckCriterionTests(repoDir, projDir, f) // main: nothing from main to HEAD
	if !errors.Is(err, ErrCriterionTestMissing) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "no commit from main to HEAD cites F-9001") {
		t.Errorf("no hint on a checkout without the delivery: %v", err)
	}
	err = CheckCriterionTestsAt(repoDir, projDir, f, "feat")
	if want := "no commit from main to feat cites F-9001; no branch of the card was found; if its delivery is on a branch, pass --ref <branch>\n"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want the hint for ref feat: %v", err)
	}
	if i, j := strings.Index(err.Error(), "no commit from"), strings.Index(err.Error(), "problem(s)"); i < 0 || j < i {
		t.Errorf("the hint must open the refusal, before the list: %v", err)
	}
	// a commit that cites the id: no hint
	riskGit(t, projDir, "checkout", "-q", "feat")
	riskGit(t, projDir, "commit", "-q", "--allow-empty", "-m", "more (F-9001)")
	riskGit(t, projDir, "checkout", "-q", "main")
	if err := CheckCriterionTestsAt(repoDir, projDir, f, "feat"); err == nil || strings.Contains(err.Error(), "no commit from") {
		t.Errorf("a cited commit must drop the hint: %v", err)
	}
}

// F-0592 crit. 7
func TestCheckCriterionTestsAt_NoHintForAnEpic(t *testing.T) {
	repoDir, projDir, epic := epicGateFixture(t, "")
	refProject(t, projDir, "package x\n// unrelated\n", "feat (F-9002)")
	riskGit(t, projDir, "checkout", "-q", "feat")
	err := CheckCriterionTests(repoDir, projDir, epic)
	if !errors.Is(err, ErrCriterionTestMissing) || strings.Contains(err.Error(), "no commit from") {
		t.Errorf("an epic is proven by its children, no hint: %v", err)
	}
}

// F-0592 crit. 6
func TestAssessRiskAt_MeasuresTheRef(t *testing.T) {
	repoDir, projDir := t.TempDir(), t.TempDir()
	calibrating(t, projDir, 0)
	riskRepo(t, projDir, nil, cleanChange())
	riskGit(t, projDir, "commit", "-q", "--amend", "-m", "feat (F-0001)")
	riskWrite(t, repoDir, "content/features/F-0001/spec.md", riskSpec)
	riskWrite(t, repoDir, "content/features/F-0001/result.md", riskResult("vitória"))
	riskGit(t, projDir, "checkout", "-q", "main")
	riskWrite(t, projDir, "dirty.txt", "not committed\n")
	f := store.Feature{ID: "F-0001", Facets: []string{"code"}}

	if ra := assessRisk(repoDir, projDir, f); ra.Low() {
		t.Fatalf("the checkout on main is not the delivery: %+v", ra.Held())
	}
	ra := assessRiskAt(repoDir, projDir, "feat/x", f)
	if !ra.Low() {
		t.Fatalf("the ref's delivery is clean and tested, the dirty file is not its own: %v", ra.Held())
	}
	sha := strings.TrimSpace(gitOut(t, projDir, "rev-parse", "feat/x"))
	if ra.Head != sha || ra.Base == "" || !strings.Contains(strings.Join(ra.Files, ","), "internal/x/x.go") {
		t.Errorf("Base/Head/Files = %q/%q/%v, want the ref's (%s)", ra.Base, ra.Head, ra.Files, sha)
	}
}

// F-0592 crit. 5: the skip rules count from the project, as on the disk — a
// project under a directory named like a skipped one (build, vendor) is read.
func TestCheckCriterionTestsAt_ProjectUnderASkippedName(t *testing.T) {
	repoDir, _, f := gateFixture(t, "")
	root := t.TempDir()
	projDir := filepath.Join(root, "dist", "proj")
	riskWrite(t, projDir, "other_test.go", "package x\n")
	riskGit(t, root, "init", "-q", "-b", "main")
	riskGit(t, root, "add", "-A")
	riskGit(t, root, "commit", "-q", "-m", "base")
	riskGit(t, root, "checkout", "-q", "-b", "feat")
	riskWrite(t, projDir, "a_test.go", "package x\n// F-9001 crit. 1, 2\n")
	riskGit(t, root, "add", "-A")
	riskGit(t, root, "commit", "-q", "-m", "feat (F-9001)")
	if err := CheckCriterionTests(repoDir, projDir, f); err != nil { // the disk, on feat
		t.Fatalf("disk: %v", err)
	}
	riskGit(t, root, "checkout", "-q", "main")
	if err := CheckCriterionTestsAt(repoDir, projDir, f, "feat"); err != nil {
		t.Errorf("the ref must agree with the disk: %v", err)
	}
	// the gate stays quiet when no file is found, so count the files too
	if idx, err := scanRefTests(projDir, project.Config{}, "feat"); err != nil || idx.Files != 2 || len(idx.Marks) != 1 {
		t.Errorf("scan = %+v, %v; want both test files and the mark", idx, err)
	}
}

// F-0592 crit. 6: a refusal under --ref names the ref, not HEAD.
func TestAssessRiskAt_NamesTheRefInTheRefusal(t *testing.T) {
	repoDir, projDir := t.TempDir(), t.TempDir()
	riskRepo(t, projDir, nil, cleanChange())
	riskGit(t, projDir, "checkout", "-q", "main")
	ra := assessRiskAt(repoDir, projDir, "feat/x", store.Feature{ID: "F-0002", Facets: []string{"code"}})
	if got := strings.Join(ra.Held(), "\n"); !strings.Contains(got, "to feat/x cites F-0002") || strings.Contains(got, "to HEAD") {
		t.Errorf("held = %q", got)
	}
}
