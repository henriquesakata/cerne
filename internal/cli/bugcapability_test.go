package cli

import (
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0775 crit. 6: bug new takes --capability; the one passed wins over the one
// --fixes lends, and without it the bug still inherits.
func TestBugNewCapability(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, repoDir := setupProject(t)
	run := func(args ...string) {
		t.Helper()
		if out, err := execCerne(t, append(args, "--dir", projDir)...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	run("capability", "new", "Cobrança")
	run("capability", "new", "Relatórios")
	run("feature", "new", "Entregue", "--context", "c", "--capability", "C-0001")
	run("bug", "new", "Salvar quebra", "--context", "c", "--level", "leve", "--capability", "C-0002")
	run("bug", "new", "Exportar falha", "--context", "c", "--level", "leve", "--fixes", "F-0001")
	run("bug", "new", "Somar erra", "--context", "c", "--level", "leve", "--fixes", "F-0001", "--capability", "C-0002")
	for id, want := range map[string]string{"B-0001": "C-0002", "B-0002": "C-0001", "B-0003": "C-0002"} {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil || !slices.Equal(f.Capabilities, []string{want}) {
			t.Errorf("%s capabilities = %v (%v), want [%s]", id, f.Capabilities, err, want)
		}
	}
}
