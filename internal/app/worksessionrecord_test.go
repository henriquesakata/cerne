package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0674 crit. 1: StartWork, the plan-push pickup and `feature start` record the
// session that opened the work; without a session the field stays empty and
// the JSON has no key.
func TestWorkRecordsOpeningSession(t *testing.T) {
	t.Setenv("CERNE_SESSION", "sessionAAAA-1234")
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateApproved, "spec.md", "plan.md")
	seedFeatureInState(t, repoDir, "F-0002", domain.StateApproved, "spec.md", "plan.md")

	w := startW(t, repoDir, projDir, "Manual", nil)
	if w.Session != "sessionAAAA-1234" {
		t.Fatalf("StartWork session = %q", w.Session)
	}
	changes := []FileChange{{Path: "content/features/F-0001/plan.md", Content: []byte("plano")}}
	if err := OpenAutoWorkForPush(repoDir, projDir, changes); err != nil {
		t.Fatal(err)
	}
	autoSessions := func(want int) {
		t.Helper()
		autos := 0
		for _, x := range loadWorks(t, repoDir) {
			if x.Auto {
				autos++
				if x.Session != "sessionAAAA-1234" {
					t.Fatalf("auto work %s session = %q", x.ID, x.Session)
				}
			}
		}
		if autos != want {
			t.Fatalf("auto works = %d, want %d", autos, want)
		}
	}
	autoSessions(1) // the plan push
	if _, err := TransitionFeature(repoDir, projDir, "F-0002", domain.ActionStart, "", "", nil); err != nil {
		t.Fatal(err)
	}
	autoSessions(1) // the start's own
}

func TestWorkWithoutSessionHasNoKey(t *testing.T) {
	t.Setenv("CERNE_SESSION", "")
	repoDir, projDir, _ := newFeatureBackend(t)
	w := startW(t, repoDir, projDir, "Manual", nil)
	if w.Session != "" {
		t.Fatalf("session = %q", w.Session)
	}
	raw, err := os.ReadFile(filepath.Join(repoDir, "entities", "works", w.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if _, ok := m["session"]; ok || strings.Contains(string(raw), `"session"`) {
		t.Fatalf("legacy shape changed: %s", raw)
	}
}

// F-0674 crit. 7: the taker's session lands on the new work.
func TestTakeHandoffRecordsTakerSession(t *testing.T) {
	repoDir, projDir := passBaton(t)
	r, err := TakeHandoff(repoDir, projDir, filepath.Dir(repoDir), "sess-recv", "ho-0001", "", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadWork(repoDir, r.ID)
	if err != nil || got.Session != "sess-recv" {
		t.Fatalf("taken work session = %q, %v", got.Session, err)
	}
}
