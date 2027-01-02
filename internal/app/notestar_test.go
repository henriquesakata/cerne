package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0824 crit. 8: a star is worth 6 in the average, a help stays 5 and noise 1,
// and the star weighs as one answer.
func TestAStarIsWorthSix(t *testing.T) {
	for name, c := range map[string]struct {
		r    noteRating
		want float64
	}{
		"help":           {noteRating{Helped: 1}, (3.5*2 + 5) / 3},
		"star":           {noteRating{Helped: 1, Starred: 1}, (3.5*2 + 6) / 3},
		"one of the two": {noteRating{Helped: 2, Starred: 1}, (3.5*2 + 11) / 4},
	} {
		if got, n := c.r.average(); got != c.want || n != c.r.Helped {
			t.Errorf("%s: %v of %d, want %v of %d", name, got, n, c.want, c.r.Helped)
		}
	}
}

// F-0824 crit. 8: the ratings read the star of each delivered card's answer,
// and an answer of before it is a plain help.
func TestRatingsCountTheStars(t *testing.T) {
	cache, repo, proj := feedbackBackend(t)
	if _, _, _, err := RecordNoteFeedback(repo, proj, cache, "F-0001", []string{"N-0001"}, nil, "", nil, ccAt(30), "N-0002"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := RecordNoteFeedback(repo, proj, cache, "F-0003", []string{"N-0001", "N-0002"}, nil, "", nil, ccAt(31)); err != nil {
		t.Fatal(err)
	}
	all, err := countRatings(repo, rejectedAt)
	if err != nil {
		t.Fatal(err)
	}
	if r := all["N-0002"]; r.Helped != 2 || r.Starred != 1 {
		t.Errorf("N-0002 = %+v", r)
	}
	if r := all["N-0001"]; r.Helped != 2 || r.Starred != 0 {
		t.Errorf("N-0001 = %+v", r)
	}
}

// F-0824 crit. 10: the account dream pending shows and the dashboard's list
// say how many of the helps had a star, and nothing of it with none.
func TestTheCountsCarryTheStar(t *testing.T) {
	starred := NoteCards{Helped: 2, HelpedCards: []string{"F-0001", "F-0002"}, Starred: 1,
		Feedback: []ContextFeedback{{Context: "link", Helped: 2, Starred: 1}}}
	if got, want := starred.Line(), "helped on 2 (F-0001, F-0002), 1 with a star, noise on 0. By context: link: helped 2, 1 with a star, noise 0"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	plain := NoteCards{Helped: 1, HelpedCards: []string{"F-0001"}}
	if got, want := plain.Line(), "helped on 1 (F-0001), noise on 0"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	answers := cardAnswers([]domain.Event{domain.NewEvent("F-0001", eventNoteFeedback, map[string]string{
		"helped": "N-0001", "star": "N-0001", "contexts": `{"N-0001":["link"]}`}, "agent")})
	if c := countCards(answers)["N-0001"]; c.Starred != 1 || c.Feedback[0].Starred != 1 {
		t.Errorf("counts = %+v", c)
	}
	var h NotesHistory
	at := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	var events []domain.Event
	for card, star := range map[string]string{"F-0001": "N-0001", "F-0002": ""} {
		ev := domain.NewEvent(card, eventNoteFeedback, map[string]string{"helped": "N-0001", "star": star}, "agent")
		ev.At = at
		events = append(events, ev)
	}
	h.rankNotes(events, []store.Note{{ID: "N-0001", State: domain.NoteActive}}, at.Add(-time.Hour), at.Add(time.Hour))
	if len(h.TopHelped) != 1 || h.TopHelped[0].Helped != 2 || h.TopHelped[0].Starred != 1 {
		t.Errorf("top = %+v", h.TopHelped)
	}
}

// F-0824 crit. 8: an average kept under the rule of before the star is counted
// again, not served.
func TestAnAverageOfTheEarlierRuleIsNotServed(t *testing.T) {
	_, repo, _ := feedbackBackend(t)
	head, err := gitback.HeadSHA(repo)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := json.Marshal(ratingsCache{fmt.Sprintf("2 %s %d", head, store.EventsSize(repo)), map[string]noteRating{"N-0001": {Helped: 9}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(repo), ratingsFile), kept, 0o600); err != nil {
		t.Fatal(err)
	}
	all, err := noteRatings(repo, false)
	if err != nil || all["N-0001"].Helped != 0 {
		t.Errorf("served %+v, %v", all["N-0001"], err)
	}
}
