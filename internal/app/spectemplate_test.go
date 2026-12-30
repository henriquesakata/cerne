package app

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/spectmpl"
)

// fillSections writes under each of the template's headings what text gives
// for it, keeping the template's guidance lines.
func fillSections(stub string, text func(section string) string) string {
	for _, s := range doclang.Sections(doclang.Spec, doclang.PT) {
		stub = strings.Replace(stub, "\n## "+s+"\n", "\n## "+s+"\n"+text(s)+"\n", 1)
	}
	return stub
}

// assertSpecPasses: nothing stops the approve of spec, and no lint finding is
// about its text.
func assertSpecPasses(t *testing.T, spec string, gauntlet bool) {
	t.Helper()
	repoDir := seedCard(t, []string{"code"}, []string{"cli"}, nil, nil)
	writeSpecFixture(t, repoDir, "F-0001", "---\ncerne_id: F-0001\n---\n\n"+spec)
	imps, err := approveReadiness(repoDir, "F-0001", gauntlet)
	if err != nil || len(imps) != 0 {
		t.Fatalf("readiness = %+v, %v; want no impediment for:\n%s", imps, err, spec)
	}
	findings, err := lint.Run(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		// Without the Gauntlet its lint rules are filtered out by the reader (F-0364).
		if f.Rule == lint.RuleIncompleteDoc || gauntlet && f.Rule == lint.RuleSpecMissingBar {
			t.Errorf("lint %s: %s", f.Rule, f.Detail)
		}
	}
}

const testBar = "Barra: não aplicável (mudança local) — padrão alternativo: teste nomeado"

// F-0796 crit. 8: a spec written on the template of before passes as it did,
// and the empty one still reads as a stub.
func TestSpecOfTheTemplateBeforeStillPasses(t *testing.T) {
	old, err := os.ReadFile("testdata/spec_stub_before_f0796.md")
	if err != nil {
		t.Fatal(err)
	}
	if doccheck.HasRealContent(old) {
		t.Fatal("the empty stub of the template before reads as written")
	}
	assertSpecPasses(t, "**Nível:** padrão\n\n"+fillSections(string(old), func(s string) string {
		if s == "Verificação" {
			return testBar
		}
		return "Texto de " + s + "."
	}), true)
}

// F-0796 crit. 9: a new spec with "N/A" wherever the template allows it
// passes, with the Gauntlet (the bar stays) and without it.
func TestNewSpecWithNAPasses(t *testing.T) {
	write := func(verification string) func(string) string {
		return func(s string) string {
			switch s {
			case "Problema", "Objetivo e critérios de aceitação":
				return "Texto de " + s + "."
			case "Verificação":
				return verification
			}
			return "N/A"
		}
	}
	t.Run("gauntlet", func(t *testing.T) {
		assertSpecPasses(t, "**Nível:** padrão\n\n"+fillSections(spectmpl.Stub("t"), write(testBar)), true)
	})
	t.Run("light", func(t *testing.T) {
		assertSpecPasses(t, "**Nível:** padrão\n\n"+fillSections(spectmpl.WithoutGauntlet(spectmpl.Stub("t")), write("N/A")), false)
	})
}
