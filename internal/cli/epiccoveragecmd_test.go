package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const covSpecHead = "# t\n\n## Objetivo e critérios de aceitação\n\n"

// seedCoverageEpic writes E-0001, whose criterion 1 cites F-0002 (implemented,
// proven, one PR, two rounds), 2 cites F-0003 (done, a criterion unmarked, no
// PR), 3 is proven by the epic's own mark and 4 is dispensed; F-0004 is a
// child no criterion cites. The marks sit in a test of the project.
func seedCoverageEpic(t *testing.T, projDir, repoDir string) {
	t.Helper()
	child := covSpecHead + "1. QUANDO a O SISTEMA DEVE b.\n2. QUANDO c O SISTEMA DEVE d (verificação manual).\n"
	cards := []struct {
		f         store.Feature
		spec, res string
	}{
		{store.Feature{ID: "E-0001", State: domain.StateInDevelopment}, covSpecHead +
			"1. QUANDO a O SISTEMA DEVE b, provado por [[F-0002]].\n2. QUANDO c O SISTEMA DEVE d, provado por [[F-0003]].\n" +
			"3. QUANDO e O SISTEMA DEVE f.\n4. QUANDO g O SISTEMA DEVE h (verificação manual).\n", ""},
		{store.Feature{ID: "F-0002", Parent: "E-0001", State: domain.StateImplemented, DeliveryMRURL: "https://example.com/o/r/pulls/12"},
			child, "## Gauntlet\n\nBarra: x\nRodada 1 — derrota: \"a\"\nRodada 2 — vitória: \"b\"\n"},
		{store.Feature{ID: "F-0003", Parent: "E-0001", State: domain.StateDone}, covSpecHead + "1. QUANDO a O SISTEMA DEVE b.\n", ""},
		{store.Feature{ID: "F-0004", Parent: "E-0001", State: domain.StateDone}, child, ""},
	}
	for _, c := range cards {
		c.f.Title = "Card " + c.f.ID
		if err := store.SaveFeature(repoDir, c.f); err != nil {
			t.Fatal(err)
		}
		writeDocRaw(t, repoDir, c.f.ID, "spec.md", c.spec)
		writeDocRaw(t, repoDir, c.f.ID, "result.md", c.res)
	}
	commitBackend(t, repoDir)
	marks := "package x\n\n// F-0002 crit. 1\n// E-0001 crit. 3\n"
	if err := os.WriteFile(filepath.Join(projDir, "x_test.go"), []byte(marks), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F-0598 crit. 1, 5
func TestEpicCoverageCommand(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedCoverageEpic(t, projDir, repoDir)

	out, err := execCerne(t, "epic", "coverage", "e-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("an open criterion must not fail the command: %v\n%s", err, out)
	}
	for _, want := range []string{
		"criterion 1  covered  QUANDO a O SISTEMA DEVE b, provado por [[F-0002]].\n" +
			"    F-0002 implemented  PR https://example.com/o/r/pulls/12  Gauntlet: round 1 loss, round 2 win  tests: 1/2 marked, 1 manual\n",
		"criterion 2  open  QUANDO c O SISTEMA DEVE d, provado por [[F-0003]].\n" +
			"    why: the child F-0003 it cites still has a criterion with no test mark\n" +
			"    F-0003 done  no PR  Gauntlet: no round recorded  tests: 0/1 marked, 0 manual\n",
		"criterion 3  covered  QUANDO e O SISTEMA DEVE f.\n    test: x_test.go:4 (E-0001 crit. 3)\n",
		"criterion 4  covered  QUANDO g O SISTEMA DEVE h (verificação manual).\n    (manual verification)\n",
		"total: 3 covered, 1 open\n",
		"children no criterion cites: F-0004\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	js, err := execCerne(t, "epic", "coverage", "E-0001", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("--json: %v\n%s", err, js)
	}
	var rep app.EpicCoverageReport
	if err := json.Unmarshal([]byte(js), &rep); err != nil {
		t.Fatalf("--json is not the report: %v\n%s", err, js)
	}
	if len(rep.Criteria) != strings.Count("\n"+out, "\ncriterion ") || rep.Covered != 3 || rep.Open != 1 ||
		len(rep.Uncited) != 1 || rep.Uncited[0] != "F-0004" {
		t.Fatalf("--json = %+v, want the text's 4 criteria and totals", rep)
	}
	for _, c := range rep.Criteria {
		if !strings.Contains(out, "criterion "+strconv.Itoa(c.N)+"  "+c.Verdict+"  ") {
			t.Errorf("--json criterion %d is %s, the text disagrees", c.N, c.Verdict)
		}
	}
	if k := rep.Criteria[0].Cited[0]; k.ID != "F-0002" || k.State != "implemented" || len(k.PRs) != 1 || len(k.Rounds) != 2 || k.Tested != 1 || k.Manual != 1 || k.Criteria != 2 {
		t.Errorf("--json F-0002 = %+v", k)
	}
	if m := rep.Criteria[2].Marks; len(m) != 1 || m[0] != "x_test.go:4" {
		t.Errorf("--json epic marks = %v", m)
	}
}

// F-0598 crit. 4
func TestEpicCoverageRefusesAFeatureWithNoChildren(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedCoverageEpic(t, projDir, repoDir)
	out, err := execCerne(t, "epic", "coverage", "F-0002", "--dir", projDir)
	if !errors.Is(err, app.ErrNotEpic) || err.Error() != "F-0002 is not an epic: it has no children" {
		t.Fatalf("err = %v, want the refusal\n%s", err, out)
	}
	if strings.Contains(out, "criterion") {
		t.Errorf("the refusal printed a report:\n%s", out)
	}
}

// F-0598 crit. 1, 5: a bug child shows its regression marks, an exempt bar
// says so, and a cited non-child next to the epic's own mark is marked ignored.
func TestEpicCoverageProofLines(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cards := []struct {
		f         store.Feature
		spec, res string
	}{
		{store.Feature{ID: "E-0001", State: domain.StateInDevelopment}, covSpecHead +
			"1. QUANDO a O SISTEMA DEVE b, provado por [[B-0005]].\n2. QUANDO c O SISTEMA DEVE d, provado por [[B-0006]].\n" +
			"3. QUANDO e O SISTEMA DEVE f, provado por [[F-0002]].\n4. QUANDO g O SISTEMA DEVE h, provado por [[B-0056]].\n", ""},
		{store.Feature{ID: "B-0005", Parent: "E-0001", State: domain.StateDone}, covSpecHead + "1. QUANDO a O SISTEMA DEVE b.\n", ""},
		{store.Feature{ID: "B-0006", Parent: "E-0001", State: domain.StateDone}, covSpecHead + "1. QUANDO a O SISTEMA DEVE b.\n", ""},
		{store.Feature{ID: "F-0002", Parent: "E-0001", State: domain.StateDone}, covSpecHead + "1. QUANDO a O SISTEMA DEVE b (verificação manual).\n",
			"## Gauntlet\n\nBarra: não aplicável (só docs)\n"},
	}
	for _, c := range cards {
		c.f.Title = "Card " + c.f.ID
		if err := store.SaveFeature(repoDir, c.f); err != nil {
			t.Fatal(err)
		}
		writeDocRaw(t, repoDir, c.f.ID, "spec.md", c.spec)
		writeDocRaw(t, repoDir, c.f.ID, "result.md", c.res)
	}
	commitBackend(t, repoDir)
	marks := "package x\n\n// B-0005\n// B-0005 again\n// E-0001 crit. 4\n"
	if err := os.WriteFile(filepath.Join(projDir, "x_test.go"), []byte(marks), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := execCerne(t, "epic", "coverage", "E-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{
		"B-0005 done  no PR  Gauntlet: no round recorded  regression test: 2 marks\n",
		"B-0006 done  no PR  Gauntlet: no round recorded  regression test: none\n",
		"F-0002 done  no PR  Gauntlet: exempt  tests:",
		"B-0056 is not a child of E-0001 (ignored: the epic's own mark covers it)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	js, err := execCerne(t, "epic", "coverage", "E-0001", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var rep app.EpicCoverageReport
	if err := json.Unmarshal([]byte(js), &rep); err != nil {
		t.Fatal(err)
	}
	if k := rep.Criteria[0].Cited[0]; !k.Bug || k.BugMarks != 2 {
		t.Errorf("--json B-0005 = %+v, want bug with 2 marks", k)
	}
	if k := rep.Criteria[2].Cited[0]; !k.Exempt {
		t.Errorf("--json F-0002 = %+v, want exempt", k)
	}
}
