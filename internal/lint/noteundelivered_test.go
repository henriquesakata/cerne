package lint

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var nuNow = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

func nuNote(id string, ageDays int) store.Note {
	return store.Note{ID: id, State: domain.NoteActive, CreatedAt: nuNow.AddDate(0, 0, -ageDays)}
}

// F-0573 crit. 1
func TestNoteUndeliveredNamesTheNoteWithTheFourFixes(t *testing.T) {
	notes := []store.Note{
		nuNote("N-0001", 40), // never delivered
		nuNote("N-0002", 40), // delivered 5 days ago
		nuNote("N-0003", 40), // delivered 31 days ago: outside the window
		nuNote("N-0004", 29), // too young
		{ID: "N-0005", State: domain.NoteSuperseded, CreatedAt: nuNow.AddDate(0, 0, -90)}, // not active
	}
	last := map[string]time.Time{"N-0002": nuNow.AddDate(0, 0, -5), "N-0003": nuNow.AddDate(0, 0, -31)}
	since := nuNow.AddDate(0, 0, -60)
	got := NoteUndeliveredFindings(notes, last, since, nuNow)
	if len(got) != 1 || got[0].Rule != RuleNoteUndelivered || !Advisory(got[0].Rule) {
		t.Fatalf("findings = %+v, want one advisory %s", got, RuleNoteUndelivered)
	}
	for _, want := range []string{"N-0001", "N-0003", "cerne note gist", "cerne note when", "cerne note link", "cerne note retire"} {
		if !strings.Contains(got[0].Detail, want) {
			t.Errorf("detail %q lacks %q", got[0].Detail, want)
		}
	}
	for _, not := range []string{"N-0002", "N-0004", "N-0005"} {
		if strings.Contains(got[0].Detail, not) {
			t.Errorf("detail names %s", not)
		}
	}
	if !slices.Contains(RuleOrder, RuleNoteUndelivered) {
		t.Fatal("rule missing from RuleOrder")
	}
	if _, ok := ruleRank[RuleNoteUndelivered]; !ok {
		t.Fatal("rule missing from ruleRank")
	}
}

// F-0573 crit. 2
func TestNoteUndeliveredIsQuietWhileTheLogIsYoung(t *testing.T) {
	notes := []store.Note{nuNote("N-0001", 90)}
	got := NoteUndeliveredFindings(notes, nil, nuNow.AddDate(0, 0, -10), nuNow)
	if len(got) != 1 || strings.Contains(got[0].Detail, "N-0001") || !strings.Contains(got[0].Detail, "in 21 days") {
		t.Fatalf("young log: %+v", got)
	}
	if ids := UndeliveredNotes(notes, nil, nuNow.AddDate(0, 0, -10), nuNow); len(ids) != 0 {
		t.Fatalf("young log lists %v", ids)
	}
	if got := NoteUndeliveredFindings(notes, nil, time.Time{}, nuNow); len(got) != 0 {
		t.Fatalf("no log at all: %+v", got)
	}
}

// F-0573 crit. 3
func TestNoteUndeliveredLeavesDurableNotesOut(t *testing.T) {
	n := nuNote("N-0001", 90)
	n.Durable = true
	if got := NoteUndeliveredFindings([]store.Note{n}, nil, nuNow.AddDate(0, 0, -60), nuNow); len(got) != 0 {
		t.Fatalf("durable note flagged: %+v", got)
	}
}

// F-0573 crit. 5
func TestNoteUndeliveredChangesNothing(t *testing.T) {
	notes := []store.Note{nuNote("N-0001", 90)}
	before := notes[0]
	_ = NoteUndeliveredFindings(notes, nil, nuNow.AddDate(0, 0, -60), nuNow)
	if notes[0].State != before.State || !notes[0].UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatal("the rule changed the note")
	}
}
