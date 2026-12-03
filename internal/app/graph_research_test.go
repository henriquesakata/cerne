package app

import (
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0548 crit. 10: a research is a node; [[Q-NNNN]] in a note is a links
// edge to it, and a source's informs reaches it as an informs edge.
func TestBuildGraphResearchNodeAndLinks(t *testing.T) {
	repo := t.TempDir()
	now := time.Now()
	if err := store.SaveResearch(repo, store.Research{ID: "Q-0001", Title: "Pergunta", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveNote(repo, store.Note{ID: "N-0001", Title: "Cita", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveReference(repo, store.Reference{ID: "R-0001", Title: "Fonte", State: domain.ReferenceCurrent, Informs: []string{"Q-0001"}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	writeDoc(t, repo, "content/notes/N-0001.md", "---\ncerne_id: N-0001\n---\n\nVeja [[Q-0001]] e [[Q-9999]].\n")
	g, err := BuildGraph(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(g.Nodes, Node{ID: "Q-0001", Kind: KindResearch, Title: "Pergunta", State: "recorded"}) {
		t.Fatalf("no research node: %+v", g.Nodes)
	}
	want := map[Edge]bool{{From: "N-0001", To: "Q-0001", Type: EdgeLinks}: false, {From: "R-0001", To: "Q-0001", Type: EdgeInforms}: false}
	for _, e := range g.Edges {
		if _, ok := want[e]; ok {
			want[e] = true
		}
		if e.To == "Q-9999" {
			t.Errorf("an edge to a missing research: %+v", e)
		}
	}
	for e, ok := range want {
		if !ok {
			t.Errorf("missing edge %+v in %+v", e, g.Edges)
		}
	}
}
