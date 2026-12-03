package lint

import (
	"testing"
	"time"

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
		if got := IsLearningNote(n, tt.at, tt.result); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}
