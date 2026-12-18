package app

import (
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// startedPayload is the payload of the work.started event of id.
func startedPayload(t *testing.T, repoDir, id string) map[string]string {
	t.Helper()
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatalf("ReadEvents: %v", err)
	}
	for _, ev := range evs {
		if ev.EntityID == id && ev.Type == "work.started" {
			return ev.Payload
		}
	}
	t.Fatalf("no work.started for %s", id)
	return nil
}

// F-0642 crit. 1: the work.started payload records the session that opened
// the work, and carries no key at all without one.
func TestWorkStartedRecordsTheSession(t *testing.T) {
	for name, tc := range map[string]struct {
		env  string
		want string
		has  bool
	}{
		"session":    {"s1", "s1", true},
		"no session": {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CERNE_SESSION", tc.env)
			t.Setenv("CLAUDE_CODE_SESSION_ID", "")
			t.Setenv("CURSOR_AGENT", "")
			t.Setenv("COPILOT_CLI", "")
			repoDir, projDir, _ := newFeatureBackend(t)
			w, err := StartWork(repoDir, projDir, "Investigar o vinculo", nil, "", false, nil, "")
			if err != nil {
				t.Fatalf("StartWork: %v", err)
			}
			got, ok := startedPayload(t, repoDir, w.ID)["session"]
			if ok != tc.has || got != tc.want {
				t.Fatalf("session = %q (present %v), want %q (present %v)", got, ok, tc.want, tc.has)
			}
		})
	}
}
