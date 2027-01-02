package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

type gotTurn struct {
	Case      string   `json:"case"`
	Code      string   `json:"code"`
	Stale     bool     `json:"stale"`
	Questions []string `json:"questions"`
	Critic    *struct {
		Reversible string `json:"reversible"`
		Structural string `json:"structural"`
		Why        string `json:"why"`
	} `json:"critic"`
}

// turnCard saves a released card of a person's request with a real spec.
func turnCard(t *testing.T, repoDir, id, origin, body string) {
	t.Helper()
	now := time.Now().UTC()
	f := store.Feature{ID: id, Title: "Card " + id, State: domain.StateCandidate, Origin: origin, Hold: &store.Hold{},
		Facets: []string{"code"}, Components: []string{"store"}, CreatedAt: now, UpdatedAt: now}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "**Nível:** padrão\n\n"+body))
}

// F-0831 crit. 9, 11, 13: the board and the card page get whose turn each card
// is, with a code for the reason and what an agent wrote apart, and the board
// reads the event log as often with many cards as with one.
func TestPersonTurnsInPayloads(t *testing.T) {
	repoDir, projDir, origin := newGitBackend(t) // seeds F-0001
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte("project_id = \"p\"\nbackend = \""+filepath.ToSlash(origin)+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	turnCard(t, repoDir, "F-0001", "human", "X.")
	commit := func() {
		t.Helper()
		if _, err := gitback.CommitAndPush(repoDir, "cards"); err != nil {
			t.Fatal(err)
		}
	}
	commit()
	t.Setenv("CERNE_ACTOR", "agent")
	h := New(repoDir, projDir, "")
	board := func() (map[string]gotTurn, int64) {
		t.Helper()
		var state struct {
			Turns map[string]gotTurn `json:"person_turns"`
		}
		before := store.EventReads()
		doJSON(t, h, http.MethodGet, "/api/state", "", &state)
		if state.Turns == nil {
			t.Fatal("person_turns is always present")
		}
		return state.Turns, store.EventReads() - before
	}
	page := func(id string) *gotTurn {
		t.Helper()
		var detail struct {
			Turn *gotTurn `json:"turn"`
		}
		doJSON(t, h, http.MethodGet, "/api/features/"+id, "", &detail)
		return detail.Turn
	}
	turns, one := board()
	if len(turns) != 0 || page("F-0001") != nil {
		t.Fatalf("a candidate no critic read is the agent's: %+v", turns)
	}

	turnCard(t, repoDir, "F-0002", "agent", "X.")
	turnCard(t, repoDir, "F-0003", "human", "[ESCLARECER: qual <b>arquivo</b>?]")
	for i := range 20 {
		turnCard(t, repoDir, fmt.Sprintf("F-%04d", 10+i), "agent", "X.")
	}
	commit()
	round := app.SpecReviewRound{Verdict: app.ReviewApprove, Findings: "ok", Reversible: "no", Structural: "yes", Why: "it <i>deletes</i> data"}
	if _, err := app.RecordSpecReview(repoDir, projDir, "F-0001", round); err != nil {
		t.Fatal(err)
	}
	turns, many := board()
	if one != 1 || many != one {
		t.Errorf("the board read the log %d times with many cards, %d with one", many, one)
	}
	impact := turns["F-0001"]
	if impact.Case != app.TurnApprove || impact.Code != "impact" || impact.Critic == nil || impact.Critic.Reversible != "no" ||
		impact.Critic.Structural != "yes" || impact.Critic.Why != "it <i>deletes</i> data" {
		t.Errorf("impact = %+v", impact)
	}
	if got := turns["F-0002"]; got.Case != app.TurnApprove || got.Code != "agent-origin" || got.Critic != nil {
		t.Errorf("agent idea = %+v", got)
	}
	if got := turns["F-0003"]; got.Case != app.TurnAnswer || got.Code != "question" || !reflect.DeepEqual(got.Questions, []string{"qual <b>arquivo</b>?"}) {
		t.Errorf("question = %+v", got)
	}
	for id, want := range turns {
		if got := page(id); got == nil || !reflect.DeepEqual(*got, want) {
			t.Errorf("%s: page %+v, board %+v", id, got, want)
		}
	}
}
