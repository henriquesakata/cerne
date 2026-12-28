package index

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0765 crit. 2: one query says, per active note, the words of the text it
// holds, the part of the text's weight they are and whether one of them is not
// broad, in the order of RankActiveNotes.
func TestMatchActiveNotes(t *testing.T) {
	repoDir, now := t.TempDir(), time.Now()
	if err := store.InitLayout(repoDir, store.Project{Name: "P"}); err != nil {
		t.Fatal(err)
	}
	// "cliente" is broad: more than half of the notes and more than broadMin.
	bodies := []string{
		"cliente cpf máscara", "cliente", "cliente", "cliente", "nada", "cliente",
	}
	for i, body := range bodies {
		id := "N-000" + string(rune('1'+i))
		state := domain.NoteActive
		if i == 5 {
			state = domain.NoteSuperseded
		}
		if err := store.SaveNote(repoDir, store.Note{ID: id, Title: "t" + id, State: state, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		writeContent(t, repoDir, "content/notes/"+id+".md", "# t\n\n"+body+"\n")
	}
	dbPath := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, dbPath, time.Time{}); err != nil {
		t.Fatal(err)
	}
	const query = "o cpf do cliente com máscara"
	got, err := MatchActiveNotes(dbPath, query)
	if err != nil {
		t.Fatal(err)
	}
	ranked, err := RankActiveNotes(dbPath, query, -1)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range got {
		ids = append(ids, m.ID)
	}
	if !slices.Equal(ids, ranked) || len(got) != 4 {
		t.Fatalf("ids %v, want the ranking %v of the four active notes that match", ids, ranked)
	}
	first, broad := got[0], got[1]
	if first.ID != "N-0001" || !first.Narrow || first.Share < 0.99 || len(first.Words) != 3 || first.Words[2] != "cliente" {
		t.Errorf("first = %+v, want N-0001 holding every word, the broad one last", first)
	}
	if broad.Narrow || broad.Share <= 0 || broad.Share > 0.2 || !slices.Equal(broad.Words, []string{"cliente"}) {
		t.Errorf("second = %+v, want only the broad word", broad)
	}
	if m, err := MatchActiveNotes(filepath.Join(t.TempDir(), "none.db"), query); err != nil || m != nil {
		t.Errorf("missing index: %v %v", m, err)
	}
}

// F-0765 crit. 2: a text with no word to weigh matches nothing.
func TestMatchActiveNotesEmptyText(t *testing.T) {
	if m, err := MatchActiveNotes(filepath.Join(t.TempDir(), "index.db"), "a o"); err != nil || m != nil {
		t.Errorf("%v %v", m, err)
	}
}
