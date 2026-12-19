package app

import (
	"errors"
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

// F-0674 crit. 3: a recorded session with no binding file here (opened on
// another machine) is still a holder, and says the signal is unknown.
func TestHolderRecordedSessionWithoutSignal(t *testing.T) {
	t.Setenv("CERNE_SESSION", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	repoDir, _, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateApproved, "spec.md", "plan.md")
	seedSessionWork(t, repoDir, "W-0001", "agent:m-other", "F-0001", "sessionAAAA-long", true)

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

// F-0674 crit. 6: session B starting a card session A planned is refused with
// ErrActiveWorkElsewhere, the refusal names the work, session and the two ways
// forward, and nothing is written.
func TestStartRefusesCardPlannedByAnotherSession(t *testing.T) {
	t.Setenv("CERNE_SESSION", "sessionBBBB")
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateApproved, "spec.md", "plan.md")
	seedSessionWork(t, repoDir, "W-0001", autoWorkActor(), "F-0001", "sessionAAAA-long", true)
	bindSession(t, repoDir, "sessionAAAA-long", "W-0002", 3*time.Hour)

	_, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionStart, "", "", nil)
	if !errors.Is(err, ErrActiveWorkElsewhere) {
		t.Fatalf("start error = %v, want ErrActiveWorkElsewhere", err)
	}
	for _, want := range []string{"W-0001", "session: sessionA", "signal 3h ago", "cerne work handoff", "--force"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("refusal lacks %q: %v", want, err)
		}
	}
	if f, _ := store.LoadFeature(repoDir, "F-0001"); f.State != domain.StateApproved {
		t.Fatalf("state = %s, refused start must write nothing", f.State)
	}
	if ws := loadWorks(t, repoDir); len(ws) != 1 {
		t.Fatalf("works = %d, want 1", len(ws))
	}
}

// F-0674 crit. 6: --force passes, the event records guard and the crossed works,
// and the crossed auto work now carries the starter's session — so it is not
// duplicated and the starter's complete guard no longer sees a holder.
func TestStartForceTakesTheCardPlannedByAnotherSession(t *testing.T) {
	t.Setenv("CERNE_SESSION", "sessionBBBB")
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateApproved, "spec.md", "plan.md")
	seedSessionWork(t, repoDir, "W-0001", autoWorkActor(), "F-0001", "sessionAAAA-long", true)

	if _, err := TransitionFeatureForce(repoDir, projDir, "F-0001", domain.ActionStart, "", "", nil, true); err != nil {
		t.Fatalf("forced start: %v", err)
	}
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	var seen bool
	for _, ev := range evs {
		if ev.Type == "feature.started" && ev.EntityID == "F-0001" && ev.Payload["guard"] == "forced" && ev.Payload["works"] == "W-0001" {
			seen = true
		}
	}
	if !seen {
		t.Fatalf("no feature.started with guard=forced works=W-0001: %+v", evs)
	}
	ws := loadWorks(t, repoDir)
	if len(ws) != 1 || ws[0].Session != "sessionBBBB" {
		t.Fatalf("works = %+v, want the one auto work now carrying sessionBBBB", ws)
	}
	if held, _ := CardHolders(repoDir, "F-0001"); len(held["F-0001"]) != 0 {
		t.Fatalf("the complete guard would still see a holder: %+v", held)
	}
}

// F-0674 crit. 6: a starter with no session and another actor (a person at a
// terminal) takes the planned card with --force: the taken auto work becomes
// the starter's — actor and session — so its own complete sees no holder.
func TestStartForceWithoutSessionTakesTheActorToo(t *testing.T) {
	t.Setenv("CERNE_SESSION", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateApproved, "spec.md", "plan.md")
	seedSessionWork(t, repoDir, "W-0001", "agent:m-other", "F-0001", "sessionAAAA-long", true)

	if _, err := TransitionFeatureForce(repoDir, projDir, "F-0001", domain.ActionStart, "", "", nil, true); err != nil {
		t.Fatalf("forced start: %v", err)
	}
	ws := loadWorks(t, repoDir)
	if len(ws) != 1 || ws[0].Actor != autoWorkActor() || ws[0].Session != "" {
		t.Fatalf("works = %+v, want the auto work taken by %s with no session", ws, autoWorkActor())
	}
	if held, _ := CardHolders(repoDir, "F-0001"); len(held["F-0001"]) != 0 {
		t.Fatalf("the starter's complete guard would still see a holder: %+v", held)
	}
}

// F-0674 crit. 4: a process that cannot name its own session (a shell or
// server without CERNE_SESSION) cannot tell its own recorded work from a
// sibling session's under the same actor, so that work stays ambiguous, as
// before; another actor's recorded work is still foreign, with its session.
func TestUnknownSessionKeepsOwnActorAmbiguous(t *testing.T) {
	now := time.Now()
	w := func(id, actor string) store.Work {
		return store.Work{ID: id, State: domain.WorkActive, Actor: actor, Refs: []string{"F-0001"}, Session: "sessionAAAA-long", CreatedAt: now}
	}
	foreign, amb := classifyParallelWorks([]store.Work{w("W-1", "eu@maquina"), w("W-2", "outro")}, "F-0001", []string{"eu@maquina"}, "", nil, now)
	if len(foreign) != 1 || foreign[0].ID != "W-2" || foreign[0].Session != "sessionA" || len(amb) != 1 || amb[0].ID != "W-1" {
		t.Fatalf("foreign = %+v ambiguous = %+v", foreign, amb)
	}
}

// F-0674 crit. 6: the planning session itself (and its subagent, same id) starts
// without refusal.
func TestStartByThePlanningSessionIsNotRefused(t *testing.T) {
	t.Setenv("CERNE_SESSION", "sessionAAAA-long")
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateApproved, "spec.md", "plan.md")
	seedSessionWork(t, repoDir, "W-0001", "agent:m-other", "F-0001", "sessionAAAA-long", true)

	if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionStart, "", "", nil); err != nil {
		t.Fatalf("start by the planning session: %v", err)
	}
}

// B-0140: a card whose holding work was handed off and not taken names the
// pending HO- on the holder, and its line says how to take it; a cancelled
// handoff leaves the work held as before, with no HO-.
func TestHolderNamesPendingHandoff(t *testing.T) {
	t.Setenv("CERNE_SESSION", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateApproved, "spec.md", "plan.md")
	seedSessionWork(t, repoDir, "W-0001", "agent:m-other", "F-0001", "sessionAAAA-long", false)
	ho, err := HandoffWork(repoDir, projDir, "W-0001", "plano pronto", "implementar", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	held, err := CardHolders(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	hs := held["F-0001"]
	if len(hs) != 1 || hs[0].Handoff != ho {
		t.Fatalf("holders = %+v, want W-0001 with handoff %s", hs, ho)
	}
	for _, want := range []string{"handoff " + ho + " pending", "cerne handoff take " + ho} {
		if !strings.Contains(hs[0].Line(), want) {
			t.Fatalf("line lacks %q: %q", want, hs[0].Line())
		}
	}

	if err := CancelHandoff(repoDir, projDir, ho, "não vale"); err != nil {
		t.Fatal(err)
	}
	held, err = CardHolders(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if hs := held["F-0001"]; len(hs) != 1 || hs[0].Handoff != "" || strings.Contains(hs[0].Line(), "handoff") {
		t.Fatalf("after cancel holders = %+v, want W-0001 held with no handoff", hs)
	}
}

// B-0140: the start refused by a handed-off work points at the pending HO-, the
// way to take the card with its plan.
func TestStartRefusalPointsAtPendingHandoff(t *testing.T) {
	t.Setenv("CERNE_SESSION", "sessionBBBB")
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateApproved, "spec.md", "plan.md")
	seedSessionWork(t, repoDir, "W-0001", autoWorkActor(), "F-0001", "sessionAAAA-long", false)
	ho, err := HandoffWork(repoDir, projDir, "W-0001", "plano pronto", "implementar", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	_, err = TransitionFeature(repoDir, projDir, "F-0001", domain.ActionStart, "", "", nil)
	if !errors.Is(err, ErrActiveWorkElsewhere) {
		t.Fatalf("start error = %v, want ErrActiveWorkElsewhere", err)
	}
	if !strings.Contains(err.Error(), "cerne handoff take "+ho) {
		t.Fatalf("refusal lacks the handoff to take: %v", err)
	}
}
