package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// noisyNotes makes two cards call each of ids noise.
func noisyNotes(t *testing.T, projDir, repoDir string, ids ...string) {
	t.Helper()
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		for i, id := range ids {
			for c := range 2 {
				ev := domain.NewEvent(fmt.Sprintf("F-%d%03d", c+1, i), "feature.note_feedback", map[string]string{"noise": id, "contexts": `{"` + id + `":["bash"]}`}, "human")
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
}

func pendingFile(projDir, name string) string {
	return filepath.Join(projDir, ".docs", "dream", ".pending", name)
}

func writePending(t *testing.T, projDir, name, body string) {
	t.Helper()
	if err := os.WriteFile(pendingFile(projDir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F-0801 crit. 1, 5: with no note waiting the command says so, writes no
// request and opens no work; --due is of the pass over the notes.
func TestDreamNotesDue_NothingWaits(t *testing.T) {
	projDir, repoDir, _ := dreamWorkProject(t, "Alpha body.")
	out := dreamRun1(t, projDir, "--notes", "--due")
	if !strings.Contains(out, "No note waits") {
		t.Errorf("output:\n%s", out)
	}
	if _, err := os.Stat(pendingFile(projDir, "due-1.md")); err == nil {
		t.Error("a request was written")
	}
	if works := allWorks(t, repoDir); len(works) != 0 {
		t.Errorf("works = %+v", works)
	}
	if _, err := execCerne(t, "dream", "--due", "--dir", projDir); err == nil || !strings.Contains(err.Error(), "cerne dream --notes --due") {
		t.Errorf("--due alone: %v; want the command that works", err)
	}
}

// F-0801 crit. 4, 11: a short pass in the middle of a whole one leaves its
// request, its answers and its work alone, and the other way round.
func TestDreamNotesDue_InTheMiddleOfAWholePass(t *testing.T) {
	projDir, repoDir, cacheDir := dreamWorkProject(t, strings.Repeat("a ", 40_000), strings.Repeat("b ", 40_000), "Charlie body.")
	dreamRun1(t, projDir, "--notes")
	whole := allWorks(t, repoDir)[0].ID
	writeDreamNotesAnswer(t, projDir, "1", "[]")
	dreamRun1(t, projDir, "--notes", "--ingest")
	noisyNotes(t, projDir, repoDir, "N-0003") // answers the whole pass did not see

	out := dreamRun1(t, projDir, "--notes", "--due")
	if !strings.Contains(out, "1 note(s)") || !strings.Contains(out, "due-1.md") || !strings.Contains(out, "cerne dream --notes --due --ingest") {
		t.Errorf("output:\n%s", out)
	}
	works := allWorks(t, repoDir)
	if len(works) != 2 {
		t.Fatalf("works = %+v; want one per pass", works)
	}
	short := works[1].ID
	if short == whole {
		short = works[0].ID
	}
	if err := app.BindSession(cacheDir, dreamSess, short); err != nil {
		t.Fatal(err)
	}
	writePending(t, projDir, "due-1.json", `[{"kind":"trigger","target":"N-0003","when":["edit:a.go"],"gist":"g","reason":"r"}]`)
	for _, f := range []string{"notes-1.md", "notes-1.json", "notes-2.md", "notes-pass.json"} {
		if _, err := os.Stat(pendingFile(projDir, f)); err != nil {
			t.Errorf("the short pass took %s: %v", f, err)
		}
	}
	out = dreamRun1(t, projDir, "--notes", "--due", "--ingest")
	if !strings.Contains(out, "Queued 1 proposal(s) from 1 received") {
		t.Errorf("ingest:\n%s", out)
	}
	state := func(id string) domain.WorkState {
		w, err := store.LoadWork(repoDir, id)
		if err != nil {
			t.Fatal(err)
		}
		return w.State
	}
	if state(whole) != domain.WorkActive || state(short) != domain.WorkDone {
		t.Errorf("whole %s, short %s; want only the short one closed", state(whole), state(short))
	}

	writeDreamNotesAnswer(t, projDir, "2", "[]")
	if out := dreamRun1(t, projDir, "--notes", "--ingest"); !strings.Contains(out, "over 2 of 2 part(s)") {
		t.Errorf("ingest of the whole pass:\n%s", out)
	}
	if state(whole) != domain.WorkDone {
		t.Error("the whole pass did not close its work")
	}
	dreamRun1(t, projDir, "--notes")
	for _, f := range []string{"due-1.md", "due-1.json", "due-pass.json"} {
		if _, err := os.Stat(pendingFile(projDir, f)); err != nil {
			t.Errorf("the whole pass took %s: %v", f, err)
		}
	}
}

// F-0801 crit. 4: past 15 notes the command says how many wait for the next pass.
// F-0820 crit. 8
func TestDreamNotesDue_SaysHowManyWaitForTheNextPass(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation")
	var ids []string
	for i := range 17 {
		n, err := app.CreateNote(repoDir, projDir, strings.Repeat(string(rune('a'+i)), 6), "Body.", nil, nil, nil, nil, "", nil, true, false)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
	}
	noisyNotes(t, projDir, repoDir, ids...)
	if out := dreamRun1(t, projDir, "--notes", "--due"); !strings.Contains(out, "15 note(s): 15 with signals from the cards, 0 only for lack of a condition, 2 left for the next pass") {
		t.Errorf("output:\n%s", out)
	}
}

// F-0820 crit. 8: the command says how many notes came by a signal, how many
// only for lack of a condition and how many are left; the ingest names the ones
// the answer said nothing of.
func TestDreamNotesDue_SaysWhyTheyCameAndWhichWentUnanswered(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation")
	var ids []string
	for i := range 16 {
		n, err := app.CreateNote(repoDir, projDir, strings.Repeat(string(rune('a'+i)), 6), "Body.", nil, nil, nil, nil, "", nil, true, false)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
	}
	noisyNotes(t, projDir, repoDir, ids[0], ids[1])
	out := dreamRun1(t, projDir, "--notes", "--due")
	if !strings.Contains(out, "15 note(s): 2 with signals from the cards, 13 only for lack of a condition, 1 left for the next pass") {
		t.Errorf("output:\n%s", out)
	}
	writePending(t, projDir, "due-1.json", `[{"kind":"left_out","target":"`+ids[0]+`","text":"seen","reason":"no moment"},
		{"kind":"left_out","target":"`+ids[1]+`","text":"seen","reason":""}]`)
	out = dreamRun1(t, projDir, "--notes", "--due", "--ingest")
	line := ""
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "No proposal and no reason for") {
			line = l
		}
	}
	if !strings.Contains(line, "14 note(s)") || strings.Contains(line, ids[0]+",") || !strings.Contains(line, ids[1]) {
		t.Errorf("ingest:\n%s", out)
	}
}

// F-0820 crit. 7: the ingest says the word of an about: it left out, and why.
func TestDreamNotesDue_SaysTheAboutItLeftOut(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation")
	if _, err := app.CreateNote(repoDir, projDir, "Alpha", "Alpha body.", nil, nil, nil, nil, "", nil, true, false); err != nil {
		t.Fatal(err)
	}
	dreamRun1(t, projDir, "--notes", "--due")
	writePending(t, projDir, "due-1.json", `[{"kind":"trigger","target":"N-0001","when":["edit:a.go","about:ci"],"gist":"g","reason":"r"}]`)
	out := dreamRun1(t, projDir, "--notes", "--due", "--ingest")
	if !strings.Contains(out, `N-0001: about:ci left out`) || !strings.Contains(out, "letters") || !strings.Contains(out, "Queued 1 proposal(s)") {
		t.Errorf("ingest:\n%s", out)
	}
}

// F-0801 crit. 11: both passes on the work the first one opened: whichever is
// collected first leaves it open, and the other closes it with the cost of both.
func TestDreamNotesDue_OneWorkForBothPasses(t *testing.T) {
	for _, shortFirst := range []bool{true, false} {
		projDir, repoDir, cacheDir := dreamWorkProject(t, "Alpha body.")
		noisyNotes(t, projDir, repoDir, "N-0001")
		dreamRun1(t, projDir, "--notes")
		id := allWorks(t, repoDir)[0].ID
		if err := app.BindSession(cacheDir, dreamSess, id); err != nil {
			t.Fatal(err)
		}
		dreamRun1(t, projDir, "--notes", "--due")
		writeDreamNotesAnswer(t, projDir, "1", "[]")
		writePending(t, projDir, "due-1.json", "[]")
		first, second := []string{"--notes", "--ingest"}, []string{"--notes", "--due", "--ingest"}
		if shortFirst {
			first, second = second, first
		}
		out := dreamRun1(t, projDir, first...)
		if works := allWorks(t, repoDir); len(works) != 1 || works[0].State != domain.WorkActive {
			t.Errorf("shortFirst=%v: works = %+v; want the one work, still active\n%s", shortFirst, works, out)
		}
		out = dreamRun1(t, projDir, second...)
		if w := allWorks(t, repoDir)[0]; w.State != domain.WorkDone || w.Cost == nil {
			t.Errorf("shortFirst=%v: work = %+v; want it done with its cost\n%s", shortFirst, w, out)
		}
	}
}

// F-0801 crit. 13: cerne next says how many wait once they are enough, only
// with the dreaming on and in a mode where the pass runs.
func TestNext_SaysNotesWaitForAReview(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation", "Alpha body.", "Bravo body.", "Charlie body.")
	noisyNotes(t, projDir, repoDir, "N-0001", "N-0002")
	set := func(id, v string) {
		t.Helper()
		if err := project.SetSetting(projDir, id, project.ScopeProject, v); err != nil {
			t.Fatal(err)
		}
	}
	says := func() bool {
		t.Helper()
		out, err := execCerne(t, "next", "--dir", projDir)
		if err != nil {
			t.Fatalf("next: %v\n%s", err, out)
		}
		return strings.Contains(out, "cerne dream --notes --due") && strings.Contains(out, "2 notes")
	}
	for _, step := range []struct {
		id, value string
		want      bool
	}{{"", "", false}, {"dream.notes_due", "2", true}, {"dream.notes_due", "3", false}, {"dream.notes_due", "0", false}, {"dream.notes_due", "1", true},
		{"llm.mode", "byo-key", false}, {"llm.mode", "claude-cli", true}, {"dream.enabled", "false", false}} {
		if step.id != "" {
			set(step.id, step.value)
		}
		if got := says(); got != step.want {
			t.Errorf("after %s = %s: says %v, want %v", step.id, step.value, got, step.want)
		}
	}
}

// F-0820 crit. 10: cerne next has one line for the short pass, with each count
// named, and the lint finding is not said twice in the text; --json keeps it.
func TestNext_OneLineForTheShortPass(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation")
	var ids []string
	create := func() {
		t.Helper()
		n, err := app.CreateNote(repoDir, projDir, strings.Repeat(string(rune('a'+len(ids))), 6), "Body.", nil, nil, nil, nil, "", nil, true, false)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
	}
	for range 9 {
		create()
	}
	next := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append([]string{"next", "--dir", projDir}, args...)...)
		if err != nil {
			t.Fatalf("next: %v\n%s", err, out)
		}
		return out
	}
	set := func(id, v string) {
		t.Helper()
		if err := project.SetSetting(projDir, id, project.ScopeProject, v); err != nil {
			t.Fatal(err)
		}
	}
	check := func(step string, line, finding bool, has ...string) {
		t.Helper()
		out := next()
		if got := strings.Count(out, "cerne dream --notes --due"); line && got != 1 || !line && strings.Contains(out, "dreaming pass") {
			t.Errorf("%s: line %v, %d mentions:\n%s", step, line, got, out)
		}
		// --all lifts the three-line cap of the debts, which the finding competes in.
		if all := next("--all"); strings.Contains(all, "NOTE-UNREACHABLE") != finding {
			t.Errorf("%s: finding in text, want %v:\n%s", step, finding, all)
		}
		for _, w := range has {
			if !strings.Contains(out, w) {
				t.Errorf("%s: lacks %q:\n%s", step, w, out)
			}
		}
		if strings.Contains(out, "reads only those notes") {
			t.Errorf("%s: still says it reads only those", step)
		}
	}
	check("9 in the queue", false, false) // the line of one note is the curator's
	create()
	check("10 in the queue", true, false, "10 notes with no condition yet")
	noisyNotes(t, projDir, repoDir, ids[0], ids[1], ids[2], ids[3], ids[4])
	check("both", true, false, "5 notes the cards showed in the wrong place", "10 notes with no condition yet")
	if out := next("--json"); !strings.Contains(out, "note-unreachable") {
		t.Errorf("--json lost the finding:\n%s", out)
	}
	set("dream.notes_due", "0")
	check("key 0", false, true)
	set("dream.notes_due", "5")
	set("dream.enabled", "false")
	check("dreaming off", false, true)
	set("dream.enabled", "true")
	set("llm.mode", "byo-key")
	check("mode without the pass", false, true)
	if n, err := app.NotesDue(repoDir); err != nil || n != 5 {
		t.Errorf("NotesDue = %d, %v: the key and the screen count the signals alone", n, err)
	}
}
