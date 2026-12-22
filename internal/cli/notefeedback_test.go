package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// shownOn binds session sess to card an hour ago and delivers each note to it.
func shownOn(t *testing.T, repoDir, sess, card string, ids ...string) {
	t.Helper()
	cache, at := filepath.Dir(repoDir), time.Now().Add(-time.Hour)
	if err := cost.AppendBind(cache, cost.Bind{Session: sess, Entity: card, Harness: cost.HarnessClaudeCode, TS: at}); err != nil {
		t.Fatal(err)
	}
	contexts := map[string]string{}
	for _, id := range ids {
		contexts[id] = "link"
	}
	app.RecordContextDeliveries(cache, at.Add(time.Minute), app.DeliveryContext, card, sess, ids, contexts)
}

// F-0710 crit. 3, 4, 5: the command records the answer, refuses a note the
// card was not shown, and note show counts it per context, in text and JSON.
func TestNoteFeedbackCommandAndNoteShow(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedResultFeatures(t, repoDir, domain.StateImplemented)
	for _, id := range []string{"N-0001", "N-0002", "N-0003"} {
		seedLearnNote(t, repoDir, id, "body", nil, nil, domain.NoteActive, time.Now())
	}
	commitBackend(t, repoDir)
	shownOn(t, repoDir, "s1", "F-0001", "N-0001", "N-0002")

	out, err := execCerne(t, "note", "show", "N-0001", "--dir", projDir)
	if err != nil || strings.Contains(out, "feedback on ") {
		t.Fatalf("no answer, no line: %v\n%s", err, out)
	}
	out, err = execCerne(t, "note", "feedback", "F-0001", "--helped", "N-0001", "--noise", "N-0003", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "not shown") || !strings.Contains(err.Error(), "N-0003") {
		t.Fatalf("a note not shown is refused: %v\n%s", err, out)
	}
	out, err = execCerne(t, "note", "feedback", "f-0001", "--helped", "n-0001", "--noise", "N-0002", "--dir", projDir)
	if err != nil || !strings.Contains(out, "F-0001: 1 helped, 1 noise") {
		t.Fatalf("feedback: %v\n%s", err, out)
	}
	if events, _ := store.ReadEvents(repoDir); len(events) == 0 {
		t.Fatal("no event")
	}
	for note, want := range map[string]string{
		"N-0001": "feedback on link: helped on 1 card(s), noise on 0",
		"N-0002": "feedback on link: helped on 0 card(s), noise on 1",
	} {
		if out, err = execCerne(t, "note", "show", note, "--dir", projDir); err != nil || !strings.Contains(out, want) {
			t.Errorf("note show %s lacks %q: %v\n%s", note, want, err, out)
		}
	}
	out, err = execCerne(t, "note", "show", "N-0001", "--json", "--dir", projDir)
	if err != nil || !strings.Contains(out, `"feedback": [`) || !strings.Contains(out, `"helped": 1`) || !strings.Contains(out, `"context": "link"`) {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if out, _ = execCerne(t, "note", "show", "N-0003", "--json", "--dir", projDir); strings.Contains(out, `"feedback"`) {
		t.Fatalf("json with no answer carries feedback:\n%s", out)
	}
}
