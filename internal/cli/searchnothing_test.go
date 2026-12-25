package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

const nothingLine = "Nothing in force covers this search.\n"

// nothingFixture: a card and no note with "parcelas", a note about something
// else.
func nothingFixture(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	id := newFeature(t, projDir, "Cartao 1", 1)
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "As parcelas do cartao no extrato."))
	seedNote(t, repoDir, "N-0001", domain.NoteActive, "Rotate the key", "Rotate the signing key.")
	search(t, projDir, "zzzz") // builds the index
	return projDir, repoDir
}

// F-0742 crit. 4: with nothing above the floor the answer opens saying so, and
// the other results go under their own title, in the summary and in --details.
func TestSearchNothingInForce(t *testing.T) {
	projDir, _ := nothingFixture(t)
	want := nothingLine + "\nOther results:\nF-0001 [candidate] Cartao 1\n"
	if got := search(t, projDir, "parcelas"); got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
	got := search(t, projDir, "parcelas", "--details")
	if !strings.HasPrefix(got, nothingLine+"\nOther results:\nF-0001 [candidate] Cartao 1") || strings.Contains(got, "In force now") {
		t.Fatalf("--details =\n%s", got)
	}
	// Lines with only some of the terms keep their warning.
	want = nothingLine + "\nOther results:\n" + broadenedNotice + "\nF-0001 [candidate] Cartao 1\n"
	if got := search(t, projDir, "parcelas extrato yeti"); got != want {
		t.Fatalf("partial = %q, want %q", got, want)
	}
	// Nothing at all keeps its own line; --per-doc has no group to speak of.
	if got := search(t, projDir, "zzzz"); got != "Nothing found for \"zzzz\".\n" {
		t.Errorf("nothing found = %q", got)
	}
	if got := search(t, projDir, "parcelas", "--per-doc"); strings.Contains(got, "Nothing in force") {
		t.Errorf("--per-doc =\n%s", got)
	}
}

// F-0742 crit. 4, 12: --json says it in nothing_in_force; --per-doc, which has
// no group, leaves the field out.
func TestSearchJSONNothingInForce(t *testing.T) {
	projDir, _ := nothingFixture(t)
	for _, q := range []string{"parcelas", "zzzz"} {
		if got := search(t, projDir, q, "--json"); !strings.Contains(got, `"nothing_in_force": true`) || !strings.Contains(got, `"current": []`) {
			t.Errorf("%s:\n%s", q, got)
		}
	}
	for _, args := range [][]string{{"signing key", "--json"}, {"parcelas", "--json", "--per-doc"}} {
		if got := search(t, projDir, args...); strings.Contains(got, "nothing_in_force") {
			t.Errorf("%v:\n%s", args, got)
		}
	}
}

// F-0742 crit. 12: the MCP search tool answers the same, summary and details.
func TestMCPSearchNothingInForce(t *testing.T) {
	projDir, _ := nothingFixture(t)
	cs, _, stop := startMCP(t, projDir)
	brief := callTool(t, cs, "search", map[string]any{"query": "parcelas"})
	full := callTool(t, cs, "search", map[string]any{"query": "parcelas", "details": true})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if !strings.HasPrefix(brief, nothingLine) || !strings.Contains(full, `"nothing_in_force": true`) {
		t.Errorf("summary:\n%s\ndetails:\n%s", brief, full)
	}
}
