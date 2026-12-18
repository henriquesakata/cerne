package app

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func seedIdea(t *testing.T, dir, id, title string, st domain.IdeaState) {
	t.Helper()
	if err := store.SaveIdea(dir, store.Idea{ID: id, Title: title, State: st, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

func seedPending(t *testing.T, dir, id, title, from string, st domain.PendingState) {
	t.Helper()
	if err := store.SavePending(dir, store.Pending{ID: id, Title: title, From: from, State: st, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

func relatedIDs(items []RelatedItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

// F-0647 crit. 2: 2 of 3 significant words pass; 1 of 2 does not; a title of
// one word passes only through the F-0147 title guard; the real F-0642 case
// lists I-0009 (and not I-0025, which says the same with other words).
func TestRelatedToCardThreshold(t *testing.T) {
	dir := t.TempDir()
	seedIdea(t, dir, "I-0001", "migration restart scheduler", domain.IdeaActive) // 2 of 3 in the text
	seedIdea(t, dir, "I-0002", "migration kubernetes", domain.IdeaActive)        // 1 of 2
	seedIdea(t, dir, "I-0003", "indexing", domain.IdeaActive)                    // one word, not in the title either
	seedPending(t, dir, "P-0001", "caching layer", "F-0001", domain.PendingOpen)
	text := "Card about migrations and restarting the planner"
	got, more, err := RelatedToCard(dir, "Card about migrations", text, nil)
	if err != nil || more != 0 {
		t.Fatalf("err=%v more=%d", err, more)
	}
	if ids := relatedIDs(got); len(ids) != 1 || ids[0] != "I-0001" {
		t.Fatalf("listed %v, want only I-0001", ids)
	}
	// a one-word title passes through the title guard alone
	seedIdea(t, dir, "I-0004", "Caching", domain.IdeaActive)
	got, _, _ = RelatedToCard(dir, "caching", "caching", nil)
	if ids := relatedIDs(got); len(ids) != 1 || ids[0] != "I-0004" || !got[0].ByTitle {
		t.Fatalf("one-word guard: %v", got)
	}

	// the case that motivated the card (2026-12-18), the context as it was written
	real := t.TempDir()
	seedIdea(t, real, "I-0009", `Guarda de duplicidade (F-0147) dá falso positivo: recusa 'cerne work start "…" --ref F-X' quando o título lembra o da própria F-X`, domain.IdeaActive)
	seedIdea(t, real, "I-0025", "O gancho bind-work dá falso positivo de 'NOT bound' quando o texto de um comando só menciona 'cerne work start' (heredoc, documento sendo escrito)", domain.IdeaActive)
	title := "work start adota um W- próprio que ficou sem vínculo com a sessão"
	ctxText := "O cerne work start recusa quando a guarda de duplicidade vê um título parecido, um falso positivo; o título da própria F-X lembra o do W-."
	got, _, _ = RelatedToCard(real, title, ComparisonText(title, "## Problema\n\n"+ctxText+"\n", false), nil)
	if ids := relatedIDs(got); len(ids) != 1 || ids[0] != "I-0009" {
		t.Fatalf("F-0642 case listed %v, want only I-0009", ids)
	}
}

const specPT = "# T\n\n## Problema\n\nfalha no gancho de sessão\n\n## Desenho\n\ncache de índices persistente\n"

// F-0647 crit. 3: only the Problem/Context section counts, in any language.
func TestComparisonTextUsesProblemSection(t *testing.T) {
	dir := t.TempDir()
	seedIdea(t, dir, "I-0001", "cache persistente de índices", domain.IdeaActive)
	check := func(name, body string, bug, want bool) {
		t.Helper()
		got, _, err := RelatedToCard(dir, "Título qualquer", ComparisonText("Título qualquer", body, bug), nil)
		if err != nil || (len(got) == 1) != want {
			t.Fatalf("%s: listed %v err=%v, want listed=%v", name, got, err, want)
		}
	}
	check("words only in Desenho", specPT, false, false)
	check("words in Problema", "## Problema\n\ncache persistente de índices\n\n## Desenho\n\nx\n", false, true)
	check("words in Problem (en)", "## Problem\n\ncache persistente de índices\n", false, true)
	check("bug Contexto", "## Contexto\n\ncache persistente de índices\n\n## Esperado\n\nx\n", true, true)
	check("bug Context (en)", "## Context\n\ncache persistente de índices\n", true, true)
	check("bug words in other section", "## Contexto\n\nx\n\n## Esperado × atual\n\ncache persistente de índices\n", true, false)
	check("no section: title only", "just prose, cache persistente de índices", false, false)
	if got := ComparisonText("Só título", "no heading", false); got != "Só título" {
		t.Fatalf("no section = %q, want the title alone", got)
	}
}

// F-0647 crit. 4: closed ideas and pendings never list, even with the card's title.
func TestRelatedSkipsClosed(t *testing.T) {
	dir := t.TempDir()
	for i, st := range []domain.IdeaState{domain.IdeaPromoted, domain.IdeaResolved, domain.IdeaDropped} {
		seedIdea(t, dir, fmt.Sprintf("I-000%d", i+1), "Guarda de duplicidade da criação", st)
	}
	for i, st := range []domain.PendingState{domain.PendingPromoted, domain.PendingResolved, domain.PendingDropped} {
		seedPending(t, dir, fmt.Sprintf("P-000%d", i+1), "Guarda de duplicidade da criação", "F-0001", st)
	}
	title := "Guarda de duplicidade da criação"
	got, more, err := RelatedToCard(dir, title, title, nil)
	if err != nil || len(got) != 0 || more != 0 {
		t.Fatalf("got %v more=%d err=%v, want nothing", got, more, err)
	}
}

// F-0647 crit. 5: 8 pass, 5 show in the order guard > ratio > words > id, 3 more.
func TestRelatedCapAndOrder(t *testing.T) {
	dir := t.TempDir()
	text := "alpha bravo charlie delta echo foxtrot golf hotel"
	title := "Guarda alpha bravo"
	seedIdea(t, dir, "I-0001", "alpha bravo charlie xxxx", domain.IdeaActive)                          // 3/4
	seedIdea(t, dir, "I-0002", "alpha bravo", domain.IdeaActive)                                       // 2/2
	seedIdea(t, dir, "I-0003", "alpha bravo charlie delta xxxx yyyy", domain.IdeaActive)               // 4/6
	seedIdea(t, dir, "I-0004", "alpha bravo xxxx yyyy", domain.IdeaActive)                             // 2/4
	seedPending(t, dir, "P-0001", "alpha bravo", "F-0001", domain.PendingOpen)                         // 2/2, after I-0002 by id
	seedPending(t, dir, "P-0002", "Guarda alpha bravo", "F-0001", domain.PendingOpen)                  // the guard: first
	seedPending(t, dir, "P-0003", "alpha bravo charlie delta echo xxxx", "F-0001", domain.PendingOpen) // 5/6
	seedPending(t, dir, "P-0004", "alpha bravo xxxx yyyy zzzz", "F-0001", domain.PendingOpen)
	seedPending(t, dir, "P-0005", "alpha bravo charlie delta xxxx", "F-0001", domain.PendingOpen) // 4/5          // 2/5
	got, more, err := RelatedToCard(dir, title, title+"\n"+text, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"P-0002", "I-0002", "P-0001", "P-0003", "P-0005"}
	if ids := relatedIDs(got); strings.Join(ids, ",") != strings.Join(want, ",") || more != 3 {
		t.Fatalf("got %v more=%d, want %v more=3", ids, more, want)
	}
	if !got[0].ByTitle || got[0].From != "F-0001" || got[0].Kind != "pending" {
		t.Fatalf("first = %+v", got[0])
	}
	// except drops an item
	got, more, _ = RelatedToCard(dir, title, title+"\n"+text, []string{"P-0002", "I-0002", "P-0001"})
	if len(got) != 5 || more != 0 {
		t.Fatalf("except: %d shown, more=%d", len(got), more)
	}
}

// F-0647 crit. 13: a corrupt idea fails the search with an error (the CLI keeps the card).
func TestRelatedToCardReadError(t *testing.T) {
	dir := t.TempDir()
	seedIdea(t, dir, "I-0001", "x", domain.IdeaActive)
	if err := os.WriteFile(dir+"/entities/ideas/I-0001.json", []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := RelatedToCard(dir, "t", "t", nil); err == nil {
		t.Fatal("want an error for an unreadable idea")
	}
}

func seedMany(tb testing.TB, dir string, n int) {
	tb.Helper()
	for i := 1; i <= n; i++ {
		if err := store.SaveIdea(dir, store.Idea{ID: fmt.Sprintf("I-%04d", i), Title: fmt.Sprintf("idea number %d about topic%d and subject%d", i, i%37, i%11), State: domain.IdeaActive}); err != nil {
			tb.Fatal(err)
		}
		if err := store.SavePending(dir, store.Pending{ID: fmt.Sprintf("P-%04d", i), Title: fmt.Sprintf("pending %d about topic%d and subject%d", i, i%41, i%13), From: "F-0001", State: domain.PendingOpen}); err != nil {
			tb.Fatal(err)
		}
	}
}

// F-0647 crit. 14: 2000 ideas + 2000 pendings read only entities/ideas and
// entities/pendings: no index directory, no [llm], no network. The 500 ms
// budget is measured by BenchmarkRelatedToCard (a wall-clock assertion would
// flake on a loaded runner, B-0096).
func TestRelatedToCardIsFast(t *testing.T) {
	dir := t.TempDir()
	seedMany(t, dir, 2000)
	got, more, err := RelatedToCard(dir, "Card about topic5 and subject3", "Card about topic5 and subject3", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got)+more == 0 {
		t.Fatal("the fixture should relate to something")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != "entities" {
			t.Fatalf("the search wrote %q outside entities/ (an index?)", e.Name())
		}
	}
}

func BenchmarkRelatedToCard(b *testing.B) {
	dir := b.TempDir()
	seedMany(b, dir, 2000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := RelatedToCard(dir, "Card about topic5 and subject3", "Card about topic5 and subject3", nil); err != nil {
			b.Fatal(err)
		}
	}
}
