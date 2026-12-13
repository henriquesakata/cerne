package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

const covHead = "# t\n\n## Objetivo e critérios de aceitação\n\n"

// epicCoverageFixture is an epic E-0001 whose criterion 1 cites F-0002
// (implemented, proven, one PR, two rounds), 2 cites F-0003 (done, a criterion
// unmarked, two PRs) and 3 is dispensed; F-0004 is a child no criterion cites.
func epicCoverageFixture(t *testing.T) (proj, repo string) {
	t.Helper()
	proj, repo = nextStepRepo(t)
	child := covHead + "1. QUANDO a O SISTEMA DEVE b.\n2. QUANDO c O SISTEMA DEVE d (verificação manual).\n3. QUANDO e O SISTEMA DEVE f.\n"
	cards := []struct {
		f         store.Feature
		spec, res string
	}{
		{store.Feature{ID: "E-0001", State: domain.StateInDevelopment},
			covHead + "1. QUANDO a O SISTEMA DEVE b, provado por [[F-0002]].\n2. QUANDO c O SISTEMA DEVE d, provado por [[F-0003]].\n3. QUANDO e O SISTEMA DEVE f (verificação manual).\n", ""},
		{store.Feature{ID: "F-0002", Parent: "E-0001", State: domain.StateImplemented, DeliveryMRURL: "https://example.com/pulls/12"},
			child, "## Gauntlet\n\nBarra: x\nRodada 1 — derrota: \"a\"\nRodada 2 — vitória: \"b\"\n"},
		{store.Feature{ID: "F-0003", Parent: "E-0001", State: domain.StateDone, DeliveryMRURLs: []string{"https://example.com/pulls/13", "https://example.com/pulls/14"}},
			child, ""},
		{store.Feature{ID: "F-0004", Parent: "E-0001", State: domain.StateDone}, child, ""},
	}
	for _, c := range cards {
		c.f.Title = "Card " + c.f.ID
		if err := store.SaveFeature(repo, c.f); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{"spec.md": c.spec, "result.md": c.res} {
			p := FeatureDocPath(repo, c.f.ID, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	marks := "package x\n\n// F-0002 crit. 1, 3\n// F-0003 crit. 1\n"
	if err := os.WriteFile(filepath.Join(proj, "x_test.go"), []byte(marks), 0o644); err != nil {
		t.Fatal(err)
	}
	return proj, repo
}

// F-0598 crit. 1
func TestEpicCoverageReport(t *testing.T) {
	proj, repo := epicCoverageFixture(t)
	rep, err := EpicCoverage(repo, proj, "e-0001")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Epic != "E-0001" || len(rep.Criteria) != 3 || rep.Covered != 2 || rep.Open != 1 || !slices.Equal(rep.Uncited, []string{"F-0004"}) {
		t.Fatalf("report = %+v", rep)
	}
	c1, c2, c3 := rep.Criteria[0], rep.Criteria[1], rep.Criteria[2]
	if c1.Verdict != "covered" || len(c1.Cited) != 1 {
		t.Fatalf("criterion 1 = %+v", c1)
	}
	k := c1.Cited[0]
	if k.ID != "F-0002" || k.NotChild || k.State != "implemented" || !slices.Equal(k.PRs, []string{"https://example.com/pulls/12"}) ||
		!slices.Equal(k.Rounds, []lint.RoundOutcome{{N: 1, Outcome: "loss"}, {N: 2, Outcome: "win"}}) || k.Criteria != 3 || k.Tested != 2 || k.Manual != 1 {
		t.Errorf("F-0002 = %+v", k)
	}
	if c2.Verdict != "open" || c2.Why != "the child F-0003 it cites still has a criterion with no test mark" || len(c2.Cited) != 1 {
		t.Fatalf("criterion 2 = %+v", c2)
	}
	if k := c2.Cited[0]; k.State != "done" || len(k.PRs) != 2 || len(k.Rounds) != 0 || k.Tested != 1 || k.Manual != 1 || k.Criteria != 3 {
		t.Errorf("F-0003 = %+v", k)
	}
	if c3.Verdict != "covered" || !c3.Manual || len(c3.Cited) != 0 {
		t.Errorf("criterion 3 = %+v", c3)
	}
}

// F-0598 crit. 4
func TestEpicCoverageRefusesWhatIsNoEpic(t *testing.T) {
	proj, repo := epicCoverageFixture(t)
	before := treeDigest(t, proj)
	_, err := EpicCoverage(repo, proj, "F-0002")
	if !errors.Is(err, ErrNotEpic) || err.Error() != "F-0002 is not an epic: it has no children" {
		t.Fatalf("err = %v, want ErrNotEpic", err)
	}
	if treeDigest(t, proj) != before {
		t.Error("the refusal wrote to the project")
	}
}
