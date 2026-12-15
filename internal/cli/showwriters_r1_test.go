package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// agentEnv makes the next cerne calls an agent session writing as openai/gpt-x.
func agentEnv(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{"CERNE_ACTOR": "agent", "CERNE_SESSION": "sess-r1", "CERNE_PROVIDER": "openai", "CERNE_MODEL": "gpt-x", "CERNE_ORIGIN": ""} {
		t.Setenv(k, v)
	}
}

func eventsOf(t *testing.T, repoDir, typ string) []domain.Event {
	t.Helper()
	all, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	var out []domain.Event
	for _, ev := range all {
		if ev.Type == typ {
			out = append(out, ev)
		}
	}
	return out
}

func wantAuthor(t *testing.T, evs []domain.Event, what string) {
	t.Helper()
	if len(evs) == 0 {
		t.Fatalf("%s: no event", what)
	}
	p := evs[len(evs)-1].Payload
	if p["provider"] != "openai" || p["model"] != "gpt-x" || p["session"] != "sess-r1" {
		t.Errorf("%s: payload = %v, want openai/gpt-x in sess-r1", what, p)
	}
}

// F-0621 crit. 6: a person's edit on the screen is the last edit of a note an
// agent created.
func TestShowLastEditIsThePersonOnTheScreen(t *testing.T) {
	agentEnv(t)
	projDir, _, repoDir := setupProject(t)
	n, err := app.CreateNote(repoDir, projDir, "Nota editada na tela", "corpo", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := store.LoadNoteContent(repoDir, n.ID)
	if err := app.SaveEntityContentBy(repoDir, projDir, "note", n.ID, cur+"\nmais\n", app.ContentHash([]byte(cur)), app.HumanAuthor()); err != nil {
		t.Fatal(err)
	}
	out := rb(t, projDir, "show", n.ID)
	if !strings.Contains(out, "written by openai/gpt-x on ") || !strings.Contains(out, "; last edit human on ") {
		t.Fatalf("show:\n%s", out)
	}
}

// F-0621 crit. 1: a runbook errata merge and the erratum a run reports are
// stamped with the author, and a replacement decision carries it too.
func TestMergeAndRunErrataAndReplacementAreStamped(t *testing.T) {
	agentEnv(t)
	projDir, repoDir := runbookFixture(t)
	rb(t, projDir, "runbook", "errata", "RB-0001", "Decidida e com passo.", "--altera", "S6.6")
	rb(t, projDir, "runbook", "decide", "RB-0001", "E1", "--by", "dono", "--quote", "vale")
	rb(t, projDir, "runbook", "merge", "RB-0001")
	wantAuthor(t, eventsOf(t, repoDir, "errata.merged"), "errata.merged")

	d1, err := app.CreateDecision(repoDir, projDir, "Decisão velha", "corpo", nil, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	d2, err := app.CreateDecision(repoDir, projDir, "Decisão nova", "corpo novo", nil, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.TransitionDecision(repoDir, projDir, d1.ID, d2.ID, "troca"); err != nil {
		t.Fatal(err)
	}
	for _, ev := range eventsOf(t, repoDir, "decision.created") {
		if ev.EntityID == d2.ID {
			wantAuthor(t, []domain.Event{ev}, "replacement decision created")
		}
	}
}

func TestRunErrataIsStamped(t *testing.T) {
	agentEnv(t)
	projDir, repoDir, id := runRunFixture(t, "--palavra", "vai")
	rb(t, projDir, "runbook", "step", id, "S6.6", "--pare", "alerta firing")
	rb(t, projDir, "runbook", "report", id, "--errata")
	wantAuthor(t, eventsOf(t, repoDir, "errata.added"), "errata.added by a run")
}

// A feature with no recorded write keeps "writes" out of show --json, as on main.
func TestFeatureShowJSONOmitsEmptyWrites(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedDocFeature(t, repoDir, "F-0001", domain.StateInDevelopment, realDoc("F-0001", "Spec."), realDoc("F-0001", "Plano."))
	commitBackend(t, repoDir)
	js, err := execCerne(t, "show", "F-0001", "--json", "--dir", projDir)
	if err != nil || strings.Contains(js, `"writes"`) {
		t.Fatalf("show --json (%v) carries writes:\n%s", err, js)
	}
}
