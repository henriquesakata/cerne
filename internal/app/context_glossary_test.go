package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// glossaryContext is the context fixture plus three glossary notes; the plan
// of T-0002 cites the term Pix (two characters) and the word boleto, which
// forbids Cobrança's rival term, and never Fatura.
func glossaryContext(t *testing.T) string {
	t.Helper()
	repo := contextFixture(t)
	now := time.Now().UTC()
	for _, n := range []store.Note{
		{ID: "N-0100", Title: "Pix", Gist: "instant payment", State: domain.NoteActive, Components: []string{"glossary"}},
		{ID: "N-0101", Title: "Cobrança", Gist: "charge a customer", State: domain.NoteActive, Components: []string{"glossary"}, Forbid: []string{"boleto"}},
		{ID: "N-0102", Title: "Fatura", Gist: "a charge issued", State: domain.NoteActive, Components: []string{"glossary"}, Forbid: []string{"recibo"}},
	} {
		n.CreatedAt, n.UpdatedAt = now, now
		if err := store.SaveNote(repo, n); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "content", "notes", n.ID+".md"), []byte("# "+n.Title+"\n\nLong definition of "+n.Title+".\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plan := filepath.Join(repo, "content", "features", "T-0002", "plan.md")
	old, err := os.ReadFile(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plan, append(old, []byte("\nPay by pix, and never by boleto.\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

// F-0550 crit. 12: ring (e) carries the glossary notes the task cites, by term
// (any length) or by forbidden word, as id, term and gist with no body, right
// after ring (a); the text prints it as [e].
func TestTaskContextGlossaryRing(t *testing.T) {
	repo := glossaryContext(t)
	p, err := TaskContext(repo, "T-0002", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	var e []ContextItem
	firstE, lastA := -1, -1
	for i, it := range p.Items {
		switch it.Ring {
		case "e":
			e = append(e, it)
			if firstE < 0 {
				firstE = i
			}
		case "a":
			lastA = i
		}
	}
	ids := []string{}
	for _, it := range e {
		ids = append(ids, it.ID)
		if it.Body != "" || it.Kind != "note" || it.Gist == "" {
			t.Fatalf("ring (e) item = %+v", it)
		}
	}
	if !slices.Equal(ids, []string{"N-0100", "N-0101"}) {
		t.Fatalf("ring (e) = %v, want Pix and Cobrança, not Fatura", ids)
	}
	if firstE != lastA+1 {
		t.Fatalf("ring (e) starts at %d, ring (a) ends at %d", firstE, lastA)
	}
	if !strings.Contains(p.Text(), "[e] N-0100  note  Pix — instant payment") {
		t.Fatalf("text lacks the [e] line:\n%s", p.Text())
	}
}

// F-0550 crit. 12: under a tight budget ring (e) leaves only after (d), (c) and
// (b), and the omitted count carries the key e.
func TestTaskContextGlossaryRingBudget(t *testing.T) {
	repo := glossaryContext(t)
	full, err := TaskContext(repo, "T-0002", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	if o := ringCounts(nil); o["e"] != 0 {
		t.Fatalf("ringCounts has no e key: %v", o)
	}
	sawE := false
	for budget := (len(full.Text()) + 3) / 4; budget >= 1; budget-- {
		p := full
		p.Items = slices.Clone(full.Items)
		p.fit(budget)
		outer, e := 0, 0
		for _, it := range p.Items {
			switch it.Ring {
			case "b", "c", "d":
				outer++
			case "e":
				e++
			}
		}
		if e < 2 && outer > 0 {
			t.Fatalf("budget %d: ring (e) left while %d outer items stay", budget, outer)
		}
		if e == 2 && outer < len(full.Items) && p.Omitted != nil && p.Omitted["e"] != 0 {
			t.Fatalf("budget %d: omitted counts e = %d with both kept", budget, p.Omitted["e"])
		}
		if e == 0 && p.Omitted != nil && p.Omitted["e"] == 2 {
			sawE = true
			if !strings.Contains(p.Text(), " e 2") {
				t.Fatalf("budget %d: the omitted line lacks e:\n%s", budget, p.Text())
			}
		}
	}
	if !sawE {
		t.Fatal("no budget cut ring (e)")
	}
}

// F-0550 crit. 12: a term that starts with an accented letter is found as a
// whole word; a longer word that contains it is not.
func TestTaskContextGlossaryRingAccented(t *testing.T) {
	repo := glossaryContext(t)
	now := time.Now().UTC()
	for _, n := range []store.Note{
		{ID: "N-0103", Title: "Área", Gist: "a region", State: domain.NoteActive, Components: []string{"glossary"}},
		{ID: "N-0104", Title: "Ícone", Gist: "a symbol", State: domain.NoteActive, Components: []string{"glossary"}},
	} {
		n.CreatedAt, n.UpdatedAt = now, now
		if err := store.SaveNote(repo, n); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "content", "notes", n.ID+".md"), []byte("# "+n.Title+"\n\nbody\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plan := filepath.Join(repo, "content", "features", "T-0002", "plan.md")
	old, _ := os.ReadFile(plan)
	if err := os.WriteFile(plan, append(old, []byte("\nA área nova, sem ícones.\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := TaskContext(repo, "T-0002", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	var e []string
	for _, it := range p.Items {
		if it.Ring == "e" {
			e = append(e, it.ID)
		}
	}
	if !slices.Contains(e, "N-0103") || slices.Contains(e, "N-0104") {
		t.Fatalf("ring (e) = %v, want Área and not Ícone (only 'ícones' is written)", e)
	}
}

// F-0550 crit. 12: the index the binding points print holds rings (a) to (c) only.
func TestTaskIndexHasNoGlossaryRing(t *testing.T) {
	repo := glossaryContext(t)
	items, err := TaskIndex(repo, "T-0002", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Ring == "e" {
			t.Fatalf("the index carries a ring (e) item: %+v", it)
		}
	}
}

// F-0754: a covered note that holds in every card still comes as the term the
// card uses, and only as that.
func TestTaskContextCoveredGlossaryTerm(t *testing.T) {
	repo := glossaryContext(t)
	for _, id := range []string{"N-0100", "N-0102"} { // Pix, which the plan cites, and Fatura, which it does not
		n, err := store.LoadNote(repo, id)
		if err != nil {
			t.Fatal(err)
		}
		n.When = []string{domain.TriggerAlways}
		if err := store.SaveNote(repo, n); err != nil {
			t.Fatal(err)
		}
	}
	p, err := TaskContextCut(repo, "T-0002", DefaultContextBudget, PackCut{Covered: map[string]bool{"N-0100": true, "N-0102": true}})
	if err != nil {
		t.Fatal(err)
	}
	rings := map[string]string{}
	for _, it := range p.Items {
		rings[it.ID] = it.Ring
	}
	if rings["N-0100"] != "e" || rings["N-0102"] != "" {
		t.Fatalf("rings = %v, want Pix in e and no Fatura", rings)
	}
}
