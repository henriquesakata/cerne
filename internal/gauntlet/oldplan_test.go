package gauntlet

import (
	"os"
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

