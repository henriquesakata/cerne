package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// calledNoise makes two delivered cards call the notes noise.
func calledNoise(t *testing.T, repoDir string, notes ...string) {
	t.Helper()
	now := time.Now().UTC()
	for _, card := range []string{"F-0801", "F-0802"} {
		if err := store.SaveFeature(repoDir, store.Feature{ID: card, Title: "Delivered " + card, State: domain.StateDone, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		ev := domain.NewEvent(card, "feature.note_feedback", map[string]string{"helped": "", "noise": strings.Join(notes, ",")}, "agent")
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
}

// On an edit, four candidates for three places with the first
// rejected; the count of the rest leaves it out.
// F-0815 crit. 4
func TestRejectedNoteOnEditAndCommand(t *testing.T) {
	projDir, repoDir := toolNotesProject(t,
		[]string{"First", "bash:git tag", "edit:src/**"},
		[]string{"Second", "bash:git tag", "edit:src/**"},
		[]string{"Third", "bash:git tag", "edit:src/**"},
		[]string{"Fourth", "bash:git tag", "edit:src/**"},
		[]string{"Fifth", "bash:git tag", "edit:src/**"},
	)
	cache := filepath.Dir(repoDir)
	_, all := pathNotesBlock(cache, repoDir, projDir, "s0", "", "src/a.go", "")
	if len(all) != 3 {
		t.Fatalf("shown = %v", all)
	}
	calledNoise(t, repoDir, all[0])
	block, ids := pathNotesBlock(cache, repoDir, projDir, "s1", "", "src/a.go", "")
	if len(ids) != 3 || strings.Contains(block, all[0]) || !strings.Contains(block, "(+1: cerne note list --path") {
		t.Errorf("edit %v:\n%s", ids, block)
	}
	out, _ := execCerneStdin(t, bashJSON(t, "s2", projDir, "git tag v1"), "hook", "tool-notes")
	ctx := contextEnvelope(t, out).HookSpecificOutput.AdditionalContext
	if strings.Contains(ctx, all[0]) || strings.Count(ctx, "\n- ") != 3 || !strings.Contains(ctx, "(+1: ") {
		t.Errorf("command:\n%s", ctx)
	}
}

// The prompt reminder, with no card in the session and on
// the card that links the note.
// F-0815 crit. 4
// F-0815 crit. 5
func TestRejectedNoteOnThePromptReminder(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	notes := map[string][2]string{}
	for _, id := range []string{"N-0001", "N-0002", "N-0003", "N-0004"} {
		notes[id] = [2]string{"Webhook cliente timeout " + id, "b"}
	}
	seedEditNotes(t, repoDir, notes)
	calledNoise(t, repoDir, "N-0001", "N-0002")
	out, _ := execCerneStdin(t, promptJSON(t, "s", projDir, promptSymptom), "hook", "prompt-notes")
	if strings.Count(out, "— Webhook") != 2 || strings.Contains(out, "timeout N-0001") || strings.Contains(out, "timeout N-0002") {
		t.Fatalf("no card: %s", out)
	}
	// The reminder keeps what the card links.
	id := "F-0900"
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Bound", State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	n, err := store.LoadNote(repoDir, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	n.Informs = []string{id}
	if err := store.SaveNote(repoDir, n); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	if err := app.BindSession(filepath.Dir(repoDir), "bound", id); err != nil {
		t.Fatal(err)
	}
	out, _ = execCerneStdin(t, promptJSON(t, "bound", projDir, promptSymptom), "hook", "prompt-notes")
	if !strings.Contains(out, "timeout N-0001") || strings.Contains(out, "timeout N-0002") {
		t.Fatalf("on the card that links N-0001: %s", out)
	}
	// An unreadable log offers the notes as today.
	// F-0815 crit. 9
	if err := os.WriteFile(filepath.Join(repoDir, "events", "9999-99.ndjson"), []byte(`{"type":"feature.note_feedback",`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(repoDir), "note-ratings.json")); err != nil { // what the hooks above kept
		t.Fatal(err)
	}
	out, err = execCerneStdin(t, promptJSON(t, "broken", projDir, promptSymptom), "hook", "prompt-notes")
	if err != nil || strings.Count(out, "— Webhook") != 3 {
		t.Fatalf("broken log: %v %s", err, out)
	}
}

// Note show says the note is rejected, by which cards, and how
// it comes back; the note stays active, and a rule is never rejected.
// F-0819 crit. 4
// F-0815 crit. 7
func TestNoteShowSaysRejected(t *testing.T) {
	projDir, repoDir := toolNotesProject(t, []string{"First", "edit:src/**"})
	if out := stdoutOf(t, "note", "show", "N-0001", "--dir", projDir); strings.Contains(out, "rejected") {
		t.Fatalf("before:\n%s", out)
	}
	calledNoise(t, repoDir, "N-0001")
	out := stdoutOf(t, "note", "show", "N-0001", "--dir", projDir)
	for _, want := range []string{"[active]", "rejected: not pushed at its file or command", "F-0801, F-0802", "answering that it helped", "text, title, gist, conditions or components", "score above 3.5"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
	if out := stdoutOf(t, "note", "show", "N-0001", "--json", "--dir", projDir); !strings.Contains(out, `"rejected_by": [`) || !strings.Contains(out, `"F-0802"`) {
		t.Errorf("json:\n%s", out)
	}
	n, err := store.LoadNote(repoDir, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	n.Components = []string{domain.ConventionComponent}
	if err := store.SaveNote(repoDir, n); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	if out := stdoutOf(t, "note", "show", "N-0001", "--json", "--dir", projDir); strings.Contains(out, "rejected_by") {
		t.Errorf("a rule:\n%s", out)
	}
}
