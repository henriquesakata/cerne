package app

import (
	"fmt"
	"os"
	"slices"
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

// F-0647 crit. 2: the score is a TF-IDF cosine between the card's text and the
// item's title; an item with no significant word in common is never listed.
func TestRelatedToCardScore(t *testing.T) {
	ids := func(items []RelatedItem) string { return strings.Join(relatedIDs(items), ",") }
	dir := t.TempDir()
	seedIdea(t, dir, "I-0001", "cache", domain.IdeaActive)
	seedIdea(t, dir, "I-0002", "indices", domain.IdeaActive)
	seedIdea(t, dir, "I-0003", "kubernetes", domain.IdeaActive) // nothing in common
	// the term frequency of the card's text counts: cache x3 outweighs indices x1
	got, err := RelatedToCard(dir, "cache cache cache indices", nil)
	if err != nil || ids(got) != "I-0001,I-0002" || got[0].Score <= got[1].Score || got[1].Score <= 0 {
		t.Fatalf("tf: %+v err=%v", got, err)
	}
	// a rare word outweighs a common one, and the df counts every state
	dir = t.TempDir()
	seedIdea(t, dir, "I-0001", "alpha", domain.IdeaActive)
	seedIdea(t, dir, "I-0002", "beta", domain.IdeaActive)
	for i := 3; i < 13; i++ {
		seedIdea(t, dir, fmt.Sprintf("I-%04d", i), "alpha closed", domain.IdeaDropped)
	}
	got, _ = RelatedToCard(dir, "alpha beta", nil)
	if ids(got) != "I-0002,I-0001" {
		t.Fatalf("idf over closed items too: %+v", got)
	}
	// an item scores by its title only: its body never counts
	if err := store.SaveIdea(dir, store.Idea{ID: "I-0100", Title: "gamma", Body: "alpha beta", State: domain.IdeaActive}); err != nil {
		t.Fatal(err)
	}
	got, _ = RelatedToCard(dir, "alpha beta", nil)
	if strings.Contains(ids(got), "I-0100") {
		t.Fatalf("body counted: %+v", got)
	}
}

// F-0647 crit. 2: the case that lost round 1 — F-0642 as born, against the
// ideas and pendings of the backend right before I-0025 and I-0009 were
// linked by hand (testdata/f0647, titles and states as they were). Both are
// among the five candidates, so the agent can show them.
func TestRelatedToCardF0642(t *testing.T) {
	problem, err := os.ReadFile("testdata/f0647/problema.txt")
	if err != nil {
		t.Fatal(err)
	}
	title := "work start adota um W- próprio que ficou sem vínculo com a sessão"
	text := ComparisonText(title, "## Problema\n\n"+string(problem)+"\n", false)
	got, err := RelatedToCard("testdata/f0647", text, nil)
	if err != nil {
		t.Fatal(err)
	}
	rank := map[string]int{}
	for i, it := range got {
		rank[it.ID] = i + 1
		t.Logf("%d. %s %s %.3f", i+1, it.ID, it.Kind, it.Score)
	}
	if len(got) != maxRelated || rank["I-0025"] == 0 || rank["I-0009"] == 0 {
		t.Fatalf("I-0025 / I-0009 not both among the %d: %v", maxRelated, rank)
	}
}

const specPT = "# T\n\n## Problema\n\nfalha no gancho de sessão\n\n## Desenho\n\ncache de índices persistente\n"

// F-0647 crit. 3: only the Problem/Context section counts, in any language.
func TestComparisonTextUsesProblemSection(t *testing.T) {
	dir := t.TempDir()
	seedIdea(t, dir, "I-0001", "cache persistente de índices", domain.IdeaActive)
	seedIdea(t, dir, "I-0002", "tradução da interface", domain.IdeaActive) // a title with no word of the card keeps idf above zero
	check := func(name, body string, bug, want bool) {
		t.Helper()
		got, err := RelatedToCard(dir, ComparisonText("Título qualquer", body, bug), nil)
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
	got, err := RelatedToCard(dir, title, nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v err=%v, want nothing", got, err)
	}
}

// F-0647 crit. 5: 8 items pass, the 5 of highest score show, ties by id.
func TestRelatedCapAndOrder(t *testing.T) {
	dir := t.TempDir()
	text := "alpha bravo charlie"
	seedIdea(t, dir, "I-0003", "alpha bravo charlie", domain.IdeaActive)
	seedIdea(t, dir, "I-0001", "alpha bravo", domain.IdeaActive)
	seedPending(t, dir, "P-0001", "alpha bravo", "F-0001", domain.PendingOpen) // ties I-0001: id order
	seedIdea(t, dir, "I-0002", "alpha", domain.IdeaActive)
	seedIdea(t, dir, "I-0004", "bravo", domain.IdeaActive)
	seedIdea(t, dir, "I-0005", "charlie", domain.IdeaActive)
	seedPending(t, dir, "P-0002", "alpha charlie zulu", "F-0001", domain.PendingOpen)
	seedPending(t, dir, "P-0003", "alpha zulu yankee xray", "F-0001", domain.PendingOpen)
	got, err := RelatedToCard(dir, text, nil)
	if err != nil || len(got) != maxRelated {
		t.Fatalf("got %d items, err=%v", len(got), err)
	}
	if got[0].ID != "I-0003" {
		t.Fatalf("order = %v, want the identical title first", relatedIDs(got))
	}
	tied := false
	for i := 1; i < len(got); i++ {
		if got[i].Score > got[i-1].Score {
			t.Fatalf("scores not descending: %v", got)
		}
		if got[i].Score == got[i-1].Score {
			tied = true
			if got[i].ID < got[i-1].ID {
				t.Fatalf("a tie must go by id: %v", got)
			}
		}
	}
	if !tied {
		t.Fatalf("the fixture must tie I-0001 and P-0001: %v", got)
	}
	// except drops an item
	got, _ = RelatedToCard(dir, text, []string{"I-0003"})
	if slices.Contains(relatedIDs(got), "I-0003") {
		t.Fatalf("except: %v", relatedIDs(got))
	}
}

// F-0647 crit. 13: a corrupt idea fails the search with an error (the CLI keeps the card).
func TestRelatedToCardReadError(t *testing.T) {
	dir := t.TempDir()
	seedIdea(t, dir, "I-0001", "x", domain.IdeaActive)
	if err := os.WriteFile(dir+"/entities/ideas/I-0001.json", []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := RelatedToCard(dir, "t", nil); err == nil {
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
	got, err := RelatedToCard(dir, "Card about topic5 and subject3", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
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
		if _, err := RelatedToCard(dir, "Card about topic5 and subject3", nil); err != nil {
			b.Fatal(err)
		}
	}
}

// F-0673 crit. 3: a research (Q-) joins the candidates by the words of its
// question, kind "research", ranked with the ideas and pendings.
func TestRelatedToCardIncludesResearch(t *testing.T) {
	dir := t.TempDir()
	seedIdea(t, dir, "I-0001", "cache persistente de índices", domain.IdeaActive)
	seedPending(t, dir, "P-0001", "invalidar cache quando backend muda", "F-0001", domain.PendingOpen)
	seedIdea(t, dir, "I-0002", "tradução da interface", domain.IdeaActive)
	for _, r := range []store.Research{
		{ID: "Q-0001", Title: "Como o cache persistente de índices se comporta", CreatedAt: time.Now()},
		{ID: "Q-0002", Title: "Atalhos de teclado no editor", CreatedAt: time.Now()},
	} {
		if err := store.SaveResearch(dir, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := RelatedToCard(dir, "cache persistente de índices", nil)
	if err != nil {
		t.Fatal(err)
	}
	var q *RelatedItem
	for i := range got {
		if got[i].ID == "Q-0002" {
			t.Fatalf("a research with no word in common listed: %+v", got)
		}
		if got[i].ID == "Q-0001" {
			q = &got[i]
		}
	}
	if q == nil || q.Kind != "research" || q.Score <= 0 || len(got) != 3 {
		t.Fatalf("research missing or wrong kind: %+v", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i-1].Score < got[i].Score {
			t.Fatalf("not in score order: %+v", got)
		}
	}
}
