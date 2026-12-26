package app

import (
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0754 crit. 12: the checks of the rules that helped most come first, in the
// places the checks already had; a stale one and the other kinds do not move.
func TestDreamCheckOrder(t *testing.T) {
	repo := t.TempDir()
	for card, helped := range map[string]string{"F-0001": "N-0002,N-0003", "F-0002": "N-0003"} {
		ev := domain.NewEvent(card, eventNoteFeedback, map[string]string{"helped": helped}, "agent")
		ev.At = time.Now()
		if err := store.AppendEvent(repo, ev); err != nil {
			t.Fatal(err)
		}
	}
	view := func(kind, target, stale string) DreamView {
		return DreamView{DreamProposal: store.DreamProposal{Kind: kind, Target: target}, StaleWhy: stale}
	}
	views := []DreamView{view("check", "N-0001", ""), view("retire", "N-0009", ""), view("check", "N-0002", ""), view("check", "N-0003", ""), view("check", "N-0003", "note-changed")}
	orderDreamChecks(repo, views)
	var got []string
	for _, v := range views {
		got = append(got, v.Target)
	}
	if s := strings.Join(got, " "); s != "N-0003 N-0009 N-0002 N-0001 N-0003" {
		t.Errorf("order = %s", s)
	}
	if views[0].Helped != 2 || views[2].Helped != 1 || views[3].Helped != 0 {
		t.Errorf("helped = %d %d %d", views[0].Helped, views[2].Helped, views[3].Helped)
	}
}
