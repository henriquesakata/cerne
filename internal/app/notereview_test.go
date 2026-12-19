package app

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0622 crit. 1: a note is unreviewed when an agent wrote it and no person
// kept the content as it stands.
func TestNoteUnreviewedRule(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	mk := func(actor string) store.Note {
		t.Setenv("CERNE_ACTOR", actor)
		n, err := CreateNote(repoDir, projDir, "Nota "+actor, "corpo", nil, nil, nil, nil, "", nil, false, false)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	keep := func(actor, id string) store.Note {
		t.Setenv("CERNE_ACTOR", actor)
		n, err := KeepNote(repoDir, projDir, id)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	agent, person := mk("agent"), mk("human")
	if !agent.ByAgent || person.ByAgent {
		t.Fatalf("ByAgent = %v / %v, want true / false", agent.ByAgent, person.ByAgent)
	}
	if !NoteUnreviewed(repoDir, agent) {
		t.Fatal("agent note without keep must be unreviewed")
	}
	if NoteUnreviewed(repoDir, person) {
		t.Fatal("a person's note is never unreviewed")
	}
	if NoteUnreviewed(repoDir, store.Note{ID: "N-0001"}) {
		t.Fatal("a note from before the rule (no ByAgent) is outside it")
	}
	if kept := keep("agent", agent.ID); !NoteUnreviewed(repoDir, kept) {
		t.Fatal("an agent's keep does not clear the mark")
	}
	// F-0622 crit. 6: a person's keep clears it ...
	kept := keep("human", agent.ID)
	if NoteUnreviewed(repoDir, kept) {
		t.Fatal("a person's keep must clear the mark")
	}
	// ... until the content changes afterwards.
	f, err := os.OpenFile(NoteDocPath(repoDir, agent.ID), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("\nmais\n")
	f.Close()
	if !NoteUnreviewed(repoDir, kept) {
		t.Fatal("a changed body voids the person's keep")
	}
}

// markAgent flags note id as written by an agent, as CreateNote does.
func markAgent(t *testing.T, repo, id string) {
	t.Helper()
	n, err := store.LoadNote(repo, id)
	if err != nil {
		t.Fatal(err)
	}
	n.ByAgent = true
	if err := store.SaveNote(repo, n); err != nil {
		t.Fatal(err)
	}
}

// F-0622 crit. 2, 7: the path and command deliveries carry the state of the
// note and the mark changes neither the order nor the cut.
func TestDeliveriesCarryUnreviewed(t *testing.T) {
	repo := t.TempDir()
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	seedWhenNote(t, repo, "N-0001", "first", "b", t0, "edit:a/b.go", "bash:git tag")
	seedWhenNote(t, repo, "N-0002", "second", "b", t0.Add(time.Hour), "edit:a/b.go", "bash:git tag")
	cache := buildIndex(t, repo)
	run := func() ([]string, []bool, []string, []bool) {
		var pi, ci []string
		var pu, cu []bool
		ps, err := NotesForPath(context.Background(), cache, repo, "a/b.go", nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range ps {
			pi, pu = append(pi, n.ID), append(pu, n.Unreviewed)
		}
		cs, err := NotesForCommand(context.Background(), cache, repo, "git tag x")
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range cs {
			ci, cu = append(ci, n.ID), append(cu, n.Unreviewed)
		}
		return pi, pu, ci, cu
	}
	pi, pu, ci, cu := run()
	if !slices.Equal(pu, []bool{false, false}) || !slices.Equal(cu, []bool{false, false}) {
		t.Fatalf("no agent note yet, got %v %v", pu, cu)
	}
	markAgent(t, repo, "N-0001")
	pi2, pu2, ci2, cu2 := run()
	if !slices.Equal(pi, pi2) || !slices.Equal(ci, ci2) {
		t.Fatalf("the mark changed the order: %v %v -> %v %v", pi, ci, pi2, ci2)
	}
	for i, id := range pi2 {
		if pu2[i] != (id == "N-0001") {
			t.Fatalf("path %s unreviewed = %v", id, pu2[i])
		}
	}
	for i, id := range ci2 {
		if cu2[i] != (id == "N-0001") {
			t.Fatalf("command %s unreviewed = %v", id, cu2[i])
		}
	}
}

// F-0622 crit. 3, 7: a context item carries unreviewed, and only that item.
func TestContextItemUnreviewed(t *testing.T) {
	repo := contextFixture(t)
	before, err := TaskContext(repo, "", "T-0002", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	markAgent(t, repo, "N-0001")
	after, err := TaskContext(repo, "", "T-0002", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ringIDs(before.Items), ringIDs(after.Items)) {
		t.Fatal("the mark changed the delivered items")
	}
	for _, it := range after.Items {
		if it.Unreviewed != (it.ID == "N-0001") {
			t.Fatalf("%s unreviewed = %v", it.ID, it.Unreviewed)
		}
	}
	if !strings.Contains(after.Text(), "Note N-0001 (not reviewed)") {
		t.Fatalf("text lacks the mark:\n%s", after.Text())
	}
	raw, _ := json.Marshal(after.Items)
	if strings.Count(string(raw), `"unreviewed":true`) != 1 {
		t.Fatalf("json must carry unreviewed once: %s", raw)
	}
}

// F-0622 crit. 6: an agent's keep never undoes a person's review that still
// holds; once the content changes, the person's review stops holding.
func TestAgentKeepKeepsAPersonsReview(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	t.Setenv("CERNE_ACTOR", "agent")
	n, err := CreateNote(repoDir, projDir, "Nota", "corpo", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_ACTOR", "human")
	if _, err := KeepNote(repoDir, projDir, n.ID); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_ACTOR", "agent")
	kept, err := KeepNote(repoDir, projDir, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if NoteUnreviewed(repoDir, kept) {
		t.Fatal("an agent's keep brought the mark back over a person's review")
	}
}
