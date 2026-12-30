package plantmpl_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/plantmpl"
	"github.com/henriquesakata/cerne/internal/spectmpl"
)

var langs = []doclang.Lang{doclang.PT, doclang.EN}

// F-0803 crit. 1: three sections, in this order, in both languages.
func TestSectionsCanonical(t *testing.T) {
	want := map[doclang.Lang][]string{
		doclang.PT: {"Regras que valem aqui", "Armadilhas", "Ordem"},
		doclang.EN: {"Rules that apply here", "Traps", "Order"},
	}
	if !reflect.DeepEqual(plantmpl.Sections, want[doclang.PT]) {
		t.Errorf("Sections = %v", plantmpl.Sections)
	}
	for _, l := range langs {
		prev, body := -1, plantmpl.BodyIn(l)
		for _, s := range want[l] {
			i := strings.Index(body, "\n## "+s+"\n")
			if i <= prev {
				t.Errorf("%s: section %q missing or out of order", l, s)
			}
			prev = i
		}
		if got := strings.Count(body, "\n## "); got != 3 {
			t.Errorf("%s: %d sections, want 3", l, got)
		}
	}
}

// F-0803 crit. 2: the empty section is deleted, one line may be the whole
// plan, and that line is what the start gate accepts.
func TestGuidanceAllowsOneLine(t *testing.T) {
	for l, want := range map[doclang.Lang][]string{
		doclang.PT: {"apague a seção", "uma linha", "Nada a acrescentar à spec.", "[ESCLARECER: "},
		doclang.EN: {"delete the section", "one line", "Nothing to add to the spec.", "[CLARIFY: "},
	} {
		for _, w := range want {
			if !strings.Contains(plantmpl.BodyIn(l), w) {
				t.Errorf("%s: guidance missing %q", l, w)
			}
		}
	}
	doc := "---\ncerne_id: F-0001\n---\n\n# T\n\nNothing to add to the spec.\n"
	if !doccheck.HasRealContent([]byte(doc)) {
		t.Error("the one-line plan reads as a stub")
	}
	if !strings.Contains(plantmpl.Body, spectmpl.AmbiguityMarker) {
		t.Error("PT body lost the ambiguity marker")
	}
}

// F-0803 crit. 3: no task list, strategy, definition of done, spec link,
// branch or bar is asked for.
func TestBodyAsksForNoScript(t *testing.T) {
	for _, l := range langs {
		for _, h := range doclang.LegacyPlanSections(l) {
			if strings.Contains(plantmpl.BodyIn(l), "## "+h) {
				t.Errorf("%s: still has %q", l, h)
			}
		}
		for _, bad := range []string{"**Spec:**", "**Branch:**", "Gauntlet", "spec.md", "Status:"} {
			if strings.Contains(plantmpl.BodyIn(l), bad) {
				t.Errorf("%s: still asks for %q", l, bad)
			}
		}
	}
}

func TestStub(t *testing.T) {
	s := plantmpl.Stub("  Conciliação bancária  ")
	if !strings.HasPrefix(s, "# Conciliação bancária\n\n") || !strings.Contains(s, plantmpl.Body) {
		t.Fatalf("Stub = trimmed title + Body, got:\n%s", s)
	}
}

// F-0803 crit. 4: the unfilled plan reads as empty, new model and old, in both
// languages, with and without children.
func TestStubReadsAsStub(t *testing.T) {
	kids := []plantmpl.EpicChild{{ID: "T-0001", Title: "x"}}
	for _, l := range langs {
		for _, children := range [][]plantmpl.EpicChild{nil, kids} {
			for name, stub := range map[string]string{
				"new": plantmpl.StubForEpicIn(l, "T", children),
				"old": plantmpl.LegacyStubForEpicIn(l, "T", children),
			} {
				if doccheck.HasRealContent([]byte("---\ncerne_id: F-0001\n---\n\n" + stub)) {
					t.Errorf("%s %s (%d children) reads as real content:\n%s", l, name, len(children), stub)
				}
			}
		}
	}
}

func TestBodyPullsConventionNotes(t *testing.T) {
	for _, l := range langs {
		for _, want := range []string{"cerne note tags", "note list --component", "N-NNNN"} {
			if !strings.Contains(plantmpl.BodyIn(l), want) {
				t.Errorf("%s: missing %q", l, want)
			}
		}
	}
}

func TestStubForEpicNoChildren(t *testing.T) {
	title := "Conciliação bancária"
	if got, want := plantmpl.StubForEpic(title, nil), plantmpl.Stub(title); got != want {
		t.Fatalf("StubForEpic with no children must equal Stub:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// F-0803 crit. 5: the execution map lands in the Order section, in the same
// line format.
func TestStubForEpicWithChildren(t *testing.T) {
	children := []plantmpl.EpicChild{
		{ID: "T-0001", Title: "room manager no server"},
		{ID: "T-0003", Title: "UI WarRoom"},
	}
	s := plantmpl.StubForEpic("Épico X", children)
	_, order, ok := strings.Cut(s, "\n## Ordem\n")
	if !ok {
		t.Fatalf("no Ordem section:\n%s", s)
	}
	for _, want := range []string{
		"Etapa 1: T-0001 (room manager no server)",
		"Etapa 2: T-0003 (UI WarRoom)",
		"TODO: agrupe em etapas — mesma etapa = paralelas",
	} {
		if !strings.Contains(order, want) {
			t.Errorf("missing %q in the Ordem section:\n%s", want, s)
		}
	}
}
