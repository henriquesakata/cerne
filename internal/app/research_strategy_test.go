package app

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// F-0718 crit. 5: the model a refusal prints asks for the strategy tested, in
// the method, and for the untested ones, in the gaps; a body without them is
// still accepted.
func TestResearchModelAsksForTheStrategy(t *testing.T) {
	for _, l := range []doclang.Lang{doclang.EN, doclang.PT} {
		s := doclang.Sections(doclang.Research, l)
		model := researchModel(l)
		method, rest, _ := strings.Cut(model, "## "+s[1])
		_, gaps, _ := strings.Cut(rest, "## "+s[2])
		if !strings.Contains(method, "the strategy you tested") {
			t.Errorf("%s: the method does not ask for the strategy:\n%s", l, method)
		}
		if !strings.Contains(gaps, "strategies you did not test that could change the result") {
			t.Errorf("%s: the gaps do not ask for the untested strategies:\n%s", l, gaps)
		}
	}
	body := "## Método\nli a documentação\n\n## Achados\nnada muda\n\n## Lacunas\nnenhuma\n"
	if err := checkResearchBody(t.TempDir(), body); err != nil {
		t.Fatalf("a body without the strategy lines was refused: %v", err)
	}
}
