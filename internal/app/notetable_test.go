package app

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func aNote(comps []string, when ...string) store.Note {
	return store.Note{ID: "N-0001", Title: "T", State: domain.NoteActive, Components: comps, When: when}
}

// F-0819 crit. 1, 4: each row of the table by each way it can match, with the
// case that matches and the one that escapes it by little.
func TestNoteTableRows(t *testing.T) {
	rejected := noteRating{Noise: []string{"F-1", "F-2"}}
	onceNoise := noteRating{Noise: []string{"F-1"}}
	helpedToo := noteRating{Helped: 1, Noise: []string{"F-1", "F-2"}}
	rule := []string{"convention"}
	gloss := []string{"glossary"}
	none := func(store.Note) bool { return false }
	plain := aNote(nil)
	for _, c := range []struct {
		name    string
		t       noteTable
		n       store.Note
		way     NoteWay
		linked  bool
		line    int
		arrives bool
	}{
		{"1 covered", noteTable{covered: map[string]bool{"N-0001": true}}, plain, wayComponent, false, 1, false},
		{"1 covered at an edit", noteTable{covered: map[string]bool{"N-0001": true}}, plain, ByEdit, false, 1, false},
		{"1 covered in the session block", noteTable{covered: map[string]bool{"N-0001": true}}, aNote(nil, "always"), wayBlock, false, 1, false},
		{"2 covered and linked", noteTable{covered: map[string]bool{"N-0001": true}}, plain, wayLink, true, 2, true},
		{"2 linked beats about", noteTable{off: map[string]bool{"N-0001": true}, rated: true}, plain, wayComponent, true, 2, true},
		{"3 always", noteTable{rated: true, ratings: map[string]noteRating{"N-0001": rejected}}, aNote(nil, "always"), wayBlock, false, 3, true},
		{"4 about", noteTable{off: map[string]bool{"N-0001": true}}, plain, wayText, false, 4, false},
		{"4 about at a command", noteTable{off: map[string]bool{"N-0001": true}}, plain, ByCommand, false, 4, false},
		{"5 subject by component", noteTable{}, aNote(nil, "subject"), wayComponent, false, 5, false},
		{"5 subject by text", noteTable{}, aNote(nil, "subject"), wayText, false, 5, false},
		{"5 subject by a cited file arrives", noteTable{}, aNote(nil, "subject"), wayFile, false, 9, true},
		{"5 subject by text under --all", noteTable{all: true}, aNote(nil, "subject"), wayText, false, 9, true},
		{"6 rejected at an edit", noteTable{rated: true, ratings: map[string]noteRating{"N-0001": rejected}}, plain, ByEdit, false, 6, false},
		{"6 rejected at a command", noteTable{rated: true, ratings: map[string]noteRating{"N-0001": rejected}}, plain, ByCommand, false, 6, false},
		{"6 once noise", noteTable{rated: true, ratings: map[string]noteRating{"N-0001": onceNoise}}, plain, ByEdit, false, 6, true},
		{"6 helped once frees it", noteTable{rated: true, ratings: map[string]noteRating{"N-0001": helpedToo}}, plain, ByEdit, false, 6, true},
		{"6 a rule is never held", noteTable{rated: true, ratings: map[string]noteRating{"N-0001": rejected}}, aNote(rule), ByCommand, false, 6, true},
		{"6 glossary is never held", noteTable{rated: true, ratings: map[string]noteRating{"N-0001": rejected}}, aNote(gloss), ByEdit, false, 6, true},
		{"6 answers unread", noteTable{ratings: map[string]noteRating{"N-0001": rejected}}, plain, ByEdit, false, 6, true},
		{"7 rule", noteTable{rated: true, shares: none, ratings: map[string]noteRating{"N-0001": rejected}}, aNote(rule), ByRequest, false, 7, true},
		{"7 a rule of a moment is scored", noteTable{rated: true, shares: none}, aNote(rule, "edit:a/**"), wayComponent, false, 8, false},
		{"8 no word", noteTable{rated: true, shares: none}, plain, wayComponent, false, 8, false},
		{"8 no word by prompt", noteTable{rated: true, shares: none}, plain, ByRequest, false, 8, false},
		{"8 glossary is never held", noteTable{rated: true, shares: none}, aNote(gloss), wayComponent, false, 9, true},
		{"8 answers unread", noteTable{shares: none}, plain, wayComponent, false, 9, true},
		{"9 a word", noteTable{rated: true}, plain, wayComponent, false, 9, true},
	} {
		v := c.t.decide(c.n, c.way, c.linked)
		if v.line != c.line || v.arrives != c.arrives {
			t.Errorf("%s: line %d arrives %v, want %d %v", c.name, v.line, v.arrives, c.line, c.arrives)
		}
	}
}

// F-0819 crit. 1, 5: the average, each adjustment and both sides of 3.5, by the
// table of the spec.
func TestNoteScore(t *testing.T) {
	two := []string{"F-1", "F-2"}
	shares := func(store.Note) bool { return true }
	none := func(store.Note) bool { return false }
	moment := aNote(nil, "bash:git tag")
	plain := aNote(nil)
	for _, c := range []struct {
		name  string
		r     noteRating
		n     store.Note
		way   NoteWay
		share func(store.Note) bool
		want  float64
	}{
		{"nothing, a word", noteRating{}, plain, wayComponent, shares, 4.0},
		{"nothing, no word", noteRating{}, plain, wayComponent, none, 3.5},
		{"one noise counts for nothing", noteRating{Noise: []string{"F-1"}}, plain, wayComponent, none, 3.5},
		{"before its moment", noteRating{}, moment, wayComponent, shares, 3.5},
		{"by a cited file it is not early", noteRating{}, moment, wayFile, shares, 4.0},
		{"three cards never cite it", noteRating{Uncited: 3}, plain, wayComponent, shares, 3.5},
		{"two cards never cite it", noteRating{Uncited: 2}, plain, wayComponent, shares, 4.0},
		{"never cited, but it helped", noteRating{Helped: 1, Uncited: 3}, plain, wayComponent, shares, 4.5},
		{"helped 1", noteRating{Helped: 1}, plain, wayComponent, none, 4.0},
		{"helped 1, before its moment", noteRating{Helped: 1}, moment, wayComponent, none, 3.5},
		{"2 noise", noteRating{Noise: two}, plain, wayComponent, shares, 2.75},
		{"helped 3, 2 noise", noteRating{Helped: 3, Noise: two}, plain, wayComponent, none, 24.0 / 7},
		{"helped 10, 2 noise", noteRating{Helped: 10, Noise: two}, plain, wayComponent, shares, 59.0/14 + 0.5},
		{"a rule", noteRating{}, aNote([]string{"convention"}, "bash:git tag"), wayFile, shares, 4.5},
		{"exactly 3.5 stays out", noteRating{Helped: 5, Noise: []string{"1", "2", "3"}}, plain, wayComponent, none, 3.5},
	} {
		tab := noteTable{rated: true, shares: c.share, ratings: map[string]noteRating{"N-0001": c.r}}
		v := tab.decide(c.n, c.way, false)
		if math.Abs(v.score-c.want) > 1e-9 {
			t.Errorf("%s: score %v, want %v", c.name, v.score, c.want)
		}
		if v.line >= 8 && v.arrives != (v.score > 3.5) {
			t.Errorf("%s: score %v arrives %v", c.name, v.score, v.arrives)
		}
	}
}

// F-0819 crit. 8: the line names ten notes and counts the rest.
func TestLeftOutLineCapsAtTen(t *testing.T) {
	var left []LeftOut
	for i := range 12 {
		left = append(left, LeftOut{ID: fmt.Sprintf("N-%04d", i+1), Title: "T"})
	}
	if got := LeftOutLine(left); !strings.HasSuffix(got, "; N-0010 T and 2 more\n") || strings.Contains(got, "N-0011") {
		t.Errorf("line = %q", got)
	}
	if LeftOutLine(nil) != "" {
		t.Error("a line for none")
	}
}

// F-0819 crit. 10: the score does not decide a glossary term, so its row 9 has
// none and enters no band: unused at exactly 3.5, or called noise twice.
func TestAGlossaryTermRecordsNoScore(t *testing.T) {
	term := aNote([]string{domain.GlossaryComponent})
	term.ID = "N-0001"
	for name, ratings := range map[string]map[string]noteRating{
		"unused, at 3.5": nil,
		"two noise":      {"N-0001": {Noise: []string{"F-1", "F-2"}}},
	} {
		table := noteTable{rated: true, ratings: ratings, shares: func(store.Note) bool { return false }}
		if got := table.decide(term, wayComponent, false).row(); got != (NoteRow{Line: 9}) {
			t.Errorf("%s: row = %+v, want line 9 with no score", name, got)
		}
	}
}
