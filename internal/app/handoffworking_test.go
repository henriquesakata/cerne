package app

import (
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// B-0205: the giver continues while its newest journal entry is later than the
// handoff and less than two hours old.
func TestSessionContinues(t *testing.T) {
	now := time.Date(2099, 3, 1, 12, 0, 0, 0, time.UTC)
	w := store.Work{ID: "W-0001", State: domain.WorkActive}
	h := store.Handoff{FromWork: w.ID, FromSession: "abcdef12-3456", CreatedAt: now.Add(-3 * time.Hour)}
	for _, c := range []struct {
		name string
		ages []time.Duration // of the session's entries
		want bool
	}{
		{"just under two hours", []time.Duration{2*time.Hour - time.Second}, true},
		{"two hours", []time.Duration{2 * time.Hour}, false},
		{"the newest counts", []time.Duration{time.Minute, 150 * time.Minute}, true},
		{"at the handoff", []time.Duration{3 * time.Hour}, false},
	} {
		dir := t.TempDir()
		for i, age := range c.ages {
			e := store.LogEntry{Seq: i + 1, UTC: now.Add(-age).Format(time.RFC3339), RecordedBy: "agent:session-abcdef12", Text: "step"}
			if err := store.SaveLogEntry(dir, w.ID, e); err != nil {
				t.Fatal(err)
			}
		}
		if got := SessionContinues(dir, w, h, now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
