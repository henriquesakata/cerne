package index

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedKnowledge builds an index with long delivered cards holding every term of
// "commit web dist build" and the knowledge entities of each state.
func seedKnowledge(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	now := time.Now().UTC()
	doc := func(rel, body string) {
		p := filepath.Join(repo, "content", rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"F-0001", "F-0002", "F-0003"} {
		must(store.SaveFeature(repo, store.Feature{ID: id, Title: "Card", State: domain.StateImplemented, CreatedAt: now, UpdatedAt: now}))
		doc("features/"+id+"/spec.md", "commit web dist build")
	}
	note := func(id string, state domain.NoteState, body string) {
		must(store.SaveNote(repo, store.Note{ID: id, Title: "Nota", State: state, CreatedAt: now, UpdatedAt: now}))
		doc("notes/"+id+".md", body)
	}
	note("N-0001", domain.NoteActive, "never commit the dist") // 2 of 4: half
	note("N-0002", domain.NoteActive, "only commit")           // 1 of 4: under
	note("N-0003", domain.NoteSuperseded, "commit web dist build")
	must(store.SaveDecision(repo, store.Decision{ID: "D-0001", Title: "Retirada", State: domain.DecisionRetired, CreatedAt: now, UpdatedAt: now}))
	doc("decisions/D-0001.md", "commit web dist build")
	must(store.SaveReference(repo, store.Reference{ID: "R-0001", Title: "Obsoleta", State: domain.ReferenceObsolete, CreatedAt: now, UpdatedAt: now}))
	doc("references/R-0001.md", "commit web dist build")
	must(store.SaveReference(repo, store.Reference{ID: "R-0002", Title: "Atual", State: domain.ReferenceCurrent, CreatedAt: now, UpdatedAt: now}))
	doc("references/R-0002.md", "web dist build")
	must(store.SaveRunbook(repo, store.Runbook{ID: "RB-0001", Title: "Roteiro", State: domain.RunbookActive, CreatedAt: now, UpdatedAt: now}))
	doc("runbooks/RB-0001.md", "commit web")
	must(store.SaveResearch(repo, store.Research{ID: "Q-0001", Title: "Pergunta", CreatedAt: now}))
	doc("research/Q-0001.md", "dist build")
	db := filepath.Join(t.TempDir(), "index.db")
	must(Rebuild(repo, db, time.Time{}))
	return db
}

// F-0720 crit. 2: the group is ranked over the knowledge in force only, even
// when the cards fill the limit. F-0742 crit. 2: the floor is a share of the
// query's weight. F-0742 crit. 3: a reference comes after the notes, runbooks
// and research.
func TestSearchCurrentOnlyKnowledgeInForce(t *testing.T) {
	db := seedKnowledge(t)
	cards, _, err := SearchEntities(db, "commit web dist build", 2)
	if err != nil || len(cards) != 2 {
		t.Fatalf("cards = %v, %v", entityIDs(cards), err)
	}
	got, err := SearchCurrent(db, "commit web dist build", 5)
	if err != nil {
		t.Fatal(err)
	}
	ids := entityIDs(got)
	if len(ids) != 4 || ids[3] != "R-0002" {
		t.Fatalf("group = %v, want R-0002 (a reference, 3 terms) last of 4", ids)
	}
	slices.Sort(ids)
	if want := []string{"N-0001", "Q-0001", "R-0002", "RB-0001"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("group = %v, want %v", ids, want)
	}
	if got[0].Snippet == "" {
		t.Fatalf("group lines keep their snippet: %+v", got[0])
	}
	if got, err = SearchCurrent(db, "commit web dist build", 2); err != nil || len(got) != 2 {
		t.Fatalf("limit 2 = %v, %v", entityIDs(got), err)
	}
}

// F-0720 crit. 7: FTS5 syntax is matched as written, over the knowledge only,
// and a query FTS5 rejects is retried as a phrase.
func TestSearchCurrentSyntax(t *testing.T) {
	db := seedKnowledge(t)
	got, err := SearchCurrent(db, `"web dist build"`, 5)
	if err != nil || !reflect.DeepEqual(entityIDs(got), []string{"R-0002"}) {
		t.Fatalf("phrase = %v, %v; want [R-0002]", entityIDs(got), err)
	}
	got, err = SearchCurrent(db, "only OR zzzz", 5)
	if err != nil || !reflect.DeepEqual(entityIDs(got), []string{"N-0002"}) {
		t.Fatalf("OR = %v, %v; want [N-0002]", entityIDs(got), err)
	}
	if got, err = SearchCurrent(db, `commit"`, 5); err != nil || len(got) == 0 {
		t.Fatalf("invalid query = %v, %v", entityIDs(got), err)
	}
}
