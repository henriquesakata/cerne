package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// turns asks whose move each card is, from events read once.
func turns(t *testing.T, projDir, repoDir string) map[string]app.Turn {
	t.Helper()
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	return app.PersonTurns(repoDir, projDir, features, events)
}

// wantTurn fails unless card id has the turn of kind whose reason holds want;
// kind "" wants none.
func wantTurn(t *testing.T, got map[string]app.Turn, id, kind, want string) {
	t.Helper()
	turn, ok := got[id]
	if kind == "" {
		if ok {
			t.Errorf("%s is the person's turn: %+v", id, turn)
		}
		return
	}
	if !ok || turn.Case != kind || !strings.Contains(turn.Reason, want) {
		t.Errorf("%s turn = %+v (%v), want %s %q", id, turn, ok, kind, want)
	}
}

const questionBody = "**Nível:** padrão\n\n## Problema\n\nAlgo real quebra ao salvar.\n\n" +
	"## Objetivo e critérios de aceitação\n\n[ESCLARECER: qual arquivo?]\n\n1. QUANDO salva, O SISTEMA DEVE gravar\n\n" +
	"## Decisões do design\n\nN/A\n\n## Desenho\n\nN/A\n\n" +
	"## Execução recomendada (agente)\n\nN/A\n\n## Fora de escopo\n\nN/A\n\n## Verificação\n\nTeste.\n\nBarra: dispensada por decisão humana (teste)\n"

// namesSame fails unless card id is in the group exactly when next <id> names
// the person, by the step or by the turn's line. A held card is not: next <id>
// says who takes the hold off, and crit. 9 leaves it out of the group.
func namesSame(t *testing.T, projDir string, got map[string]app.Turn, id string) {
	t.Helper()
	s := nextOf(t, projDir, id)
	line := execCerneOKOut(t, "next", id, "--dir", projDir)
	_, listed := got[id]
	named := s.Actor == app.ActorHuman || s.Turn != nil
	if s.Hold == "" && !strings.Contains(s.Step, "on hold") && named != listed {
		t.Errorf("%s: in the group %v, next names a person %v: %q", id, listed, named, s.Step)
	}
	if s.Turn != nil && !strings.Contains(line, s.Turn.Text()+"\n") {
		t.Errorf("%s: next lacks the turn's line:\n%s", id, line)
	}
	if s.Actor == app.ActorHuman && s.Turn != nil {
		t.Errorf("%s: the turn beside a person's step: %+v", id, s)
	}
}

// wantCode fails unless the screens get each card's turn under its code.
func wantCode(t *testing.T, got map[string]app.Turn, codes map[string]string) {
	t.Helper()
	for id, want := range codes {
		if s := got[id].Screen; s.Code != want || s.Case != got[id].Case {
			t.Errorf("%s on screen = %+v, want code %q", id, s, want)
		}
	}
}

// F-0831 crit. 9: under review, each reason a card waits for a person, and
// each exclusion.
func TestPersonTurnsUnderReview(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	feature := func(title, body string, args ...string) string {
		return humanCard(t, projDir, "feature", title, body, append(args, "--force")...)
	}
	agents := func(id string) string {
		mustExec(t, projDir, "feature", "set", id, "--origin", "agent")
		return id
	}
	agent := agents(feature("Agent idea", reviewedSpecBody))
	epic := agents(humanCard(t, projDir, "epic", "Agent epic", reviewedSpecBody))
	empty := newCardID.FindString(execCerneOKOut(t, "feature", "new", "Agent idea with no spec", "--context", "c", "--facet", "code", "--component", "store", "--origin", "agent", "--force", "--dir", projDir))
	requests := feature("Three requests", reviewedSpecBody)
	split := feature("Split rounds", reviewedSpecBody, "--hold")
	impact := feature("Irreversible", reviewedSpecBody)
	quiet := feature("No round", reviewedSpecBody)
	changes := feature("Asks changes", reviewedSpecBody)
	question := feature("Open question", questionBody)
	blocked := feature("Question and no tag", questionBody)
	held := agents(feature("Held idea", reviewedSpecBody, "--hold"))
	unsaid := agents(feature("Silent idea", reviewedSpecBody))
	forgetHold(t, projDir, repoDir, unsaid)
	parent := agents(humanCard(t, projDir, "epic", "Held epic", reviewedSpecBody, "--hold"))
	child := agents(feature("Child of a held epic", reviewedSpecBody, "--parent", parent))
	carrier := humanCard(t, projDir, "epic", "Carrier", reviewedSpecBody)
	carried := humanCard(t, projDir, "task", "Goes with it", reviewedSpecBody, "--parent", carrier)
	done := humanCard(t, projDir, "epic", "Approved epic", reviewedSpecBody)
	left := humanCard(t, projDir, "task", "Left behind", reviewedSpecBody, "--parent", done)
	mustExec(t, projDir, "feature", "retag", left, "--facet", "", "--component", "")
	mustExec(t, projDir, "feature", "approve", done) // a person: the untagged task stays
	mustExec(t, projDir, "feature", "retag", left, "--facet", "code", "--component", "store")
	stale := agents(feature("Stale approval", reviewedSpecBody))
	mustExec(t, projDir, "feature", "approve", stale)
	staleMarked := agents(feature("Stale and marked", reviewedSpecBody))
	mustExec(t, projDir, "feature", "approve", staleMarked)
	mustExec(t, projDir, "feature", "set", staleMarked, "--hold", "on", "--reason", "later")
	fresh := agents(feature("Approved and current", reviewedSpecBody))
	mustExec(t, projDir, "feature", "approve", fresh)
	for _, id := range []string{stale, staleMarked} {
		writeDoc(t, repoDir, id, "spec.md", "---\ncerne_id: "+id+"\n---\n\n"+reviewedSpecBody+"\nOutro texto.\n")
	}
	commitBackend(t, repoDir)
	bug := agentBug(t, projDir, "Bug to check")
	disputed := agentBug(t, projDir, "Disputed bug")
	mustVerify(t, projDir, disputed, "not-a-bug")
	mustVerify(t, projDir, disputed, "confirmed", "--source", "x")

	t.Setenv("CERNE_ACTOR", "agent")
	for range 3 {
		mustRound(t, projDir, requests, "request-changes", "--spec-changed")
	}
	mustRound(t, projDir, split, "approve", canUndo...)
	mustRound(t, projDir, split, "request-changes")
	t.Setenv("CERNE_ACTOR", "human")
	mustExec(t, projDir, "feature", "set", split, "--hold", "off")
	t.Setenv("CERNE_ACTOR", "agent")
	mustRound(t, projDir, impact, "approve", cannot...)
	mustRound(t, projDir, changes, "request-changes")
	mustExec(t, projDir, "feature", "retag", blocked, "--facet", "", "--component", "")

	want := []struct{ id, kind, reason string }{
		{agent, app.TurnApprove, "origin is not human"},
		{epic, app.TurnApprove, "origin is not human"},
		{empty, "", ""},
		{requests, app.TurnApprove, "3 rounds asked for changes"},
		{split, app.TurnApprove, "asked for changes and another approved"},
		{impact, app.TurnApprove, "cannot be undone (it deletes data)"},
		{quiet, "", ""},
		{changes, "", ""},
		{question, app.TurnAnswer, "qual arquivo?"},
		{blocked, "", ""},
		{held, "", ""},
		{unsaid, "", ""},
		{parent, "", ""},
		{child, "", ""},
		{carried, "", ""},
		{left, app.TurnApprove, "spec is ready"},
		{stale, app.TurnApprove, "the spec changed since approval; its origin is not human"},
		{staleMarked, "", ""},
		{fresh, "", ""},
		{bug, "", ""},
		{disputed, app.TurnApprove, "disagreed"},
	}
	got := turns(t, projDir, repoDir)
	for _, w := range want {
		wantTurn(t, got, w.id, w.kind, w.reason)
		// The empty card is the exception: next <id> names the person by its
		// origin while the spec is still the agent's to write (crit. 9).
		if w.id != empty {
			namesSame(t, projDir, got, w.id) // crit. 12
		}
	}

	// F-0831 crit. 8, 11: the screens word each reason from its code.
	wantCode(t, got, map[string]string{agent: "agent-origin", requests: "many-requests", split: "verdicts-disagree", impact: "impact",
		question: "question", left: "ready", stale: "agent-origin", disputed: "bug-disputed"})
	if !got[stale].Screen.Stale || got[agent].Screen.Stale || got[impact].Screen.Critic == nil || got[agent].Screen.Critic != nil {
		t.Errorf("stale %+v, agent %+v, impact %+v", got[stale].Screen, got[agent].Screen, got[impact].Screen)
	}

	// F-0831 crit. 13: a board answers from events already read.
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(repoDir, "events")); err != nil {
		t.Fatal(err)
	}
	blind := app.PersonTurns(repoDir, projDir, features, events)
	for _, w := range want {
		wantTurn(t, blind, w.id, w.kind, w.reason)
	}
}

// F-0831 crit. 9: the other gate values, the required review and the linked
// issue.
func TestPersonTurnsUnderOtherGates(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	ready := humanCard(t, projDir, "feature", "Ready", reviewedSpecBody)
	question := humanCard(t, projDir, "feature", "Question", questionBody)
	linked := humanCard(t, projDir, "feature", "Linked", reviewedSpecBody)
	linkIssue(t, projDir, repoDir, linked)

	idea := humanCard(t, projDir, "feature", "Idea", reviewedSpecBody)
	mustExec(t, projDir, "feature", "set", idea, "--origin", "agent")
	all := []string{ready, question, linked, idea}
	same := func(got map[string]app.Turn) {
		t.Helper()
		for _, id := range all {
			namesSame(t, projDir, got, id)
		}
	}

	// A required review keeps a card from its person only where next <id> gives
	// the critic to the agent.
	setSetting(t, projDir, "gates.spec_review", "required")
	got := turns(t, projDir, repoDir)
	wantTurn(t, got, question, app.TurnAnswer, "qual arquivo?")
	wantTurn(t, got, ready, "", "")
	wantTurn(t, got, idea, app.TurnApprove, "origin is not human")
	same(got)
	setSetting(t, projDir, "gates.approve", "human")
	got = turns(t, projDir, repoDir)
	wantTurn(t, got, idea, "", "")
	same(got)
	setSetting(t, projDir, "gates.approve", "review")

	setSetting(t, projDir, "gates.spec_review", "on")
	setSetting(t, projDir, "gates.approve", "human")
	got = turns(t, projDir, repoDir)
	wantTurn(t, got, ready, app.TurnApprove, "spec is ready")
	wantTurn(t, got, question, app.TurnAnswer, "qual arquivo?")
	same(got)

	setSetting(t, projDir, "gates.approve", "auto")
	got = turns(t, projDir, repoDir)
	wantTurn(t, got, ready, "", "")
	wantTurn(t, got, question, app.TurnAnswer, "qual arquivo?")
	same(got)

	rc := filepath.Join(projDir, ".cernerc")
	data, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rc, append(data, "\n[mirror]\ntrackers = [{name = \"jira\", kind = \"jira\", url = \"https://jira.example.com/browse/PROJ\", approved_statuses = \"Approved\"}]\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	setSetting(t, projDir, "gates.approve", "tracker")
	got = turns(t, projDir, repoDir)
	wantTurn(t, got, linked, app.TurnApprove, "move")
	wantTurn(t, got, ready, app.TurnApprove, "spec is ready")
	same(got)
	// F-0831 crit. 8: the screen names the statuses that approve the issue.
	wantCode(t, got, map[string]string{linked: "tracker", ready: "ready"})
	if st := got[linked].Screen.Statuses; !slices.Equal(st, []string{"Approved"}) {
		t.Errorf("statuses = %v", st)
	}
	if cmds := got[linked].Commands; !slices.Equal(cmds, []string{"cerne mirror sync"}) {
		t.Errorf("tracker commands = %v", cmds)
	}

	// A stale approval is renewed by the approve: mirror sync records only a
	// candidate's.
	t.Setenv("CERNE_ACTOR", "human")
	setSetting(t, projDir, "gates.approve", "human")
	mustExec(t, projDir, "feature", "approve", linked)
	writeDoc(t, repoDir, linked, "spec.md", "---\ncerne_id: "+linked+"\n---\n\n"+reviewedSpecBody+"\nOutro.\n")
	commitBackend(t, repoDir)
	setSetting(t, projDir, "gates.approve", "tracker")
	got = turns(t, projDir, repoDir)
	wantTurn(t, got, linked, app.TurnApprove, "the spec changed since approval")
	if turn := got[linked]; strings.Contains(turn.Reason, "move") || !slices.Equal(turn.Commands, []string{"cerne feature approve " + linked}) {
		t.Errorf("stale linked card = %+v", turn)
	}
	same(got)
}

// F-0831 crit. 9: a linked bug is the person's even when its tracker has no
// approving status. The screen gets none to name, and the person approves it.
func TestTrackerTurnWithNoApprovingStatus(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	bug := agentBug(t, projDir, "Linked bug")
	linkIssue(t, projDir, repoDir, bug)
	setSetting(t, projDir, "gates.approve", "tracker")
	got := turns(t, projDir, repoDir)
	wantTurn(t, got, bug, app.TurnApprove, "AB-1")
	wantCode(t, got, map[string]string{bug: "tracker"})
	if st := got[bug].Screen.Statuses; len(st) != 0 {
		t.Errorf("statuses = %v", st)
	}
	t.Setenv("CERNE_ACTOR", "human")
	mustExec(t, projDir, "feature", "approve", bug)
}

// F-0831 crit. 9, 12: the queue lists the person's cards apart, out of the
// groups an agent takes work from.
func TestNextListsWhatWaitsForThePerson(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	impact := humanCard(t, projDir, "feature", "Irreversible card", reviewedSpecBody)
	question := humanCard(t, projDir, "feature", "Question card", questionBody)
	free := humanCard(t, projDir, "feature", "Free card", reviewedSpecBody)
	stale := humanCard(t, projDir, "feature", "Stale card", reviewedSpecBody)
	mustExec(t, projDir, "feature", "set", stale, "--origin", "agent")
	mustExec(t, projDir, "feature", "approve", stale)
	writeDoc(t, repoDir, stale, "spec.md", "---\ncerne_id: "+stale+"\n---\n\n"+reviewedSpecBody+"\nOutro.\n")
	commitBackend(t, repoDir)
	t.Setenv("CERNE_ACTOR", "agent")
	mustRound(t, projDir, impact, "approve", cannot...)

	out := execCerneOKOut(t, "next", "--dir", projDir)
	_, block, ok := strings.Cut(out, "WAITING FOR YOU (3)")
	if !ok {
		t.Fatalf("no group:\n%s", out)
	}
	block, _, _ = strings.Cut(block, "\n\n")
	for _, w := range []string{impact, "Irreversible card", "Waiting for your approval: the critic answered that the change cannot be undone", question, "Waiting for your answer: qual arquivo?", stale, "Stale card"} {
		if !strings.Contains(block, w) {
			t.Errorf("group lacks %q:\n%s", w, block)
		}
	}
	// F-0802 crit. 4: each card carries the commands next <id> gives a person;
	// one that waits for an answer has no approve to run.
	for id, want := range map[string]string{impact: "    run: cerne feature approve " + impact, question: "", stale: "    run: cerne feature approve " + stale} {
		_, card, _ := strings.Cut(block, "  "+id+"  ")
		if i := strings.Index(card, "\n  F-"); i >= 0 {
			card = card[:i]
		}
		if got := strings.Contains(card, "run: "); got != (want != "") || !strings.Contains(card, want) {
			t.Errorf("%s: %q, want the line %q", id, card, want)
		}
	}
	rest := strings.Replace(out, block, "", 1)
	if strings.Contains(rest, "Irreversible card") || strings.Contains(rest, "Stale card") || !strings.Contains(rest, free) || strings.Contains(rest, "WAITING FOR RE-APPROVAL") {
		t.Errorf("the person's cards are still in the queue:\n%s", rest)
	}

	var q struct {
		Groups []struct {
			Features []struct{ ID string }
		}
		WaitingForYou []struct {
			ID, Title string
			Turn      app.Turn
		} `json:"waiting_for_you"`
	}
	raw := execCerneOKOut(t, "next", "--json", "--dir", projDir)
	if err := json.Unmarshal([]byte(raw), &q); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	var ids []string
	for _, w := range q.WaitingForYou {
		ids = append(ids, w.ID+" "+w.Turn.Case)
		if w.Title == "" || w.Turn.Reason == "" {
			t.Errorf("entry = %+v", w)
		}
	}
	if want := []string{impact + " approve", question + " answer", stale + " approve"}; !slices.Equal(ids, want) {
		t.Errorf("waiting_for_you = %v, want %v", ids, want)
	}
	for _, g := range q.Groups {
		for _, f := range g.Features {
			if f.ID == impact || f.ID == question || f.ID == stale {
				t.Errorf("%s is still in a group", f.ID)
			}
		}
	}
}
