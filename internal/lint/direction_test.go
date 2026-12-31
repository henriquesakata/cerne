package lint

import (
	"os"
	"path/filepath"
	"slices"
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

// B-0190: a direction past 2,000 characters, as the session start prints it,
// asks the person to shorten it: the session start never cuts it.
func TestDirectionTooLongFindings(t *testing.T) {
	repo := t.TempDir()
	dir := store.Decision{ID: "D-0001", State: domain.DecisionActive, Components: []string{store.DirectionComponent}}
	other := store.Decision{ID: "D-0002", State: domain.DecisionActive}
	if err := os.MkdirAll(filepath.Join(repo, "content", "decisions"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, d := range []store.Decision{dir, other} {
		if err := store.SaveDecision(repo, d); err != nil {
			t.Fatal(err)
		}
	}
	write := func(id string, runes int) {
		body := "## Decision\n\n<!-- " + strings.Repeat("guidance ", 300) + "-->\n\n" + strings.Repeat("ã", runes) + "\n\n## Context\n\n" + strings.Repeat("y", 3000) + "\n"
		if err := os.WriteFile(filepath.Join(repo, "content", "decisions", id+".md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("D-0002", 5000) // not the direction
	write("D-0001", 2000)
	if got := DirectionTooLong(repo, ""); len(got) != 0 {
		t.Errorf("2,000 characters fit: %+v", got)
	}
	write("D-0001", 2001)
	got := DirectionTooLong(repo, "")
	if len(got) != 1 || got[0].Entity != "D-0001" || got[0].Rule != RuleDirectionTooLong || !strings.Contains(got[0].Detail, "2001 characters") || !strings.Contains(got[0].Detail, "cerne decision supersede D-0001") {
		t.Errorf("2,001 characters: %+v", got)
	}
	if Owner(RuleDirectionTooLong) != OwnerPerson || !Advisory(RuleDirectionTooLong) || !slices.Contains(RuleOrder, RuleDirectionTooLong) {
		t.Error("the person answers it, and it never fails the lint")
	}
}

// B-0190: what a project's module list and linked base add to the session rules
// comes out of the 2,000 characters.
func TestDirectionTooLongCountsTheProjectsRules(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "content", "decisions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "content", "decisions", "D-0001.md"), []byte("## Decision\n\n"+strings.Repeat("a", 1800)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveDecision(repo, store.Decision{ID: "D-0001", State: domain.DecisionActive, Components: []string{store.DirectionComponent}}); err != nil {
		t.Fatal(err)
	}
	if got := DirectionTooLong(repo, ""); len(got) != 0 {
		t.Errorf("a plain project takes 1,800 characters: %+v", got)
	}
	if got := DirectionTooLong(repo, "company-hub"); len(got) != 1 || !strings.Contains(got[0].Detail, "past 1765 ") {
		t.Errorf("with a linked base: %+v", got)
	}
	if err := store.SaveProject(repo, store.Project{Modules: []string{"backend", "frontend", "mobile", "billing", "reports", "gateway", "analytics", "documents", "notifications", "integrations"}}); err != nil {
		t.Fatal(err)
	}
	if got := DirectionTooLong(repo, ""); len(got) != 1 {
		t.Errorf("with ten modules: %+v", got)
	}
}
