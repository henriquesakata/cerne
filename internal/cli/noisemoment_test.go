package cli

import (
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/server"
	"github.com/henriquesakata/cerne/internal/store"
)

// The file reminder says in the delivery, and so in the card's answer, that a
// note declaring the file came at its moment; one that only cites it says no
// context. Both the edit tool and the shell write, a subagent's own too.
//
// F-0825 crit. 1
func TestFileReminderRecordsTheEditContext(t *testing.T) {
	projDir, cacheDir, repoDir := fileProject(t, []string{"Keep a short", "edit:src/a.go"})
	seedEditNotes(t, repoDir, map[string][2]string{"N-0009": {"cites", "see src/a.go"}})
	if out, err := execCerne(t, "feature", "new", "Reminders", "--context", "Why.", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	for _, sess := range []string{"ed", "sh", "sub"} {
		if err := app.BindSession(cacheDir, sess, "F-0001"); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := execCerneStdin(t, editJSON(t, "ed", projDir, "src/a.go"), "hook", "work-gate"); err != nil || !strings.Contains(out, "N-0009") {
		t.Fatalf("edit: %v\n%s", err, out)
	}
	toolCall(t, bashJSON(t, "sh", projDir, "echo x > src/a.go"))
	toolCall(t, subagent(t, bashJSON(t, "sub", projDir, "echo x > src/a.go"), "a1"))

	for _, line := range strings.Split(strings.TrimSpace(deliveryText(t, cacheDir)), "\n") {
		declared := strings.Contains(line, `"note":"N-0001"`)
		if declared != strings.Contains(line, `"context":"edit:src/a.go"`) || !declared && strings.Contains(line, `"context"`) {
			t.Errorf("delivery: %s", line)
		}
	}
	shown, err := app.ShownNotes(cacheDir, repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	contexts := map[string][]string{}
	for _, n := range shown {
		contexts[n.ID] = n.Contexts
	}
	if !slices.Equal(contexts["N-0001"], []string{"edit:src/a.go"}) || !slices.Equal(contexts["N-0009"], []string{"path:src/a.go"}) {
		t.Errorf("the card's answer would carry %v", contexts)
	}
}

// Past three notes on a file, the one that helped there comes first, whether
// the answer says the file by edit: or by path:.
//
// F-0825 crit. 1
func TestHelpedOnTakesBothFileContexts(t *testing.T) {
	there := helpedOn("src/a.go")
	for context, want := range map[string]bool{"edit:src/a.go": true, "path:src/a.go": true, "edit:src/b.go": false, "bash:make": false} {
		if there(context) != want {
			t.Errorf("%s: %v", context, !want)
		}
	}
}

// cerne dream --notes --due, cerne next and the Dreaming screen's route count
// the same notes: noise before the moment picks none, noise at it, misses and
// the noise of a note with no moment do.
//
// F-0825 crit. 4
func TestNotesDueCountsNoiseAtItsMomentEverywhere(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation", "Alpha body.", "Bravo body.", "Charlie body.")
	quiet, err := app.CreateNote(repoDir, projDir, "Delta", "Delta body.", nil, nil, []string{"partDelta"}, nil, "", nil, true, false)
	if err != nil {
		t.Fatal(err)
	}
	answers := []struct{ note, side, context string }{
		{"N-0001", "noise", "link"}, {"N-0002", "noise", "edit:Bravo/x"},
		{"N-0003", "helped", "search"}, {quiet.ID, "noise", "link"},
	}
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		for i, a := range answers {
			for c := range 2 {
				ev := domain.NewEvent(fmt.Sprintf("F-%d%03d", c+1, i), "feature.note_feedback",
					map[string]string{a.side: a.note, "contexts": `{"` + a.note + `":["` + a.context + `"]}`}, "human")
				ev.At = time.Now().UTC()
				if err := store.AppendEvent(repoDir, ev); err != nil {
					return "", err
				}
			}
		}
		return "cerne: answers", nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSetting(projDir, "dream.notes_due", project.ScopeProject, "1"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	server.New(repoDir, projDir, "").ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/api/dream/due", nil))
	if !strings.Contains(rec.Body.String(), `"waiting": 3`) {
		t.Errorf("route: %s", rec.Body)
	}
	if out, err := execCerne(t, "next", "--dir", projDir); err != nil || !strings.Contains(out, "3 notes") {
		t.Errorf("next: %v\n%s", err, out)
	}
	if out := dreamRun1(t, projDir, "--notes", "--due"); !strings.Contains(out, "3 note(s)") {
		t.Errorf("--due:\n%s", out)
	}
}
