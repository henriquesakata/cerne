package app

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// glossaryRepo is a backend with three glossary notes (one superseded), a
// note with no glossary component that forbids nothing, and the note the
// project's words find.
func glossaryRepo(t *testing.T) string {
	t.Helper()
	repo := usageRepo(t)
	now := time.Now().UTC()
	for _, n := range []store.Note{
		{ID: "N-0001", Title: "Fuso horário", State: domain.NoteActive, Components: []string{"glossary"}, Forbid: []string{"timezone", "time zone"}},
		{ID: "N-0002", Title: "Câmbio", State: domain.NoteActive, Components: []string{"glossary"}, Forbid: []string{"exchange rate"}},
		{ID: "N-0003", Title: "Delimitador", State: domain.NoteSuperseded, Components: []string{"glossary"}, Forbid: []string{"delimiter"}},
		{ID: "N-0004", Title: "Fuso horário dos relatórios", State: domain.NoteActive, Components: []string{"reports"}},
		{ID: "N-0005", Title: "Separador", State: domain.NoteActive, Components: []string{"csv"}, Forbid: []string{"separator"}},
	} {
		n.CreatedAt, n.UpdatedAt = now, now
		if err := store.SaveNote(repo, n); err != nil {
			t.Fatal(err)
		}
		body := "# " + n.Title + "\n\nThe reports use the fuso horário of the client; the ptax câmbio closes at 13h.\n"
		if n.ID != "N-0004" {
			body = "# " + n.Title + "\n\nA glossary term.\n"
		}
		if err := os.WriteFile(filepath.Join(repo, "content", "notes", n.ID+".md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

// F-0603 crit. 2, 3: a word an active glossary note forbids is swapped for
// the note's term, compared with case and accents folded, a phrase as a whole;
// no swap when the query has the term already, nor from a superseded note or
// a note without the glossary component.
func TestExpandWithGlossary(t *testing.T) {
	repo := glossaryRepo(t)
	cases := []struct {
		query, want string
		swaps       []Swap
	}{
		{"timezone relatório", "Fuso horário relatório", []Swap{{"timezone", "Fuso horário", "N-0001"}}},
		{"TIMEZONE do relatório", "Fuso horário do relatório", []Swap{{"TIMEZONE", "Fuso horário", "N-0001"}}},
		{"time  zone", "Fuso horário", []Swap{{"time  zone", "Fuso horário", "N-0001"}}},
		{"exchange rate ptax", "Câmbio ptax", []Swap{{"exchange rate", "Câmbio", "N-0002"}}},
		{"timezone exchange rate", "Fuso horário Câmbio", []Swap{{"timezone", "Fuso horário", "N-0001"}, {"exchange rate", "Câmbio", "N-0002"}}},
		{"timezone fuso horario", "", nil}, // crit. 3: the term is there, accents folded
		{"timezones", "", nil},             // whole words only
		{"exchange", "", nil},              // half a phrase is no match
		{"delimiter", "", nil},             // superseded note
		{"separator", "", nil},             // not a glossary note
		{"fuso horário timezone", "", nil}, // one direction: the term never swaps
	}
	for _, c := range cases {
		got, swaps := ExpandWithGlossary(repo, c.query)
		if got != c.want || !reflect.DeepEqual(swaps, c.swaps) {
			t.Errorf("%q: got %q %+v, want %q %+v", c.query, got, swaps, c.want, c.swaps)
		}
	}
}

// F-0603 crit. 2: the search runs with the query and with the swapped one, and
// joins the results without repeating an id.
func TestSearchWithGlossary(t *testing.T) {
	repo := glossaryRepo(t)
	db := filepath.Join(t.TempDir(), "index.db")
	if err := RebuildIndex(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	ans, err := SearchWithGlossary(repo, db, "timezone", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	res, swaps := ans.Results, ans.Swaps
	ids := map[string]int{}
	for _, r := range res {
		ids[r.EntityID]++
	}
	if ids["N-0004"] != 1 || ids["N-0001"] != 1 || len(swaps) != 1 || swaps[0].Note != "N-0001" {
		t.Fatalf("results %v swaps %+v, want N-0004 and N-0001 once each, one swap by N-0001", ids, swaps)
	}
	// The note found only through the swap is not cut by the partial lines
	// of the query as typed: exact lines come first.
	ans, err = SearchWithGlossary(repo, db, "timezone reports", 1, false)
	res = ans.Results
	if err != nil || len(res) != 1 || res[0].EntityID != "N-0004" || res[0].Partial {
		t.Fatalf("limit 1: %+v %v, want the exact N-0004", res, err)
	}
	ans, err = SearchWithGlossary(repo, db, "timezone", 10, true)
	res, swaps = ans.Results, ans.Swaps
	if err != nil || len(swaps) != 1 || len(res) == 0 {
		t.Fatalf("per doc: %+v %+v %v", res, swaps, err)
	}
	seen := map[string]bool{}
	for _, r := range res {
		k := r.EntityID + "/" + r.Doc
		if seen[k] {
			t.Fatalf("per doc repeats %s: %+v", k, res)
		}
		seen[k] = true
	}
}

// F-0720 crit. 7: the swapped query feeds the group in force too, without
// repeating an id and at most five; --per-doc has no group.
func TestSearchWithGlossaryCurrent(t *testing.T) {
	repo := glossaryRepo(t)
	db := filepath.Join(t.TempDir(), "index.db")
	if err := RebuildIndex(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	ids := func(ans SearchAnswer) []string {
		out := []string{}
		for _, r := range ans.Current {
			out = append(out, r.EntityID)
		}
		slices.Sort(out)
		return out
	}
	// "timezone" alone finds only the glossary note; N-0004 comes from the term.
	ans, err := SearchWithGlossary(repo, db, "timezone", 10, false)
	if err != nil || !reflect.DeepEqual(ids(ans), []string{"N-0001", "N-0004"}) {
		t.Fatalf("current = %v, %v; want N-0001 and N-0004 once each", ids(ans), err)
	}
	ans, err = SearchWithGlossary(repo, db, "timezone", 10, true)
	if err != nil || ans.Current == nil || len(ans.Current) != 0 {
		t.Fatalf("per doc current = %v, %v; want empty", ans.Current, err)
	}
	now := time.Now().UTC()
	// Notes about something else: without them the term is in most documents
	// and reaches no floor on its own (F-0742 crit. 2).
	for i := range 12 {
		id := fmt.Sprintf("N-09%02d", i)
		if err := store.SaveNote(repo, store.Note{ID: id, Title: "Outro assunto", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"N-0101", "N-0102", "N-0103", "N-0104", "N-0105"} {
		if err := store.SaveNote(repo, store.Note{ID: id, Title: "Fuso horário " + id, State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if err := RebuildIndex(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if ans, err = SearchWithGlossary(repo, db, "timezone", 10, false); err != nil || len(ans.Current) != 5 {
		t.Fatalf("current = %v, %v; want 5", ids(ans), err)
	}
	// Five notes with half of the typed words do not shut out the one that has
	// every word of the swapped query, which opens the group.
	for _, n := range []store.Note{
		{ID: "N-0201", Title: "Boletim um"}, {ID: "N-0202", Title: "Boletim dois"}, {ID: "N-0203", Title: "Boletim tres"},
		{ID: "N-0204", Title: "Boletim quatro"}, {ID: "N-0205", Title: "Boletim cinco"}, {ID: "N-0206", Title: "Boletim no fuso horário"},
	} {
		n.State, n.CreatedAt, n.UpdatedAt = domain.NoteActive, now, now
		if err := store.SaveNote(repo, n); err != nil {
			t.Fatal(err)
		}
	}
	if err := RebuildIndex(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if ans, err = SearchWithGlossary(repo, db, "timezone boletim", 10, false); err != nil || len(ans.Current) != 5 || ans.Current[0].EntityID != "N-0206" {
		t.Fatalf("current = %v, %v; want 5 opening with N-0206", ids(ans), err)
	}
}

// F-0742 crit. 3: joining the two queries of a swap keeps the references after
// the notes, even a reference found by the query as typed.
func TestSearchWithGlossaryReferencesLast(t *testing.T) {
	repo := glossaryRepo(t)
	now := time.Now().UTC()
	if err := store.SaveReference(repo, store.Reference{ID: "R-0001", Title: "Timezone", State: domain.ReferenceCurrent, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "index.db")
	if err := RebuildIndex(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	ans, err := SearchWithGlossary(repo, db, "timezone", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range ans.Current {
		ids = append(ids, r.EntityID)
	}
	if len(ids) != 3 || ids[2] != "R-0001" {
		t.Fatalf("current = %v, want the two notes and then R-0001", ids)
	}
}

// F-0603 crit. 2: a query in explicit FTS5 syntax is searched as written, with
// no swap: the swap would rewrite a column filter, a prefix or an operator.
func TestExpandWithGlossarySkipsFTSSyntax(t *testing.T) {
	repo := glossaryRepo(t)
	for _, q := range []string{"title:timezone", "timezone*", "NOT timezone", `"timezone"`, "relatório AND timezone"} {
		if got, swaps := ExpandWithGlossary(repo, q); got != "" || swaps != nil {
			t.Errorf("%q: got %q %+v, want no swap", q, got, swaps)
		}
	}
}

// F-0603 crit. 2, 3: every note matches the words as typed, so a term one note
// puts in is never swapped again by another; on a word two notes forbid, the
// lowest id wins (the notes load in id order).
func TestExpandWithGlossaryMatchesTypedWordsOnly(t *testing.T) {
	repo := usageRepo(t)
	now := time.Now().UTC()
	for _, n := range []store.Note{
		{ID: "N-0010", Title: "Fuso horário", Forbid: []string{"timezone"}},
		{ID: "N-0011", Title: "Zona", Forbid: []string{"fuso"}},
		{ID: "N-0012", Title: "Câmbio", Forbid: []string{"rate"}},
		{ID: "N-0013", Title: "Taxa", Forbid: []string{"rate"}},
	} {
		n.State, n.Components, n.CreatedAt, n.UpdatedAt = domain.NoteActive, []string{"glossary"}, now, now
		if err := store.SaveNote(repo, n); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		query, want string
		swaps       []Swap
	}{
		{"timezone", "Fuso horário", []Swap{{"timezone", "Fuso horário", "N-0010"}}},
		{"rate", "Câmbio", []Swap{{"rate", "Câmbio", "N-0012"}}},
		{"rate fuso", "Câmbio Zona", []Swap{{"fuso", "Zona", "N-0011"}, {"rate", "Câmbio", "N-0012"}}},
	}
	for _, c := range cases {
		got, swaps := ExpandWithGlossary(repo, c.query)
		if got != c.want || !reflect.DeepEqual(swaps, c.swaps) {
			t.Errorf("%q: got %q %+v, want %q %+v", c.query, got, swaps, c.want, c.swaps)
		}
	}
}
