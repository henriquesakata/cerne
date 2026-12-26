package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func researchRepo(t *testing.T, spec string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	epicCard(t, repo, "E-0001", "", domain.StateInDevelopment)
	epicCard(t, repo, "F-0001", "E-0001", domain.StateInDevelopment)
	writeSlot(t, repo, "F-0001", "spec", spec)
	return repo
}

func seedResearch(t *testing.T, repo, id string, informs []string, comps ...string) {
	t.Helper()
	if err := store.SaveResearch(repo, store.Research{ID: id, Title: "Question " + id, Informs: informs, Components: comps, CreatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
}

func cardIdea(t *testing.T, repo, id, card string) {
	t.Helper()
	i := store.Idea{ID: id, Title: "Idea " + id, State: domain.IdeaActive, CreatedAt: ccT0, UpdatedAt: ccT0}
	if card != "" {
		i.State, i.PromotedTo = domain.IdeaPromoted, card
	}
	if err := store.SaveIdea(repo, i); err != nil {
		t.Fatal(err)
	}
}

func ringA(t *testing.T, repo, card string) []string {
	t.Helper()
	p, err := TaskContext(repo, card, DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range p.Items {
		if it.Ring == "a" {
			out = append(out, it.ID)
		}
	}
	slices.Sort(out)
	return out
}

func wantRingA(t *testing.T, repo string, want ...string) {
	t.Helper()
	if got := ringA(t, repo, "F-0001"); !slices.Equal(got, want) {
		t.Fatalf("ring (a) = %v, want %v", got, want)
	}
}

// F-0718 crit. 1: a cited research is listed by id and title, without a body.
func TestTaskContextListsACitedResearch(t *testing.T) {
	repo := researchRepo(t, "See [[Q-0001]] and [[I-0001]].")
	seedResearch(t, repo, "Q-0001", nil)
	writeRepoFile(t, repo, "content/research/Q-0001.md", "## Findings\nMARKER-OF-THE-BODY\n")
	cardIdea(t, repo, "I-0001", "")
	wantRingA(t, repo, "I-0001", "Q-0001")
	p, _ := TaskContext(repo, "F-0001", DefaultContextBudget)
	if raw, _ := json.Marshal(p); strings.Contains(p.Text()+string(raw), "MARKER-OF-THE-BODY") {
		t.Fatalf("the package carries the research body:\n%s", p.Text())
	}
	if !strings.Contains(p.Text(), "[a] Q-0001  research  Question Q-0001\n") {
		t.Fatalf("no research line:\n%s", p.Text())
	}
}

// F-0718 crit. 1: informs alone is enough, to the card or to its epic.
func TestTaskContextListsAResearchThatInforms(t *testing.T) {
	repo := researchRepo(t, "Nothing cited.")
	seedResearch(t, repo, "Q-0001", []string{"F-0001"})
	seedResearch(t, repo, "Q-0002", []string{"E-0001"})
	seedResearch(t, repo, "Q-0003", []string{"F-0099"})
	wantRingA(t, repo, "Q-0001", "Q-0002")
}

// F-0718 crit. 1: the epic's own documents count as the card's do.
func TestTaskContextListsAResearchTheEpicCites(t *testing.T) {
	repo := researchRepo(t, "Nothing cited.")
	writeSlot(t, repo, "E-0001", "spec", "The epic follows [[Q-0001]].")
	seedResearch(t, repo, "Q-0001", nil)
	wantRingA(t, repo, "Q-0001")
}

// F-0718 crit. 2: a delivered card resolves its idea and keeps it as its own;
// an idea turned into a note, active or dropped brings nothing.
func TestTaskContextKeepsTheResearchOfAResolvedIdea(t *testing.T) {
	repo := researchRepo(t, "Nothing cited.")
	for id, i := range map[string]store.Idea{
		"I-0001": {State: domain.IdeaResolved, PromotedTo: "F-0001"},
		"I-0002": {State: domain.IdeaResolved, BecameNote: "N-0009"},
		"I-0003": {State: domain.IdeaActive, PromotedTo: "F-0001"},
		"I-0004": {State: domain.IdeaDropped, PromotedTo: "F-0001"},
	} {
		i.ID, i.Title, i.CreatedAt, i.UpdatedAt = id, "Idea "+id, ccT0, ccT0
		if err := store.SaveIdea(repo, i); err != nil {
			t.Fatal(err)
		}
		n := id[len(id)-1:]
		seedResearch(t, repo, "Q-000"+n, []string{id})
		seedInformingNote(t, repo, "N-000"+n, []string{id}, domain.NoteActive, ccT0)
	}
	wantRingA(t, repo, "N-0001", "Q-0001")
}

// F-0718 crit. 2: the research and the active notes of every idea promoted or
// linked to the card; unlinking takes them away.
func TestTaskContextListsWhatInformsTheCardsIdeas(t *testing.T) {
	repo := researchRepo(t, "Nothing cited.")
	cardIdea(t, repo, "I-0001", "F-0001")
	cardIdea(t, repo, "I-0002", "F-0001")
	cardIdea(t, repo, "I-0003", "E-0001")
	seedResearch(t, repo, "Q-0001", []string{"I-0001"})
	seedResearch(t, repo, "Q-0002", []string{"I-0002"})
	seedInformingNote(t, repo, "N-0001", []string{"I-0001"}, domain.NoteActive, ccT0)
	seedInformingNote(t, repo, "N-0002", []string{"I-0002"}, domain.NoteSuperseded, ccT0)
	seedInformingNote(t, repo, "N-0004", []string{"I-0003"}, domain.NoteActive, ccT0)
	wantRingA(t, repo, "N-0001", "N-0004", "Q-0001", "Q-0002")

	index, err := TaskIndex(repo, "F-0001", nil) // a binding point: notes only
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range index {
		if it.Kind != "note" {
			t.Fatalf("binding point lists %+v", it)
		}
	}
	if len(index) != 2 {
		t.Fatalf("binding point = %+v, want the two notes", index)
	}

	cardIdea(t, repo, "I-0001", "")
	cardIdea(t, repo, "I-0002", "")
	cardIdea(t, repo, "I-0003", "")
	wantRingA(t, repo)
}

// F-0718 crit. 3: a research listed in ring (a) leaves the on-demand count;
// one that only shares a component stays in it.
func TestTaskContextCountsAListedResearchOnce(t *testing.T) {
	repo := researchRepo(t, "Nothing cited.")
	f, err := store.LoadFeature(repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	f.Components = []string{"cli"}
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
	seedResearch(t, repo, "Q-0001", []string{"F-0001"}, "cli")
	seedResearch(t, repo, "Q-0002", nil, "cli")
	p, err := TaskContext(repo, "F-0001", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	want := OnDemand{What: "research", Count: 1, Listed: 1, Command: "cerne research list --component cli"}
	if p.OnDemand[4] != want {
		t.Fatalf("on demand = %+v, want %+v", p.OnDemand[4], want)
	}
}

// F-0718 crit. 7: a research or an idea that does not read is left out, and
// the package is assembled with the rest.
func TestTaskContextSkipsAnUnreadableResearch(t *testing.T) {
	repo := researchRepo(t, "See [[Q-0002]].")
	f, err := store.LoadFeature(repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	f.Components = []string{"cli"}
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
	seedResearch(t, repo, "Q-0001", []string{"F-0001"})
	bad := filepath.Join(repo, "entities", "research", "Q-0002.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantRingA(t, repo, "Q-0001")

	cardIdea(t, repo, "I-0001", "F-0001")
	seedResearch(t, repo, "Q-0003", []string{"I-0001"})
	seedInformingNote(t, repo, "N-0001", []string{"I-0001"}, domain.NoteActive, ccT0)
	writeRepoFile(t, repo, "entities/ideas/I-0009.json", "{bad")
	wantRingA(t, repo, "N-0001", "Q-0001", "Q-0003")
}

// plainRepo is a card with links of every other kind and neither research nor
// an idea of its own, next to a research and an idea of another card.
func plainRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	epicCard(t, repo, "E-0001", "", domain.StateInDevelopment)
	if err := store.SaveFeature(repo, store.Feature{ID: "F-0001", Title: "Plain card", Parent: "E-0001", State: domain.StateInDevelopment, Components: []string{"cli"}, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
	writeSlot(t, repo, "F-0001", "spec", "Follows [[N-0001]].")
	seedInformingNote(t, repo, "N-0001", nil, domain.NoteActive, ccT0)
	seedInformingNote(t, repo, "N-0002", []string{"E-0001"}, domain.NoteActive, ccT0)
	seedInformingNote(t, repo, "N-0003", []string{"I-0001"}, domain.NoteActive, ccT0)
	for _, id := range []string{"N-0001", "N-0002", "N-0003"} {
		writeRepoFile(t, repo, "content/notes/"+id+".md", "# "+id+"\n\nBody of "+id+".\n")
	}
	if err := store.SaveResearch(repo, store.Research{ID: "Q-0001", Title: "Elsewhere", Informs: []string{"I-0001", "F-0009"}, Components: []string{"cli"}, CreatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveIdea(repo, store.Idea{ID: "I-0001", Title: "Of another card", State: domain.IdeaPromoted, PromotedTo: "F-0009", CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
	return repo
}

func writeRepoFile(t *testing.T, repo, rel, body string) {
	t.Helper()
	p := filepath.Join(repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F-0718 crit. 2: a card with no research and no idea of its own gets, text
// and JSON, what b61dca0e4 (before this feature) printed for the same backend.
func TestTaskContextUnchangedWithoutResearchOrIdea(t *testing.T) {
	const wantText = `F-0001  [in_development]  Plain card
epic: E-0001  E-0001

## spec
# F-0001

## Problema

Follows [[N-0001]].

## neighbourhood (a: linked · b: a path the spec or plan cites · c: a shared component · d: the search index · e: a glossary term it uses; read one: cerne show <id>)
[a] N-0001  note  N-0001
  Body of N-0001.
[a] N-0002  note  N-0002
  Body of N-0002.

## on demand (components cli)
decisions: 0
references: 0
runbooks: 0
rejected or superseded proposals: 0
research: 1 — cerne research list --component cli
`
	const wantJSON = `{"id":"F-0001","title":"Plain card","state":"in_development","epic":{"id":"E-0001","title":"E-0001"},"doc":{"name":"spec","body":"# F-0001\n\n## Problema\n\nFollows [[N-0001]]."},"items":[{"id":"N-0001","kind":"note","title":"N-0001","state":"active","ring":"a","body":"Body of N-0001."},{"id":"N-0002","kind":"note","title":"N-0002","state":"active","ring":"a","body":"Body of N-0002."}],"components":["cli"],"on_demand":[{"what":"decisions","count":0},{"what":"references","count":0},{"what":"runbooks","count":0},{"what":"rejected or superseded proposals","count":0},{"what":"research","count":1,"command":"cerne research list --component cli"}],"budget":8000,"compact":false}`
	p, err := TaskContext(plainRepo(t), "F-0001", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if p.Text() != wantText {
		t.Errorf("text changed:\n%s\nwas:\n%s", p.Text(), wantText)
	}
	if string(raw) != wantJSON {
		t.Errorf("json changed:\n%s\nwas:\n%s", raw, wantJSON)
	}
}

// F-0718 crit. 2: a note that reaches the card through its idea is linked by
// the card, so the epic cut leaves it.
func TestEpicNoteCutKeepsTheNotesOfTheCardsIdea(t *testing.T) {
	cache, repo := epicFixture(t)
	seedInformingNote(t, repo, "N-0007", []string{"I-0001"}, domain.NoteActive, ccT0)
	cardIdea(t, repo, "I-0001", "F-0009")
	answer(t, repo, "F-0001", 10, "", "N-0001,N-0007")
	wantCut(t, cache, repo, "F-0009", "N-0001")
}
