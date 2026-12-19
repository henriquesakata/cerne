package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0663 crit. 2
func TestNoteAndRunbookKeepSkill(t *testing.T) {
	dir := t.TempDir()
	n := Note{ID: "N-0001", Title: "t", State: domain.NoteActive, Skill: "tag a release"}
	if err := SaveNote(dir, n); err != nil {
		t.Fatal(err)
	}
	got, err := LoadNote(dir, "N-0001")
	if err != nil || got.Skill != "tag a release" {
		t.Fatalf("note skill = %q, %v", got.Skill, err)
	}
	rb := Runbook{ID: "RB-0001", Title: "t", State: domain.RunbookActive, Skill: "ship"}
	if err := SaveRunbook(dir, rb); err != nil {
		t.Fatal(err)
	}
	gotRB, err := LoadRunbook(dir, "RB-0001")
	if err != nil || gotRB.Skill != "ship" {
		t.Fatalf("runbook skill = %q, %v", gotRB.Skill, err)
	}
	// An entity without a name serializes exactly as before the field existed.
	if err := SaveNote(dir, Note{ID: "N-0002", Title: "t", State: domain.NoteActive}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, notesSubdir, "N-0002.json"))
	if strings.Contains(string(raw), "skill") {
		t.Fatalf("empty skill leaked into JSON: %s", raw)
	}
}
