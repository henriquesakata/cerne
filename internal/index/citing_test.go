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

// F-0725 crit. 2: a citation in lower case is one.
func TestLiveCitingIgnoresCase(t *testing.T) {
	repo := t.TempDir()
	if err := store.SaveDecision(repo, store.Decision{ID: "D-0001", Title: "After [[n-0001]]", State: domain.DecisionActive}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveDecision(repo, store.Decision{ID: "D-0002", Title: "N-0001a and N-0001_v2", State: domain.DecisionActive}); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repo, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := LiveCiting(db, []string{"N-0001"})
	if want := map[string][]string{"N-0001": {"D-0001"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("LiveCiting = %v, %v; want %v", got, err, want)
	}
}

// F-0766 crit. 1: a base's note of the same number cites nothing of here.
func TestLiveCitingIgnoresBaseIDs(t *testing.T) {
	repo := t.TempDir()
	if err := store.SaveDecision(repo, store.Decision{ID: "D-0001", Title: "After [[plat:N-0001]]", State: domain.DecisionActive}); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repo, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, err := LiveCiting(db, []string{"N-0001"}); err != nil || len(got) != 0 {
		t.Fatalf("LiveCiting = %v, %v", got, err)
	}
}

// F-0766 crit. 1: the body is read the same way as the title.
func TestLiveCitingIgnoresBaseIDsOfABody(t *testing.T) {
	repo := t.TempDir()
	if err := store.SaveDecision(repo, store.Decision{ID: "D-0001", Title: "After the base", State: domain.DecisionActive}); err != nil {
		t.Fatal(err)
	}
	body := filepath.Join(repo, "content", "decisions", "D-0001.md")
	if err := os.MkdirAll(filepath.Dir(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(body, []byte("We follow plat:N-0001.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repo, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, err := LiveCiting(db, []string{"N-0001"}); err != nil || len(got) != 0 {
		t.Fatalf("LiveCiting = %v, %v", got, err)
	}
}
