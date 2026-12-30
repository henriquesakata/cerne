package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0809 crit. 11: with the feature flow off, an empty base is not told to run
// a command the project refuses; brief and status suggest a note or a
// reference. With it on, the three lines stay.
func TestEmptyBaseHints(t *testing.T) {
	projDir, _, _ := setupProject(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	forms := [][]string{{"brief"}, {"status"}, {"feature", "list"}}
	for _, f := range forms {
		if out := run(f...); !strings.Contains(out, "with 'cerne feature new'") {
			t.Errorf("%v with the flow on:\n%s", f, out)
		}
	}
	if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	for _, f := range forms {
		out := run(f...)
		if strings.Contains(out, "feature new") {
			t.Errorf("%v with the flow off suggests a refused command:\n%s", f, out)
		}
		if f[0] != "feature" && (!strings.Contains(out, "cerne note new") || !strings.Contains(out, "cerne reference new")) {
			t.Errorf("%v with the flow off: no note or reference:\n%s", f, out)
		}
	}
}
