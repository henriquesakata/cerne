package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// promoteFixture is linkedFixture with plat linked in the reader's .cernerc by
// hand, as a person would leave it, and the copy made.
func promoteFixture(t *testing.T) (reader, plat linkedProj) {
	t.Helper()
	t.Setenv("CERNE_ACTOR", "")
	reader, plat = linkedFixture(t)
	linkByHand(t, reader, "plat", plat)
	return reader, plat
}

func linkByHand(t *testing.T, p linkedProj, name string, base linkedProj) {
	t.Helper()
	path := filepath.Join(p.dir, ".cernerc")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	row := "\n[knowledge]\nbases = [{name = \"" + name + "\", backend = \"" + filepath.ToSlash(base.origin) + "\"}]\n"
	if err := os.WriteFile(path, append(data, row...), 0o644); err != nil {
		t.Fatal(err)
	}
	p.ok(t, "pull")
}

func (p linkedProj) note(t *testing.T, id string) store.Note {
	t.Helper()
	n, err := store.LoadNote(p.repo, id)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// F-0767 crit. 1: a note is marked at birth or later, the mark stays in the
// project with the note in force, and --clear takes it away. An agent may mark.
func TestPromoteMarkACandidate(t *testing.T) {
	reader, plat := promoteFixture(t)
	t.Setenv("CERNE_ACTOR", "agent:test")
	before := plat.head(t)

	reader.ok(t, "note", "new", "every command line has a timeout", "--candidate-for", "plat")
	n := reader.note(t, "N-0002")
	if n.CandidateFor == nil || n.CandidateFor.Branch != "main" || n.CandidateFor.ID != "" || n.State != "active" {
		t.Fatalf("after note new: %+v", n.CandidateFor)
	}
	if filepath.Base(n.CandidateFor.Backend) != filepath.Base(plat.origin) || strings.Contains(n.CandidateFor.Backend, "plat ") {
		t.Fatalf("mark holds %q, want the address of plat", n.CandidateFor.Backend)
	}

	reader.ok(t, "note", "candidate", "N-0001", "--for", "plat")
	if reader.note(t, "N-0001").CandidateFor == nil {
		t.Fatal("N-0001 not marked")
	}
	reader.ok(t, "note", "candidate", "N-0001", "--clear")
	if reader.note(t, "N-0001").CandidateFor != nil {
		t.Fatal("--clear left the mark")
	}
	if plat.head(t) != before {
		t.Fatal("marking wrote to the base")
	}

	for _, args := range [][]string{
		{"note", "candidate", "N-0001", "--for", "nowhere"},
		{"note", "candidate", "N-0001"},
		{"note", "candidate", "N-0001", "--for", "plat", "--clear"},
		{"note", "new", "another rule entirely", "--candidate-for", "nowhere"},
	} {
		if out, _, err := reader.run(t, args...); err == nil {
			t.Errorf("%v passed:\n%s", args, out)
		}
	}
	if _, err := store.LoadNote(reader.repo, "N-0003"); err == nil {
		t.Error("a refused note new left a note")
	}
	reader.ok(t, "note", "retire", "N-0001", "--reason", "gone")
	if _, _, err := reader.run(t, "note", "candidate", "N-0001", "--for", "plat"); err == nil {
		t.Error("a retired note was marked")
	}
}

// F-0767 crit. 1: the successor of marked notes keeps the mark when all of
// them have the same one, so a fixed erratum is still a candidate.
func TestPromoteSuccessorInheritsTheMark(t *testing.T) {
	reader, _ := promoteFixture(t)
	reader.ok(t, "note", "candidate", "N-0001", "--for", "plat")
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("# reader rule\n\nfixed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reader.ok(t, "note", "supersede", "N-0001", "--reason", "fixed", "--file", body)
	if reader.note(t, "N-0002").CandidateFor == nil {
		t.Fatal("successor lost the mark")
	}
	reader.ok(t, "note", "new", "a rule of nobody else")
	reader.ok(t, "note", "merge", "N-0002", "N-0003", "--reason", "one", "--file", body)
	if reader.note(t, "N-0004").CandidateFor != nil {
		t.Fatal("a merge with an unmarked note kept the mark")
	}
}

// F-0767 crit. 1: a note without the new fields is written byte for byte as
// before.
func TestPromoteUnmarkedNoteKeepsItsBytes(t *testing.T) {
	data, err := json.Marshal(store.Note{ID: "N-0001", Title: "t", State: "active"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"N-0001","title":"t","state":"active","created_at":"0001-01-01T00:00:00Z","updated_at":"0001-01-01T00:00:00Z"}`
	if string(data) != want {
		t.Fatalf("got %s", data)
	}
}
