package app

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func (k knowledgeBase) noteText(id, text string) {
	k.t.Helper()
	path := filepath.Join(k.repo, "content", "notes", id+".md")
	k.ok(os.MkdirAll(filepath.Dir(path), 0o755))
	k.ok(os.WriteFile(path, []byte("---\ncerne_id: "+id+"\n---\n"+text+"\n"), 0o644))
}

// weeksText is one line per week: start, active, in, out, chars.
func weeksText(h *NotesHistory) []string {
	if h == nil {
		return nil
	}
	var out []string
	for _, w := range h.Weeks {
		chars := "?"
		if w.Chars != nil {
			chars = strconv.Itoa(*w.Chars)
		}
		out = append(out, fmt.Sprintf("%s %d +%d -%d %s", w.Start, w.Active, w.In, w.Out, chars))
	}
	return out
}

// twoWeeksOfNotes: entries and exits on the turn of a week, a note with no
// event, and a merge.
func twoWeeksOfNotes(t *testing.T) knowledgeBase {
	k := newKnowledgeBase(t)
	k.note("N-0001", dashAt(4, 20, 0), domain.NoteActive, false)
	k.noteText("N-0001", "ação!") // 5 characters, 7 bytes
	k.note("N-0002", dashAt(4, 21, 12), domain.NoteSuperseded, false)
	k.noteText("N-0002", "abc")
	dashEvent(t, k.repo, "N-0002", "note.superseded", dashAt(4, 27, 0)) // the week that starts then
	// no event: its own dates say when
	k.ok(store.SaveNote(k.repo, store.Note{ID: "N-0003", State: domain.NoteSuperseded, SupersededBy: "N-0004", CreatedAt: dashAt(4, 28, 9), UpdatedAt: dashAt(5, 5, 9)}))
	k.noteText("N-0003", "ab")
	k.note("N-0004", dashAt(5, 5, 9), domain.NoteActive, false)
	k.noteText("N-0004", "abcdefg")
	k.ok(store.AppendErrata(k.repo, "N-0004", "x", "", dashAt(5, 5, 10)))
	return k
}

// F-0737 crit. 1, 2, 10: rebuilt from what the backend holds now, with no git
// history (this one has none).
func TestNotesHistory_ActiveNotesAndTheirTextWeekByWeek(t *testing.T) {
	k := twoWeeksOfNotes(t)
	n4, err := dreamNoteText(k.repo, "N-0004")
	k.ok(err)
	got := weeksText(k.report(28).NotesHistory)
	want := []string{
		"2026-04-20 2 +2 -0 8",
		"2026-04-27 2 +1 -1 7",
		fmt.Sprintf("2026-05-04 2 +1 -1 %d", 5+utf8.RuneCountInString(n4)),
	}
	if !slices.Equal(got, want) {
		t.Errorf("weeks = %q, want %q", got, want)
	}
}

// F-0737 crit. 1, 6: the weeks follow the period, at least eight, from the
// first note on; under two weeks of notes there is no block. A project with the
// card flow has it too.
func TestNotesHistory_WeeksOfThePeriod(t *testing.T) {
	k := newKnowledgeBase(t)
	if h := k.report(7).NotesHistory; h != nil {
		t.Errorf("no note: %+v", h)
	}
	k.note("N-0001", dashAt(5, 5, 9), domain.NoteActive, false)
	if h := k.report(7).NotesHistory; h != nil {
		t.Errorf("one week of notes: %+v", h)
	}
	k.note("N-0002", dashAt(1, 7, 9).AddDate(-1, 0, 0), domain.NoteActive, false)
	for days, want := range map[int]int{7: 8, 28: 8, 90: 26} {
		h := k.report(days).NotesHistory
		if h == nil || len(h.Weeks) != want || h.Weeks[want-1].Start != "2026-05-04" {
			t.Errorf("%d days: %+v", days, h)
		}
	}
	rep, err := Dashboard(k.repo, t.TempDir(), dashNow, 28)
	k.ok(err)
	if rep.Cards == nil || rep.NotesHistory == nil || len(rep.NotesHistory.Weeks) != 8 {
		t.Errorf("with the flow: cards %v, history %+v", rep.Cards != nil, rep.NotesHistory)
	}
}

// F-0737 crit. 2: a text that does not open leaves its weeks unsized, never
// smaller.
func TestNotesHistory_UnreadableTextLeavesItsWeeksUnsized(t *testing.T) {
	k := twoWeeksOfNotes(t)
	path := filepath.Join(k.repo, "content", "notes", "N-0002.md")
	k.ok(os.Remove(path))
	k.ok(os.Mkdir(path, 0o755))
	h := k.report(28).NotesHistory
	if h == nil || h.Weeks[0].Chars != nil || h.Weeks[1].Chars == nil || *h.Weeks[1].Chars != 7 {
		t.Errorf("weeks = %q", weeksText(h))
	}
}

// marksText is one line per mark of the weeks that have any.
func marksText(h *NotesHistory) []string {
	var out []string
	if h == nil {
		return nil
	}
	for _, w := range h.Weeks {
		for _, m := range w.Marks {
			out = append(out, fmt.Sprintf("%s %s %s pass=%v %d", w.Start, m.At.Format("01-02"), m.Kind, m.Pass, m.Accepted))
		}
	}
	return out
}

// F-0737 crit. 3: each week with a pass or an accept says the date, the type
// and how many were accepted; an accept of another week shows in both.
func TestNotesHistory_MarksThePassesAndTheAccepts(t *testing.T) {
	k := newKnowledgeBase(t)
	k.note("N-0001", dashAt(3, 2, 12), domain.NoteActive, false)
	collected := func(at time.Time, typ string) {
		k.ok(store.AppendEvent(k.repo, dreamEv(at, "dream", typ, map[string]string{"created_at": at.Format(time.RFC3339Nano)})))
	}
	sessions, notes := dashAt(4, 21, 9), dashAt(5, 5, 9)
	collected(sessions, "dream.ingested")
	collected(notes, "dream.notes_ingested")
	collected(sessions.Add(time.Hour), "dream.lessons_ingested") // F-0752: a lessons page changes no note
	page := store.DreamProposal{N: 7, Kind: "lessons", Target: "hooks", Status: store.DreamAccepted, CreatedAt: sessions.Add(time.Hour), DecidedAt: dashAt(5, 6, 9)}
	proposal := func(n int, from, status string, created, decided time.Time) store.DreamProposal {
		return store.DreamProposal{N: n, Kind: "new", From: from, Status: status, CreatedAt: created, DecidedAt: decided}
	}
	k.ok(store.SaveDreamProposals(k.repo, []store.DreamProposal{
		proposal(1, "", store.DreamAccepted, sessions, dashAt(4, 22, 9)),
		proposal(2, "", store.DreamAccepted, sessions, dashAt(4, 28, 9)),
		proposal(3, "", store.DreamAccepted, sessions, dashAt(4, 29, 9)),
		proposal(4, "", store.DreamRejected, sessions, dashAt(4, 29, 9)),
		proposal(5, store.DreamFromNotes, store.DreamAccepted, notes, dashAt(5, 5, 10)),
		proposal(6, store.DreamFromNotes, store.DreamOpen, notes, time.Time{}),
		page,
	}))
	want := []string{
		"2026-04-20 04-21 sessions pass=true 3",  // all it had accepted
		"2026-04-27 04-28 sessions pass=false 2", // decided the week after
		"2026-05-04 05-05 notes pass=true 1",
	}
	if got := marksText(k.report(28).NotesHistory); !slices.Equal(got, want) {
		t.Errorf("marks = %q, want %q", got, want)
	}
}

// F-0737 crit. 4, 5: the standing answer of each card, in its week; a week
// with none is null, and the history says when the answers began.
func TestNotesHistory_CardAnswersByWeek(t *testing.T) {
	k := newKnowledgeBase(t)
	k.note("N-0001", dashAt(3, 2, 12), domain.NoteActive, false)
	if h := k.report(28).NotesHistory; h.AnswersSince != "" || h.Weeks[7].Answers != nil {
		t.Errorf("no answer yet: since %q, last %+v", h.AnswersSince, h.Weeks[7].Answers)
	}
	answer := func(card string, at time.Time, helped, noise string) {
		k.ok(store.AppendEvent(k.repo, dreamEv(at, card, "feature.note_feedback", map[string]string{"helped": helped, "noise": noise})))
	}
	answer("F-0001", dashAt(4, 7, 9), "N-0001", "") // replaced below
	answer("F-0001", dashAt(4, 21, 9), "N-0001,N-0002", "")
	answer("F-0002", dashAt(4, 22, 9), "N-0001", "N-0002")
	answer("F-0003", dashAt(4, 22, 10), "", "")
	answer("F-0004", dashAt(5, 5, 9), "", "N-0001")
	h := k.report(28).NotesHistory
	if h.AnswersSince != "2026-04-06" {
		t.Errorf("since = %q", h.AnswersSince)
	}
	got := map[string]NotesAnswers{}
	for _, w := range h.Weeks {
		if w.Answers != nil {
			got[w.Start] = *w.Answers
		}
	}
	want := map[string]NotesAnswers{
		"2026-04-20": {Cards: 3, Helped: 2, Noise: 1, HelpedNotes: 3, NoiseNotes: 1},
		"2026-05-04": {Cards: 1, Noise: 1, NoiseNotes: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answers = %+v, want %+v", got, want)
	}
}

// F-0737 crit. 2: an erratum counts from its own date on; the running week is
// the note as it reads today.
func TestNotesHistory_ErrataCountFromTheirDate(t *testing.T) {
	k := newKnowledgeBase(t)
	k.note("N-0001", dashAt(4, 20, 9), domain.NoteActive, false)
	k.noteText("N-0001", "abc")
	k.ok(store.AppendErrata(k.repo, "N-0001", "first", "agent:a", dashAt(4, 26, 9))) // the Sunday that ends the first week
	k.ok(store.AppendErrata(k.repo, "N-0001", "second", "agent:a", dashAt(5, 4, 9)))
	today, err := dreamNoteText(k.repo, "N-0001")
	k.ok(err)
	all := utf8.RuneCountInString(today)
	first := utf8.RuneCountInString(today[:strings.LastIndex(today, "## errata")]) - 2 // the blank line between entries
	want := []string{
		fmt.Sprintf("2026-04-20 1 +1 -0 %d", first),
		fmt.Sprintf("2026-04-27 1 +0 -0 %d", first),
		fmt.Sprintf("2026-05-04 1 +0 -0 %d", all),
	}
	if got := weeksText(k.report(28).NotesHistory); !slices.Equal(got, want) {
		t.Errorf("weeks = %q, want %q", got, want)
	}
}

// F-0737 crit. 2: a note whose text is gone is not one of 0 characters.
func TestNotesHistory_MissingTextLeavesItsWeeksUnsized(t *testing.T) {
	k := twoWeeksOfNotes(t)
	k.ok(os.Remove(filepath.Join(k.repo, "content", "notes", "N-0002.md")))
	h := k.report(28).NotesHistory
	if h == nil || h.Weeks[0].Chars != nil || h.Weeks[1].Chars == nil {
		t.Errorf("weeks = %q", weeksText(h))
	}
}

// F-0737 crit. 1: a note or a queue that does not read leaves this block out;
// the rest of the dashboard answers.
func TestNotesHistory_UnreadableSourceLeavesOnlyTheBlockOut(t *testing.T) {
	for _, broken := range []string{"dream/proposals.json", "entities/notes/N-0001.json"} {
		k := twoWeeksOfNotes(t)
		path := filepath.Join(k.repo, filepath.FromSlash(broken))
		k.ok(os.MkdirAll(filepath.Dir(path), 0o755))
		k.ok(os.WriteFile(path, []byte("{corrupt"), 0o644))
		rep, err := Dashboard(k.repo, t.TempDir(), dashNow, 28) // the card flow on
		if err != nil || rep.Cards == nil || rep.NotesHistory != nil {
			t.Errorf("%s: err %v, history %+v", broken, err, rep.NotesHistory)
		}
	}
}

// noteAnswer is one card saying which of its notes helped and which were noise.
func (k knowledgeBase) noteAnswer(card string, at time.Time, helped, noise string) {
	k.t.Helper()
	k.ok(store.AppendEvent(k.repo, dreamEv(at, card, "feature.note_feedback", map[string]string{"helped": helped, "noise": noise})))
}

// F-0817 crit. 2, 3: the week totals count each note once a card, from the
// card's newest answer, and leave the linked base's out.
func TestNotesHistory_NoteTotalsByWeek(t *testing.T) {
	k := newKnowledgeBase(t)
	k.note("N-0001", dashAt(3, 2, 12), domain.NoteActive, false)
	k.noteAnswer("F-0001", dashAt(4, 21, 9), "N-0001,N-0002,N-0003", "") // replaced
	k.noteAnswer("F-0001", dashAt(4, 21, 10), "N-0001,N-0001,hub:N-0009", "N-0002,N-0002")
	k.noteAnswer("F-0002", dashAt(4, 22, 9), "N-0001", "hub:N-0009")
	k.noteAnswer("F-0003", dashAt(4, 22, 10), "", "")
	k.noteAnswer("F-0004", dashAt(4, 22, 11), "hub:N-0009", "") // not in the series
	var got []NotesAnswers
	for _, w := range k.report(28).NotesHistory.Weeks {
		if w.Answers != nil {
			got = append(got, *w.Answers)
		}
	}
	want := []NotesAnswers{{Cards: 3, Helped: 2, Noise: 1, HelpedNotes: 2, NoiseNotes: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answers = %+v, want %+v", got, want)
	}
}

// rankText is one line per ranked note: id, title, cards helped, cards noise.
func rankText(list []NoteRank) []string {
	var out []string
	for _, r := range list {
		out = append(out, fmt.Sprintf("%s %s %d %d", r.ID, r.Title, r.Helped, r.Noise))
	}
	return out
}

// F-0817 crit. 4, 5, 6: the notes to look at are those of the report's period,
// not of the weeks drawn: active, on two cards or more, noise only when it was
// noise more than help; both sides count; ties by the other count, then id.
func TestNotesHistory_NotesToLookAt(t *testing.T) {
	k := newKnowledgeBase(t)
	for _, i := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 11, 12} {
		k.note(fmt.Sprintf("N-%04d", i), dashAt(3, 2, 12), domain.NoteActive, false)
	}
	k.note("N-0010", dashAt(3, 2, 12), domain.NoteSuperseded, false)
	// inside the chart, before the 28 days of the period
	k.noteAnswer("F-0009", dashAt(4, 1, 9), "N-0009", "N-0009")
	k.noteAnswer("F-0008", dashAt(4, 1, 9), "N-0009", "N-0009")
	k.noteAnswer("F-0001", dashAt(4, 9, 0), "N-0001,N-0002,N-0003,N-0004,N-0010", "N-0005,N-0006,N-0007,N-0010,hub:N-0001")
	k.noteAnswer("F-0002", dashAt(5, 5, 9), "N-0001,N-0002,N-0003,N-0004,N-0005,N-0008,N-0010", "N-0001,N-0005,N-0005,N-0006,N-0007,N-0010")
	k.noteAnswer("F-0003", dashAt(5, 6, 23), "N-0002,N-0004", "N-0007") // today counts
	// noise on two cards, but helped as much or more: N-0011 (3, 2), N-0012 (2, 2)
	k.noteAnswer("F-0004", dashAt(5, 5, 9), "N-0011,N-0012", "N-0011,N-0012")
	k.noteAnswer("F-0005", dashAt(5, 5, 9), "N-0011,N-0012", "N-0011,N-0012")
	k.noteAnswer("F-0006", dashAt(5, 5, 9), "N-0011", "")
	h := k.report(28).NotesHistory
	// N-0005 helped on one card alone; N-0002 and N-0004 tie, so the id orders
	// them; N-0012 is the sixth.
	wantHelped := []string{"N-0002 Note N-0002 3 0", "N-0004 Note N-0004 3 0", "N-0011 Note N-0011 3 2", "N-0003 Note N-0003 2 0", "N-0001 Note N-0001 2 1"}
	if got := rankText(h.TopHelped); !slices.Equal(got, wantHelped) {
		t.Errorf("helped = %q, want %q", got, wantHelped)
	}
	wantNoise := []string{"N-0007 Note N-0007 0 3", "N-0006 Note N-0006 0 2", "N-0005 Note N-0005 1 2"}
	if got := rankText(h.TopNoise); !slices.Equal(got, wantNoise) {
		t.Errorf("noise = %q, want %q", got, wantNoise)
	}
}

// F-0817 crit. 5, 6: five at most; with none that meets the rule, none.
func TestNotesHistory_NotesToLookAtStopAtFive(t *testing.T) {
	k := newKnowledgeBase(t)
	var ids []string
	for i := 1; i <= 7; i++ {
		id := fmt.Sprintf("N-%04d", i)
		ids = append(ids, id)
		k.note(id, dashAt(3, 2, 12), domain.NoteActive, false)
	}
	k.noteAnswer("F-0001", dashAt(5, 5, 9), strings.Join(ids, ","), "")
	k.noteAnswer("F-0002", dashAt(5, 5, 10), strings.Join(ids, ","), "")
	h := k.report(28).NotesHistory
	if len(h.TopHelped) != 5 || h.TopHelped[4].ID != "N-0005" || h.TopNoise == nil || len(h.TopNoise) != 0 {
		t.Errorf("helped = %q, noise = %#v", rankText(h.TopHelped), h.TopNoise)
	}
}
