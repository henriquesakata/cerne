package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedSessionWork saves an active work on ref that carries the session recorded
// on it (F-0674).
func seedSessionWork(t *testing.T, repoDir, id, actor, ref, session string, auto bool) {
	t.Helper()
	now := time.Now().UTC()
	w := store.Work{ID: id, Title: "Atividade " + id, State: domain.WorkActive, Actor: actor, Refs: []string{ref}, Auto: auto, Session: session, CreatedAt: now, UpdatedAt: now}
	if err := store.SaveWork(repoDir, w); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed "+id); err != nil {
		t.Fatal(err)
	}
}

// bindSession writes session's binding file (to entity) with an mtime age ago.
func bindSession(t *testing.T, repoDir, name, entity string, age time.Duration) {
	t.Helper()
	dir := filepath.Join(filepath.Dir(repoDir), sessionsSubdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(entity), 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

// F-0674 crit. 3: session A planned F-0001 and moved on to another work; session
// B still sees the card held by A, with the signal of A's current binding.
func TestHoldersUseRecordedSessionAfterItMovedOn(t *testing.T) {
	t.Setenv("CERNE_SESSION", "sessionBBBB")
	repoDir, _, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateApproved, "spec.md", "plan.md")
	seedSessionWork(t, repoDir, "W-0001", autoWorkActor(), "F-0001", "sessionAAAA-long", true)
	bindSession(t, repoDir, "sessionAAAA-long", "W-0002", 2*time.Hour) // moved on to something else

	held, err := CardHolders(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	hs := held["F-0001"]
	if len(hs) != 1 || hs[0].Work != "W-0001" || hs[0].Session != "sessionA" || hs[0].Signal != "2h" {
		t.Fatalf("holders = %+v, want W-0001 held by sessionA with signal 2h", hs)
	}
}

// F-0674 crit. 4: the recording session and its subagent (same session id) are
// not shown as holders of their own card.
func TestHoldersSkipOwnRecordedSession(t *testing.T) {
	t.Setenv("CERNE_SESSION", "sessionAAAA-long")
	repoDir, _, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateApproved, "spec.md", "plan.md")
	seedSessionWork(t, repoDir, "W-0001", "someone-else", "F-0001", "sessionAAAA-long", true)
	bindSession(t, repoDir, "sessionAAAA-long.agent1", "W-0001", time.Minute)

	held, err := CardHolders(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if len(held["F-0001"]) != 0 {
		t.Fatalf("own session shown as holder: %+v", held)
	}
}

// F-0674 crit. 3: a recorded session with no binding file here is still a
// holder, and says the signal is unknown.
func TestHolderRecordedSessionWithoutSignal(t *testing.T) {
	t.Setenv("CERNE_SESSION", "")
	repoDir, _, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateApproved, "spec.md", "plan.md")
	seedSessionWork(t, repoDir, "W-0001", autoWorkActor(), "F-0001", "sessionAAAA-long", true)

	held, err := CardHolders(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	hs := held["F-0001"]
	if len(hs) != 1 || hs[0].Signal != "" || hs[0].Session != "sessionA" {
		t.Fatalf("holders = %+v", hs)
	}
	if !strings.Contains(hs[0].Line(), "session: sessionA (no signal on this machine)") {
		t.Fatalf("line = %q", hs[0].Line())
	}
}

// F-0674 crit. 8: a work without a recorded session is classified as before —
// same actor and no evidence is only ambiguous, another actor is foreign, and
// neither carries a session.
func TestLegacyWorkClassifiedAsBefore(t *testing.T) {
	now := time.Now()
	w := func(id, actor string) store.Work {
		return store.Work{ID: id, State: domain.WorkActive, Actor: actor, Refs: []string{"F-0001"}, CreatedAt: now}
	}
	foreign, amb := classifyParallelWorks([]store.Work{w("W-1", "eu@maquina"), w("W-2", "outro")}, "F-0001", []string{"eu@maquina"}, "sessionBBBB", nil, now)
	if len(foreign) != 1 || foreign[0].ID != "W-2" || foreign[0].Session != "" || len(amb) != 1 || amb[0].ID != "W-1" {
		t.Fatalf("foreign = %+v ambiguous = %+v", foreign, amb)
	}
}
