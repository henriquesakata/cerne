package index

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0724 crit. 8: the documents that still cite a note are the live ones, each
// once, and only by that very id.
func TestLiveCiting(t *testing.T) {
	repo := t.TempDir()
	save := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	doc := func(rel, body string) {
		t.Helper()
		p := filepath.Join(repo, filepath.FromSlash(rel))
		save(os.MkdirAll(filepath.Dir(p), 0o755))
		save(os.WriteFile(p, []byte(body), 0o644))
	}
	for id, st := range map[string]domain.NoteState{"N-0001": domain.NoteActive, "N-0002": domain.NoteActive, "N-0003": domain.NoteSuperseded} {
		save(store.SaveNote(repo, store.Note{ID: id, Title: "Note " + id, State: st}))
	}
	doc("content/notes/N-0002.md", "---\ncerne_id: N-0002\n---\n\nSee [[N-0001]].\n")
	doc("content/notes/N-0003.md", "See N-0001.\n")
	save(store.SaveDecision(repo, store.Decision{ID: "D-0001", Title: "After N-0001", State: domain.DecisionActive}))
	save(store.SaveDecision(repo, store.Decision{ID: "D-0002", Title: "RN-0001 and N-00012 and N 0001", State: domain.DecisionActive}))
	for id, st := range map[string]domain.FeatureState{"F-0001": domain.StateInDevelopment, "F-0002": domain.StateImplemented, "F-0003": domain.StateRejected, "F-0004": domain.StateDone} {
		save(store.SaveFeature(repo, store.Feature{ID: id, Title: "Card", State: st}))
		doc("content/features/"+id+"/spec.md", "N-0001 says so.\n")
		doc("content/features/"+id+"/plan.md", "N-0001 again.\n")
	}
	db := filepath.Join(t.TempDir(), "index.db")
	save(Rebuild(repo, db, time.Now()))
	got, err := LiveCiting(db, []string{"N-0001", "N-0002"})
	if want := map[string][]string{"N-0001": {"D-0001", "F-0001", "F-0002", "N-0002"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("LiveCiting = %v, %v; want %v", got, err, want)
	}
}
