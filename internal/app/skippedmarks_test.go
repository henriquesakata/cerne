package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// skippedBoth marks criteria 1 and 2 of F-9001, the second in a skipped test.
func skippedBoth() string {
	return strings.Join([]string{
		"package x",
		"// F-9001 crit. 1",
		"func TestA(t *testing.T) {}",
		"// F-9001 crit. 2",
		"func TestB(t *testing.T) {",
		"\tt.Skip()",
		"}",
	}, "\n")
}

// wantSkipped wants text to point at the skipped mark of file:line.
func wantSkipped(t *testing.T, what, text, at string) {
	t.Helper()
	if !strings.Contains(text, at) || !strings.Contains(text, "always skipped") {
		t.Errorf("%s = %q, want the skipped mark at %s", what, text, at)
	}
}

// F-0833 crit. 1, 2: the complete's gate, for a feature and for a bug, and the
// result line a mark spares.
func TestSkippedMark_Complete(t *testing.T) {
	repoDir, projDir, f := gateFixture(t, skippedBoth())
	marked, err := criterionGate(repoDir, projDir, f, "")
	if !errors.Is(err, ErrCriterionTestMissing) {
		t.Fatalf("err = %v, want refusal", err)
	}
	wantSkipped(t, "refusal", err.Error(), "a_test.go:4")
	if len(marked) != 1 || marked[0] != 1 {
		t.Errorf("marked = %v: the result still owes criterion 2", marked)
	}
	if got := checkoutMarks(repoDir, projDir, f); len(got) != 1 {
		t.Errorf("checkout marks = %v", got)
	}
	bug := store.Feature{ID: "B-9001", Title: "Bug", State: f.State}
	bugDir := t.TempDir()
	riskWrite(t, bugDir, "b_test.go", strings.ReplaceAll(skippedBoth(), "F-9001 crit. 2", "B-9001"))
	ev := domain.NewEvent(bug.ID, "feature.started", nil, "agent")
	ev.At = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	err = CheckCriterionTests(repoDir, bugDir, bug)
	if !errors.Is(err, ErrCriterionTestMissing) {
		t.Fatalf("bug err = %v, want refusal", err)
	}
	wantSkipped(t, "bug refusal", err.Error(), "b_test.go:4")
}

// F-0833 crit. 1: the delivery read from another branch, and the same content
// under a name whose language holds no such skip.
func TestSkippedMark_OtherBranch(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	repoDir, projDir, f := gateFixture(t, "")
	cfg := marksProject(t, projDir)
	refProject(t, projDir, skippedBoth(), "feat (F-9001)")
	cfg = marksProject(t, projDir)
	for range 2 { // read, then from what is kept
		err := CheckCriterionTestsAt(repoDir, projDir, f, "feat")
		if !errors.Is(err, ErrCriterionTestMissing) {
			t.Fatalf("err = %v, want refusal", err)
		}
		wantSkipped(t, "refusal", err.Error(), "a_test.go:4")
	}
	riskGit(t, projDir, "checkout", "-q", "feat")
	body, err := os.ReadFile(filepath.Join(projDir, "a_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	riskWrite(t, projDir, "a.test.rb", string(body))
	riskGit(t, projDir, "add", "-A")
	riskGit(t, projDir, "commit", "-q", "-m", "twin (F-9001)")
	riskGit(t, projDir, "checkout", "-q", "main")
	idx, err := scanRefTests(projDir, cfg, "feat")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, m := range idx.Marks {
		got[m.File] = got[m.File] || m.Skipped
	}
	if !got["a_test.go"] || got["a.test.rb"] {
		t.Errorf("skipped by file = %v, want the Go one only", got)
	}
}

// F-0833 crit. 1, 2: the acceptance by risk.
func TestSkippedMark_Risk(t *testing.T) {
	repoDir, projDir, f := gateFixture(t, skippedBoth())
	riskGit(t, projDir, "init", "-q", "-b", "main")
	riskGit(t, projDir, "add", "-A")
	riskGit(t, projDir, "commit", "-q", "-m", "the tree")
	c, tested := riskTests(repoDir, projDir, f)
	if c.Holds || tested != "1/2" {
		t.Errorf("= holds %v, tested %q", c.Holds, tested)
	}
	wantSkipped(t, "risk", c.Found, "a_test.go:4")
}

// F-0833 crit. 1, 2: the epic coverage, its own mark and its children's.
func TestSkippedMark_EpicCoverage(t *testing.T) {
	proj, repo := epicCoverageFixture(t)
	riskWrite(t, proj, "x_test.go", strings.Join([]string{
		"package x",
		"// F-0002 crit. 1, 3",
		"// F-0003 crit. 1",
		"// E-0001 crit. 2",
		"// F-0003 crit. 3",
		"func TestA(t *testing.T) {",
		"\tt.Skip()",
		"}",
	}, "\n"))
	rep, err := EpicCoverage(repo, proj, "E-0001")
	if err != nil {
		t.Fatal(err)
	}
	c1, c2 := rep.Criteria[0], rep.Criteria[1]
	if c1.Verdict != "open" || c2.Verdict != "open" || len(c2.Marks) != 0 {
		t.Fatalf("criteria 1, 2 = %+v %+v", c1, c2)
	}
	wantSkipped(t, "criterion 1", c1.Why, "x_test.go:2")
	wantSkipped(t, "criterion 2", c2.Why, "x_test.go:4")
	wantSkipped(t, "child line", c2.Cited[0].Skipped, "x_test.go:5")
	if c2.Cited[0].Tested != 0 {
		t.Errorf("F-0003 tested = %d", c2.Cited[0].Tested)
	}
	// F-0833 crit. 7: an epic started before the rule takes them as before
	ev := domain.NewEvent("E-0001", "feature.started", nil, "agent")
	ev.At = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.AppendEvent(repo, ev); err != nil {
		t.Fatal(err)
	}
	old, err := EpicCoverage(repo, proj, "E-0001")
	if err != nil {
		t.Fatal(err)
	}
	if c := old.Criteria[1]; c.Verdict != "covered" || len(c.Marks) != 1 || c.Cited[0].Tested == 0 || c.Cited[0].Skipped != "" {
		t.Errorf("old epic criterion 2 = %+v", c)
	}
}

// A child bug's skipped mark is no regression test in the epic's coverage.
// F-0833 crit. 2
func TestSkippedMark_EpicCoverageChildBug(t *testing.T) {
	proj, repo := epicCoverageFixture(t)
	bug := store.Feature{ID: "B-0005", Title: "Bug", Parent: "E-0001", State: domain.StateDone}
	if err := store.SaveFeature(repo, bug); err != nil {
		t.Fatal(err)
	}
	riskWrite(t, repo, filepath.Join("content", "features", "E-0001", "spec.md"), covHead+"1. QUANDO a O SISTEMA DEVE b, provado por [[B-0005]].\n")
	riskWrite(t, proj, "x_test.go", strings.Join([]string{"package x", "// B-0005", "func TestA(t *testing.T) {", "\tt.Skip()", "}"}, "\n"))
	rep, err := EpicCoverage(repo, proj, "E-0001")
	if err != nil {
		t.Fatal(err)
	}
	k := rep.Criteria[0].Cited[0]
	if !k.Bug || k.BugMarks != 0 {
		t.Errorf("child bug = %+v", k)
	}
	wantSkipped(t, "child bug line", k.Skipped, "x_test.go:2")
}

// A card started before the rule keeps its acceptance by risk.
// F-0833 crit. 7
func TestSkippedMark_RiskOfAnOldCard(t *testing.T) {
	repoDir, projDir, f := gateFixture(t, skippedBoth())
	f.ID = "F-9002" // its own start, before the rule
	riskWrite(t, repoDir, filepath.Join("content", "features", f.ID, "spec.md"), gateSpec)
	riskWrite(t, projDir, "a_test.go", strings.ReplaceAll(skippedBoth(), "F-9001", f.ID))
	ev := domain.NewEvent(f.ID, "feature.started", nil, "agent")
	ev.At = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	riskGit(t, projDir, "init", "-q", "-b", "main")
	riskGit(t, projDir, "add", "-A")
	riskGit(t, projDir, "commit", "-q", "-m", "the tree")
	if c, tested := riskTests(repoDir, projDir, f); !c.Holds || tested != "2/2" {
		t.Errorf("= holds %v, tested %q, found %q", c.Holds, tested, c.Found)
	}
}
