package lint

import (
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0749 crit. 11: a decision newer than the last check of the direction asks
// the person to read it again; a draft and a retired decision ask nothing.
func TestDirectionFindings(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }
	at := day(10)
	dir := store.Decision{ID: "D-0001", State: domain.DecisionActive, Components: []string{store.DirectionComponent}, CreatedAt: day(1), ReviewedAt: &at}
	old := store.Decision{ID: "D-0002", State: domain.DecisionActive, CreatedAt: day(9)}
	fresh := store.Decision{ID: "D-0003", State: domain.DecisionActive, CreatedAt: day(11)}
	gone := store.Decision{ID: "D-0004", State: domain.DecisionRetired, CreatedAt: day(12)}
	draft, byAgent, second := dir, dir, dir
	draft.ReviewedAt = nil
	byAgent.Review = &store.Review{At: at, Agent: true}
	second.ID, second.ReviewedAt = "D-0005", nil

	for name, c := range map[string]struct {
		in   []store.Decision
		want string
	}{
		"up to date":          {[]store.Decision{dir, old, gone}, ""},
		"a newer decision":    {[]store.Decision{dir, old, fresh, gone}, "confirmed on 2026-12-10, before D-0003 —"},
		"a draft":             {[]store.Decision{draft, fresh}, ""},
		"checked by an agent": {[]store.Decision{byAgent, fresh}, ""},
		"no direction":        {[]store.Decision{old, fresh}, ""},
		"two directions":      {[]store.Decision{dir, second}, "D-0001 and D-0005 are both the direction"},
	} {
		got := directionFindings(c.in)
		if c.want == "" && len(got) > 0 || c.want != "" && (len(got) != 1 || !strings.Contains(got[0].Detail, c.want)) {
			t.Errorf("%s: %+v, want %q", name, got, c.want)
		}
	}
	if Owner(RuleDirectionBehind) != OwnerPerson || !Advisory(RuleDirectionBehind) {
		t.Error("the person answers it, and it never fails the lint")
	}
}
