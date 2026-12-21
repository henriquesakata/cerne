package lint

import (
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0699 crit. 10: an active caveat past its review date is an advisory
// overdue-caveat finding; one still in date, or closed, is not.
func TestLintOverdueCaveat(t *testing.T) {
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	cs := []store.Caveat{
		{ID: "CV-0001", Gist: "late", Until: "2026-12-20", State: domain.CaveatActive},
		{ID: "CV-0002", Gist: "today", Until: "2026-12-21", State: domain.CaveatActive},
		{ID: "CV-0003", Gist: "closed late", Until: "2026-12-01", State: domain.CaveatResolved},
		{ID: "CV-0004", Gist: "dropped late", Until: "2026-12-01", State: domain.CaveatDropped},
	}
	got := overdueCaveatFindings(cs, now)
	if len(got) != 1 {
		t.Fatalf("findings = %+v, want only CV-0001", got)
	}
	f := got[0]
	if f.Rule != RuleOverdueCaveat || f.Entity != "CV-0001" || !Advisory(f.Rule) || Blocking(f) {
		t.Fatalf("finding = %+v, want an advisory overdue-caveat on CV-0001", f)
	}
	for _, want := range []string{"2026-12-20", "cerne caveat done CV-0001", "cerne caveat extend CV-0001"} {
		if !contains(f.Detail, want) {
			t.Errorf("detail %q lacks %q", f.Detail, want)
		}
	}
}

// F-0699 crit. 10: RunConfig loads the caveats, so 'cerne lint' reports it.
func TestRunOverdueCaveat(t *testing.T) {
	repo := t.TempDir()
	if err := store.SaveCaveat(repo, store.Caveat{ID: "CV-0001", Gist: "late", Until: "2020-01-01", State: domain.CaveatActive}); err != nil {
		t.Fatal(err)
	}
	fs, err := Run(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fs {
		if f.Rule == RuleOverdueCaveat && f.Entity == "CV-0001" {
			return
		}
	}
	t.Fatalf("no overdue-caveat in %+v", fs)
}
