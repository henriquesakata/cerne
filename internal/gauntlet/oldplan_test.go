package gauntlet

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// F-0803 crit. 10: a plan of the old model gives the bundle origin/main gave,
// byte for byte. The .bundle files were written by that code.
func TestAssembleOldPlanIsUnchanged(t *testing.T) {
	specs := map[string]struct {
		lang doclang.Lang
		spec string
	}{
		"pt": {doclang.PT, specPT},
		"en": {doclang.EN, "## Goal and acceptance criteria\n\n1. WHEN a THE SYSTEM SHALL b.\n"},
	}
	for name, tc := range specs {
		plan, err := os.ReadFile("testdata/oldplan-" + name + ".md")
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile("testdata/oldplan-" + name + ".bundle")
		if err != nil {
			t.Fatal(err)
		}
		got, err := Assemble(Input{Lang: tc.lang, Spec: tc.spec, Plan: string(plan), Diff: "d"})
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s: bundle changed:\n%s\n--- want ---\n%s", name, got, want)
		}
	}
}

// F-0803 crit. 10: of the new model the critic gets the rules, the traps and
// the author's own sections, never the order.
func TestAssembleNewPlan(t *testing.T) {
	cases := map[string]struct {
		plan        string
		has, hasNot []string
	}{
		"pt": {"## Regras que valem aqui\n\n- regra (N-0001)\n\n## Armadilhas\n\n- borda\n\n## Ordem\n\nprimeiro\n\n## Contratos do TL\n\n- c\n",
			[]string{"## Regras que valem aqui", "- regra (N-0001)", "## Armadilhas", "## Contratos do TL"}, []string{"## Ordem", "primeiro"}},
		"en": {"## Rules that apply here\n\n- rule\n\n## Traps\n\n- edge\n\n## order\n\nfirst\n",
			[]string{"## Rules that apply here", "## Traps", "- edge"}, []string{"## order", "first"}},
	}
	for name, tc := range cases {
		got, err := Assemble(Input{Lang: doclang.PT, Spec: specPT, Plan: tc.plan, Diff: "d"})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range tc.has {
			if !strings.Contains(got, s) {
				t.Errorf("%s: missing %q in:\n%s", name, s, got)
			}
		}
		for _, s := range tc.hasNot {
			if strings.Contains(got, s) {
				t.Errorf("%s: unexpected %q in:\n%s", name, s, got)
			}
		}
	}
}
