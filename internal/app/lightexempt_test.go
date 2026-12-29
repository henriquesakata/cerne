package app

import (
	"os"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0779 crit. 6, 8: a light card with an exempt bar owes no Gauntlet record,
// so the three readers of the record say exempt where the section is absent.
func TestLightCardWithoutARecordReadsExempt(t *testing.T) {
	proj, repo := nextStepRepo(t)
	const short = "## Resultado\n\nok\n\n## Aceitação\n\nfeito\n"
	spec := func(level, bar string) string { return "# t\n\n**Nível:** " + level + "\n\n## Verificação\n\n" + bar + "\n" }
	const waived, na, named = "Barra: dispensada por decisão humana (\"sem\")", "Barra: não aplicável (os testes bastam)", "Barra: ref — acesso"
	for _, c := range []struct {
		id, spec, result string
		verdict          string // accept queue
		risk             string
		exempt           bool // epic coverage
	}{
		{"F-0001", spec("leve", na), short, "exempt", "exempt", true},
		{"F-0002", spec("leve", waived), short, "exempt", "exempt", true},
		{"B-0001", spec("leve", na), short, "exempt", "exempt", true},
		{"F-0003", spec("padrão", na), short, NotInformed, "none", false},
		{"F-0004", spec("leve", named), short, NotInformed, "none", false},
		// A section that is there is read as before.
		{"F-0005", spec("leve", na), short + "\n## Gauntlet\n\nBarra: ref — acesso\nRodada 1 — vitória: \"a\"\n", "win", "win", false},
		{"F-0006", spec("leve", na), "", NotInformed, "none", false},
	} {
		f := store.Feature{ID: c.id, Title: c.id, State: domain.StateImplemented}
		if err := store.SaveFeature(repo, f); err != nil {
			t.Fatal(err)
		}
		nextStepDoc(t, repo, c.id, "spec.md", c.spec)
		if err := os.WriteFile(FeatureDocPath(repo, c.id, "result.md"), []byte(c.result), 0o644); err != nil {
			t.Fatal(err)
		}
		rows, err := AcceptQueue(repo)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.ID == c.id && r.Gauntlet != c.verdict {
				t.Errorf("%s accept queue = %q, want %q", c.id, r.Gauntlet, c.verdict)
			}
		}
		if got := assessRisk(repo, proj, f).Verdict; got != c.risk {
			t.Errorf("%s risk verdict = %q, want %q", c.id, got, c.risk)
		}
		if got := coverageChild(repo, c.id, []store.Feature{f}, lint.TestIndex{}).Exempt; got != c.exempt {
			t.Errorf("%s coverage exempt = %v, want %v", c.id, got, c.exempt)
		}
	}
}

// F-0779 crit. 7: the bar counts as the level does, by the spec the person
// approved: writing an exemption after the approve waives no record.
func TestLightBarEditedAfterTheApproveStillOwesTheRecord(t *testing.T) {
	_, repo := nextStepRepo(t)
	const result = "## Resultado\n\nok\n\n## Aceitação\n\nfeito\n"
	if err := store.SaveFeature(repo, store.Feature{ID: "F-0001", Title: "a", State: domain.StateApproved}); err != nil {
		t.Fatal(err)
	}
	nextStepDoc(t, repo, "F-0001", "spec.md", "# t\n\n**Nível:** leve\n\n## Verificação\n\nBarra: ref — acesso\n")
	if err := keepApprovedSpec(repo, "F-0001"); err != nil {
		t.Fatal(err)
	}
	nextStepDoc(t, repo, "F-0001", "spec.md", "# t\n\n**Nível:** leve\n\n## Verificação\n\nBarra: não aplicável (x)\n")
	if lint.OwesNoRecord(repo, "F-0001", []byte(result)) {
		t.Error("the approved bar has a name: the card owes its record")
	}
}
