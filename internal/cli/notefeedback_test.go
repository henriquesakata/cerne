package cli

import (
	"encoding/json"
	"fmt"
	"os"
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
	// A note typed twice is recorded, and counted, once.
	out, err = execCerne(t, "note", "feedback", "f-0001", "--helped", "N-0001,n-0001", "--noise", "N-0002,N-0002", "--wait", "--dir", projDir)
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

const notesQuestion = "Which of these notes helped on %s, and which were noise?"

// completeCard seeds the in-development card id with its docs and n notes,
// N-0001 onwards, ready for feature complete.
func completeCard(t *testing.T, repoDir, id string, n int) (ids []string) {
	t.Helper()
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Card " + id, State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Spec."))
	writeDoc(t, repoDir, id, "result.md", realDoc(id, "Result."))
	for i := 1; i <= n; i++ {
		note := fmt.Sprintf("N-%04d", i)
		seedLearnNote(t, repoDir, note, "body", nil, nil, domain.NoteActive, now)
		ids = append(ids, note)
	}
	commitBackend(t, repoDir)
	return ids
}

func deliveryLog(t *testing.T, repoDir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// F-0710 crit. 1, 2: complete of a feature, a bug or a task asks about the
// notes the card was shown, read ones first; it writes no delivery, and the
// command it prints runs once the ids are swapped in.
func TestNoteFeedbackCompletePromptAsksOncePerCard(t *testing.T) {
	for _, id := range []string{"F-0001", "B-0001", "T-0001"} {
		t.Run(id, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			ids := completeCard(t, repoDir, id, 2)
			shownOn(t, repoDir, "s1", id, ids...)
			shownOn(t, repoDir, "s2", id, "N-0001")
			app.RecordNoteUse(filepath.Dir(repoDir), "N-0002", "s1", time.Now().Add(-time.Minute))
			before := deliveryLog(t, repoDir)

			out, err := execCerne(t, "feature", "complete", id, "--dir", projDir)
			if err != nil {
				t.Fatalf("complete: %v\n%s", err, out)
			}
			want := fmt.Sprintf(notesQuestion, id) + "\n" +
				"  N-0002  Title of N-0002  (read)\n" +
				"  N-0001  Title of N-0001  (shown 2 times, not read)\n" +
				"helped: the note changed what you did; noise: it had nothing to do with the task; leave out one that is neither, or that neither you nor a subagent of yours saw.\n" +
				"cerne note feedback " + id + " --helped N-x,N-y --noise N-z\n" +
				starLine +
				// F-0816 crit. 9
				"add --about \"N-z=word,synonym\" when the noise is about one subject: the note then shows only in cards that deal with it.\n"
			if !strings.Contains(out, want) {
				t.Fatalf("complete lacks\n%s\ngot:\n%s", want, out)
			}
			if strings.Index(out, want) > strings.LastIndex(out, "Next step:") {
				t.Errorf("Next step must stay last:\n%s", out)
			}
			if after := deliveryLog(t, repoDir); after != before {
				t.Errorf("the block wrote to the delivery log:\n%s", after)
			}
			args := strings.Fields(strings.NewReplacer("N-x,N-y", "N-0002", "N-z", "N-0001").Replace("note feedback " + id + " --helped N-x,N-y --noise N-z"))
			if out, err := execCerne(t, append(args, "--dir", projDir)...); err != nil {
				t.Fatalf("the printed command: %v\n%s", err, out)
			}
		})
	}
}

// F-0710 crit. 1, 2: at most ten notes in at most fourteen lines; a note that
// is no longer active is left out.
func TestNoteFeedbackCompletePromptCapsAtTen(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	ids := completeCard(t, repoDir, "F-0001", 13)
	seedLearnNote(t, repoDir, "N-0013", "body", nil, nil, domain.NoteSuperseded, time.Now())
	commitBackend(t, repoDir)
	shownOn(t, repoDir, "s1", "F-0001", ids...)

	out, err := execCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	start := strings.Index(out, "Which of these notes")
	end := strings.Index(out, "--noise N-z\n")
	if start < 0 || end < 0 {
		t.Fatalf("no block:\n%s", out)
	}
	block := out[start:end]
	if lines := strings.Count(block, "\n") + 1; lines != 14 {
		t.Errorf("block has %d lines, want 14:\n%s", lines, block)
	}
	if strings.Count(block, "(shown 1 time, not read)") != 10 || !strings.Contains(block, "  and 2 more\n") || strings.Contains(block, "N-0013") {
		t.Errorf("want 10 notes, 2 more and no superseded one:\n%s", block)
	}
}

// F-0710 crit. 1: a card shown no note prints nothing, and neither does an epic.
func TestNoteFeedbackCompletePromptSilent(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	completeCard(t, repoDir, "F-0001", 1)
	out, err := execCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	if err != nil || strings.Contains(out, "Which of these notes") {
		t.Fatalf("no note shown: %v\n%s", err, out)
	}
	completeCard(t, repoDir, "E-0002", 1)
	shownOn(t, repoDir, "s1", "E-0002", "N-0001")
	var b strings.Builder
	printCompleteQuestions(&b, repoDir, projDir, "E-0002")
	if b.Len() != 0 {
		t.Fatalf("an epic got the question:\n%s", b.String())
	}
}

// F-0710 crit. 6: an unreadable log leaves the card concluded, with no block.
func TestNoteFeedbackCompletePromptFailsOpen(t *testing.T) {
	for _, file := range []string{"notedelivery.ndjson", "costbind.ndjson"} {
		t.Run(file, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			completeCard(t, repoDir, "F-0001", 1)
			if err := os.Mkdir(filepath.Join(filepath.Dir(repoDir), file), 0o755); err != nil {
				t.Fatal(err)
			}
			out, err := execCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
			if err != nil || strings.Contains(out, "Which of these notes") {
				t.Fatalf("complete: %v\n%s", err, out)
			}
			if f, _ := store.LoadFeature(repoDir, "F-0001"); f.State != domain.StateImplemented {
				t.Fatalf("state = %s", f.State)
			}
		})
	}
}

// F-0710 crit. 5: an event log that cannot be read takes only the feedback out
// of note show, with one warning on stderr.
func TestNoteFeedbackShowSurvivesAnUnreadableEventLog(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedLearnNote(t, repoDir, "N-0001", "the note body", nil, nil, domain.NoteActive, time.Now())
	commitBackend(t, repoDir)
	p := filepath.Join(repoDir, "events", "2026-12.ndjson")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("<<<<<<< HEAD\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, extra := range [][]string{nil, {"--json"}} {
		out, errOut, err := execCerneSplit(t, append([]string{"note", "show", "N-0001", "--dir", projDir}, extra...)...)
		if err != nil || !strings.Contains(out, "the note body") {
			t.Fatalf("%v: %v\n%s", extra, err, out)
		}
		if strings.Contains(out, "feedback") {
			t.Errorf("%v: feedback in the output:\n%s", extra, out)
		}
		if strings.Count(errOut, "warning: note feedback") != 1 {
			t.Errorf("%v: want one warning line on stderr, got %q", extra, errOut)
		}
		if extra != nil && !json.Valid([]byte(out)) {
			t.Errorf("stdout is not JSON:\n%s", out)
		}
	}
}

// F-0710 crit. 2: the real order of feature start in a session still bound to
// another card — the notes are logged first, the hook binds after.
func TestNoteFeedbackStartNotesGoToTheStartedCard(t *testing.T) {
	const sess = "sess-switch"
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CERNE_SESSION", sess)
	id := approvedWithPlan(t, projDir, repoDir)
	seedInformingNotes(t, repoDir, id, 1)
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0009", Title: "Card A", State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	cache := filepath.Dir(repoDir)
	if err := cost.AppendBind(cache, cost.Bind{Session: sess, Entity: "F-0009", Harness: cost.HarnessClaudeCode, TS: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}

	out := stdoutOf(t, "feature", "start", id, "--dir", projDir)
	bindsTo(t, projDir, repoDir, sess, "cerne feature start "+id, out, id)

	if shown, err := app.ShownNotes(cache, repoDir, "F-0009"); err != nil || len(shown) != 0 {
		t.Errorf("the card the session left got the start's notes: %+v, %v", shown, err)
	}
	writeDoc(t, repoDir, id, "result.md", realDoc(id, "Result."))
	commitBackend(t, repoDir)
	out, err := execCerne(t, "feature", "complete", id, "--dir", projDir)
	if err != nil || !strings.Contains(out, fmt.Sprintf(notesQuestion, id)+"\n  N-0001  ") {
		t.Fatalf("the started card was not asked about its note: %v\n%s", err, out)
	}
}
