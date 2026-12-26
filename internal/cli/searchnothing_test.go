package cli

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/index"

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

// F-0742 crit. 7: the first search on an index of the previous schema rebuilds
// it and finds the note by its question.
func TestSearchRebuildsIndexWithoutQuestions(t *testing.T) {
	projDir, repoDir := nothingFixture(t)
	mustCerne(t, "note", "new", "Binário obsoleto", "--component", "cli", "--question", "por que rodou a versão velha?", "--dir", projDir)
	raw, err := sql.Open("sqlite", indexPathFor(repoDir))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, q := range []string{
		`DROP TABLE docs`,
		`CREATE VIRTUAL TABLE docs USING fts5(entity_id, kind UNINDEXED, doc UNINDEXED, state UNINDEXED,
			title, body, superseded_by UNINDEXED)`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if got := search(t, projDir, "versão velha"); !strings.Contains(got, "In force now:\nN-") || !strings.Contains(got, "Binário obsoleto") {
		t.Fatalf("got =\n%s", got)
	}
}

// F-0742 crit. 7: an older cerne writing to the same index leaves rows without
// questions and moves indexed_head alone: the next search answers, rebuilds
// once and finds the note by its question.
func TestSearchAfterOlderCerneUpdatesIndex(t *testing.T) {
	projDir, repoDir := nothingFixture(t)
	mustCerne(t, "note", "new", "Binário obsoleto", "--component", "cli", "--question", "por que rodou a versão velha?", "--dir", projDir)
	search(t, projDir, "versão velha")
	db := indexPathFor(repoDir)
	raw, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	// v0.21.3's Update: delete the rows, insert seven columns, set the head.
	writes := 0
	older := func() {
		t.Helper()
		writes++
		for _, q := range []string{
			`DROP TABLE IF EXISTS old`,
			`CREATE TABLE old AS SELECT entity_id, kind, doc, state, title, body, superseded_by FROM docs WHERE title = 'Binário obsoleto'`,
			`DELETE FROM docs WHERE entity_id IN (SELECT entity_id FROM old)`,
			`INSERT INTO docs (entity_id, kind, doc, state, title, body, superseded_by) SELECT * FROM old`,
			fmt.Sprintf(`INSERT OR REPLACE INTO meta (key, value) VALUES ('indexed_head', 'older-cerne-%d')`, writes),
		} {
			if _, err := raw.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
	}
	for range 2 { // the two binaries alternating
		older()
		got := search(t, projDir, "versão velha")
		if !strings.Contains(got, "Building index...") || !strings.Contains(got, "In force now:\nN-") || !strings.Contains(got, "Binário obsoleto") {
			t.Fatalf("got =\n%s", got)
		}
		if got := search(t, projDir, "versão velha"); strings.Contains(got, "Building index...") {
			t.Errorf("rebuilt again:\n%s", got)
		}
	}
	// The newer refresh must not bless what the older one wrote.
	older()
	if err := index.Update(repoDir, db, []string{"F-0001"}, time.Time{}); err == nil {
		t.Error("Update of an index an older cerne wrote must fail, so it is rebuilt whole")
	}
}
