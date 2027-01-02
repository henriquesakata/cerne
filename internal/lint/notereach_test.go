package lint

import (
	"fmt"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// E-0005 verification 10, the note part (criterion 14): the active notes with
// neither a trigger nor a link are ONE advisory line with the count and the
// two commands that reach them; a note with either, or a superseded one, is
// not counted, and none of them is no finding at all.
func TestNoteReachFindings(t *testing.T) {
	notes := []store.Note{
		{ID: "N-0001", State: domain.NoteActive, When: []string{"edit:internal/x.go"}},
		{ID: "N-0002", State: domain.NoteActive, Informs: []string{"F-0001"}},
		{ID: "N-0003", State: domain.NoteActive},
		{ID: "N-0004", State: domain.NoteActive},
		{ID: "N-0005", State: domain.NoteSuperseded},
	}
	got := noteReachFindings(notes, nil, nil)
	if len(got) != 1 || got[0].Rule != RuleNoteUnreachable || !Advisory(got[0].Rule) {
		t.Fatalf("findings = %+v, want one advisory %s", got, RuleNoteUnreachable)
	}
	for _, want := range []string{"2 active notes have no trigger and no link", "N-0003, N-0004", "cerne note when", "cerne note link"} {
		if !strings.Contains(got[0].Detail, want) {
			t.Errorf("detail %q lacks %q", got[0].Detail, want)
		}
	}
	if got := noteReachFindings(notes[:2], nil, nil); len(got) != 0 {
		t.Fatalf("every note reachable: %+v", got)
	}
}

// reachNotes is bare active notes with no condition, linked ones of them linked
// to a card, and timed ones with a condition.
func reachNotes(bare, linked, timed int) []store.Note {
	var notes []store.Note
	for i := range bare + timed {
		n := store.Note{ID: fmt.Sprintf("N-%04d", i+1), State: domain.NoteActive}
		if i < linked {
			n.Informs = []string{"F-0001"}
		}
		if i >= bare {
			n.When = []string{"edit:internal/x.go"}
		}
		notes = append(notes, n)
	}
	return notes
}

// F-0783 crit. 1, 2, 4: 10 or more active notes without a condition are one
// line with both numbers, the pass and who accepts; a link does not take a note
// out of the count, and a retired note is in neither number.
// F-0820 crit. 9
func TestNoteReachFindingsManyWithoutCondition(t *testing.T) {
	line := func(bare, active int) string {
		return fmt.Sprintf("%d of %d active notes have no condition, so no edit or command shows them: run 'cerne dream --notes --due' — "+
			"each pass takes 15 and proposes a condition for them, and a person accepts them by group", bare, active)
	}
	retired := []store.Note{
		{ID: "N-0901", State: domain.NoteSuperseded},
		{ID: "N-0902", State: domain.NoteSuperseded, When: []string{"always"}},
	}
	for name, c := range map[string]struct {
		notes []store.Note
		want  string
	}{
		"12 of 20, five linked": {reachNotes(12, 5, 8), line(12, 20)},
		"exactly 10":            {reachNotes(10, 0, 0), line(10, 10)},
		"10 all linked":         {reachNotes(10, 10, 1), line(10, 11)},
		"retired left out":      {append(reachNotes(10, 0, 2), retired...), line(10, 12)},
	} {
		got := noteReachFindings(c.notes, nil, nil)
		want := Finding{Rule: RuleNoteUnreachable, Fix: NoteReachPass, Detail: c.want}
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}

// F-0783 crit. 5: below 10 the line is the one of before, byte for byte.
func TestNoteReachFindingsFewWithoutCondition(t *testing.T) {
	want := Finding{Rule: RuleNoteUnreachable, Fix: "cerne note link <id> --informs <F-…>", Detail: "4 active notes have no trigger and no link, " +
		"so they reach an agent only through a shared component, a file both cite or a search: N-0006, N-0007, N-0008, N-0009 — give one a trigger " +
		"('cerne note when <id> edit:<path>|bash:<words>') or link it to the work it informs ('cerne note link <id> --informs <F-…>')"}
	// 9 without a condition, five of them linked: the four others are counted.
	if got := noteReachFindings(reachNotes(9, 5, 3), nil, nil); len(got) != 1 || got[0] != want {
		t.Fatalf("%+v, want %+v", got, want)
	}
	if got := noteReachFindings(reachNotes(9, 9, 0), nil, nil); len(got) != 0 {
		t.Fatalf("9 all linked: %+v", got)
	}
}

// F-0816 crit. 8: about: restricts and brings nothing.
func TestNoteReachCountsAboutAloneAsNoCondition(t *testing.T) {
	notes := []store.Note{{ID: "N-0001", State: domain.NoteActive, When: []string{"about:jira"}}}
	if got := noteReachFindings(notes, nil, nil); len(got) != 1 {
		t.Fatalf("findings = %v", got)
	}
}

// F-0820 crit. 9: the line counts the queue, so a note a pass answered and one
// with an open proposal are out of it, with 9 and with 10 left.
func TestNoteReachFindingsCountsTheQueue(t *testing.T) {
	answered := []domain.Event{{Type: "dream.notes_ingested", Payload: map[string]string{"notes_read": "N-0001,N-0002"}}}
	open := []store.DreamProposal{{Target: "N-0003", Status: store.DreamOpen}}
	got := noteReachFindings(reachNotes(13, 0, 2), open, answered)
	if len(got) != 1 || got[0].Fix != NoteReachPass || !strings.HasPrefix(got[0].Detail, "10 of 15 active notes") {
		t.Fatalf("10 in the queue: %+v", got)
	}
	got = noteReachFindings(reachNotes(12, 0, 2), open, answered)
	if len(got) != 1 || got[0].Fix == NoteReachPass || !strings.Contains(got[0].Detail, "9 active notes have no trigger") || strings.Contains(got[0].Detail, "N-0001") {
		t.Fatalf("9 in the queue: %+v", got)
	}
}
