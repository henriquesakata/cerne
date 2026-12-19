package lint

import (
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func TestIsLearningNote(t *testing.T) {
	done := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	before, after := done.Add(-time.Hour), done.Add(time.Hour)
	res := func(heading, body string) string {
		return "# R\n\n## Resultado\n\nN-0012 here\n\n## " + heading + "\n\n" + body + "\n"
	}
	tests := []struct {
		name    string
		created time.Time
		at      time.Time
		result  string
		want    bool
	}{
		{"created after completion", after, done, "", true},
		{"before and cited", before, done, res("Aprendizados e desvios", "- N-0012 explains it"), true},
		{"cited outside the learnings section", before, done, res("Débitos e follow-ups", "- N-0012"), false},
		{"before and not cited", before, done, res("Aprendizados e desvios", "- nothing"), false},
		{"no completion event, not cited", after, time.Time{}, res("Aprendizados e desvios", "- nothing"), false},
		{"no completion event, cited", before, time.Time{}, res("Aprendizados e desvios", "- see N-0012"), true},
		{"id is a prefix of another id", before, done, res("Aprendizados e desvios", "- N-00123 only"), false},
		{"english result", before, done, res("Learnings and deviations", "- N-0012"), true},
	}
	for _, tt := range tests {
		n := store.Note{ID: "N-0012", CreatedAt: tt.created}
		if got := IsLearningNote(n, tt.at, tt.result, time.Time{}); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

// F-0656 crit. 1, 2: an errata of the note, or a link of it to the feature, is a touch.
func TestNoteTouches(t *testing.T) {
	at := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	ev := func(id, typ string, h int, informs string) domain.Event {
		e := domain.NewEvent(id, typ, map[string]string{"informs": informs}, "t")
		e.At = at.Add(time.Duration(h) * time.Hour)
		return e
	}
	touches := NoteTouches([]domain.Event{
		ev("N-0001", "errata.added", 1, ""),
		ev("N-0001", "errata.added", 3, ""),
		ev("N-0001", "note.linked", 2, "F-0001,f-0002"),
		ev("N-0001", "note.linked", 5, "F-0003"),
		ev("N-0002", "errata.added", 9, ""),
		ev("N-0001", "note.unlinked", 8, "F-0001"),
	})
	for _, tt := range []struct {
		note, feat string
		hours      int
	}{
		{"N-0001", "F-0001", 3}, // latest errata beats the older link
		{"N-0001", "F-0002", 3}, // canonical id in the link; the errata still counts
		{"N-0001", "F-0003", 5}, // a later link to this card
		{"N-0002", "F-0001", 9},
		{"N-0009", "F-0001", 0},
	} {
		want := time.Time{}
		if tt.hours > 0 {
			want = at.Add(time.Duration(tt.hours) * time.Hour)
		}
		if got := touches(tt.note, tt.feat); !got.Equal(want) {
			t.Errorf("%s/%s: got %v, want %v", tt.note, tt.feat, got, want)
		}
	}
}

// F-0656 crit. 3: IsLearningNote takes a touch after the conclusion, not before.
func TestIsLearningNoteTouched(t *testing.T) {
	done := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	n := store.Note{ID: "N-0012", CreatedAt: done.Add(-time.Hour)}
	if !IsLearningNote(n, done, "", done.Add(time.Minute)) {
		t.Error("touch after the conclusion not counted")
	}
	if IsLearningNote(n, done, "", done.Add(-time.Minute)) {
		t.Error("touch before the conclusion counted")
	}
	if IsLearningNote(n, time.Time{}, "", done) {
		t.Error("touch without a completion event counted")
	}
}
