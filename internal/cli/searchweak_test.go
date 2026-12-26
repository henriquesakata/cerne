package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

const weakLine = "Nothing in force covers most of this search; the closest come last.\n"

// weakFixture: a card with the whole question, a note that shares two of its
// words and a note that shares none.
func weakFixture(t *testing.T) string {
	t.Helper()
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Cartao 1", 1)
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Estorno das parcelas do boleto vencido."))
	seedNote(t, repoDir, "N-0001", domain.NoteActive, "Rotate the key", "Rotate the signing key.")
	seedNote(t, repoDir, "N-0002", domain.NoteActive, "Moeda", "O boleto vencido sai em reais.")
	search(t, projDir, "zzzz") // builds the index
	return projDir
}

// F-0750 crit. 4: when nothing in force covers most of the question, the other
// results come first and the group after, with the warning, and nothing is lost.
func TestSearchWeakGroupComesLast(t *testing.T) {
	projDir := weakFixture(t)
	want := weakLine + "\nOther results:\nF-0001 [candidate] Cartao 1\n"
	// The list holds every match here, so the note keeps its place in it.
	got := search(t, projDir, "estorno parcelas boleto vencido")
	if !strings.HasPrefix(got, want) || strings.Count(got, "N-0002 ") != 1 {
		t.Errorf("summary =\n%s", got)
	}
	got = search(t, projDir, "estorno parcelas boleto vencido", "--limit", "1")
	if want := want + "\nIn force, loosely related:\nN-0002 [active] Moeda\n"; !strings.HasPrefix(got, want) {
		t.Errorf("--limit 1 =\n%s\nwant\n%s", got, want)
	}
	got = search(t, projDir, "estorno parcelas boleto vencido", "--details")
	if !strings.HasPrefix(got, want[:len(want)-1]) || strings.Contains(got, "In force now") || !strings.Contains(got, "N-0002 ") {
		t.Errorf("--details =\n%s", got)
	}
	// Half of the question or more: the group opens the answer, as always; so
	// does a match of the query as written.
	for _, q := range []string{"moeda boleto", "boleto", `"vencido sai" OR estorno`} {
		if got := search(t, projDir, q); !strings.HasPrefix(got, "In force now:\nN-0002 ") || strings.Contains(got, weakLine) {
			t.Errorf("%q =\n%s", q, got)
		}
	}
}

// F-0750 crit. 9: --json and the MCP tool bring the same order and warning.
func TestSearchWeakGroupJSONAndMCP(t *testing.T) {
	projDir := weakFixture(t)
	const q = "estorno parcelas boleto vencido"
	cs, _, stop := startMCP(t, projDir)
	brief := callTool(t, cs, "search", map[string]any{"query": q})
	full := callTool(t, cs, "search", map[string]any{"query": q, "details": true})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if !strings.HasPrefix(brief, weakLine+"\nOther results:\n") {
		t.Errorf("mcp summary:\n%s", brief)
	}
	for name, got := range map[string]string{"json": search(t, projDir, q, "--json"), "mcp": full} {
		results, current := strings.Index(got, `"results": [`), strings.Index(got, `"current": [`)
		if results < 0 || current < results || !strings.Contains(got, `"weak_in_force": true`) || !strings.Contains(got[current:], "N-0002") {
			t.Errorf("%s:\n%s", name, got)
		}
	}
	got := search(t, projDir, "boleto", "--json")
	if strings.Index(got, `"current": [`) > strings.Index(got, `"results": [`) || strings.Contains(got, "weak_in_force") {
		t.Errorf("a group that covers the question:\n%s", got)
	}
}
