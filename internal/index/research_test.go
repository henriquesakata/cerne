package index

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0548 crit. 9: a research is found by its question and by its body, with
// the kind research, on a full rebuild and on an incremental update.
func TestSearchFindsResearch(t *testing.T) {
	repoDir := t.TempDir()
	now := time.Now().UTC()
	if err := store.SaveResearch(repoDir, store.Research{
		ID: "Q-0001", Title: "Quais as dores do spec-driven development?",
		Components: []string{"sdd"}, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	writeContent(t, repoDir, "content/research/Q-0001.md",
		"---\ncerne_id: Q-0001\n---\n\n## Método\n\nBusquei fóruns.\n\n## Achados\n\nA deriva ofusca o contrato zebrafish.\n\n## Lacunas\n\nNenhuma.\n")
	dbPath := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, dbPath, time.Time{}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"dores", "zebrafish", "sdd"} {
		res, err := Search(dbPath, q, 10)
		if err != nil || len(res) != 1 || res[0].EntityID != "Q-0001" || res[0].Kind != "research" {
			t.Fatalf("Search(%q) = %+v, %v; want Q-0001 as research", q, res, err)
		}
	}
	ents, _, err := SearchEntities(dbPath, "zebrafish", 10)
	if err != nil || len(ents) != 1 || ents[0].EntityID != "Q-0001" || ents[0].Kind != "research" {
		t.Fatalf("SearchEntities = %+v, %v", ents, err)
	}
	ranked, err := RankEntities(dbPath, "o que o contrato zebrafish diz sobre deriva?", 5)
	if err != nil || len(ranked) == 0 || ranked[0].EntityID != "Q-0001" {
		t.Fatalf("RankEntities (ask) = %+v, %v", ranked, err)
	}

	// Incremental: a second research arrives through Update.
	if err := store.SaveResearch(repoDir, store.Research{ID: "Q-0002", Title: "Contraprova do narval", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	writeContent(t, repoDir, "content/research/Q-0002.md", "---\ncerne_id: Q-0002\n---\n\n## Método\n\nx\n\n## Achados\n\nnarval confirmado\n\n## Lacunas\n\nnone\n")
	if err := Update(repoDir, dbPath, []string{"Q-0002"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if res, err := Search(dbPath, "narval", 10); err != nil || len(res) == 0 || res[0].EntityID != "Q-0002" {
		t.Fatalf("after Update: %+v, %v", res, err)
	}
}
