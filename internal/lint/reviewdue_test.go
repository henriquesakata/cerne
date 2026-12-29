package lint

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var rdNow = time.Date(2027, 7, 1, 12, 0, 0, 0, time.UTC)

func rdAgo(days int) time.Time { return rdNow.Add(-time.Duration(days) * 24 * time.Hour) }

func rdNote(id string, created int, durable bool, rv *store.Review) store.Note {
	return store.Note{ID: id, Title: id, State: domain.NoteActive, Durable: durable, Review: rv, CreatedAt: rdAgo(created), UpdatedAt: rdAgo(created)}
}

func rdRunbook(id string, created int, rv *store.Review) store.Runbook {
	return store.Runbook{ID: id, Title: id, State: domain.RunbookActive, Review: rv, CreatedAt: rdAgo(created), UpdatedAt: rdAgo(created)}
}

// rdReview is a review `days` ago over the content written for id by writeDoc.
func rdReview(t *testing.T, dir, kind, id string, days int) *store.Review {
	t.Helper()
	h, err := store.ReviewContentHash(dir, kind, id)
	if err != nil {
		t.Fatal(err)
	}
	return &store.Review{At: rdAgo(days), By: "human", ContentHash: h}
}

func rdFindings(t *testing.T, dir string, ds []store.Decision, ns []store.Note, rs []store.Runbook) map[string]string {
	t.Helper()
	got, err := reviewDue(dir, ds, ns, rs, 0, rdNow)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range got {
		if f.Rule != RuleReviewDue {
			t.Fatalf("rule = %q, want %q", f.Rule, RuleReviewDue)
		}
		out[f.Entity] += f.Detail + "\n"
	}
	return out
}

// F-0578 crit. 4: an active note or runbook past the window (from its last
// review, or from its creation when never reviewed) is flagged with the id, the
// last review date (or "never reviewed") and the keep command.
func TestReviewDueFlagsWhatPassedTheWindow(t *testing.T) {
	dir := t.TempDir()
	writeDoc(t, dir, "content/notes/N-0001.md", "a")
	writeDoc(t, dir, "content/notes/N-0002.md", "b")
	writeDoc(t, dir, "content/runbooks/RB-0001.md", "c")
	writeDoc(t, dir, "content/notes/N-0003.md", "d")
	got := rdFindings(t, dir, nil,
		[]store.Note{rdNote("N-0001", 400, false, rdReview(t, dir, "note", "N-0001", 200)), rdNote("N-0002", 400, false, rdReview(t, dir, "note", "N-0002", 10)), rdNote("N-0003", 400, false, nil)},
		[]store.Runbook{rdRunbook("RB-0001", 400, nil)})
	d1 := got["N-0001"]
	if !strings.Contains(d1, "last reviewed "+rdAgo(200).Format(time.DateOnly)) || !strings.Contains(d1, "cerne note keep N-0001") {
		t.Errorf("N-0001 finding = %q, want the last review date and the keep command", d1)
	}
	if _, ok := got["N-0002"]; ok {
		t.Errorf("N-0002 was reviewed 10 days ago, flagged: %q", got["N-0002"])
	}
	if d := got["N-0003"]; !strings.Contains(d, "never reviewed") || !strings.Contains(d, "cerne note keep N-0003") {
		t.Errorf("N-0003 finding = %q", d)
	}
	if d := got["RB-0001"]; !strings.Contains(d, "never reviewed") || !strings.Contains(d, "cerne runbook keep RB-0001") {
		t.Errorf("RB-0001 finding = %q", d)
	}
}

// F-0578 crit. 5: content changed after the last review is flagged on a note,
// a runbook and a decision, and says so.
func TestReviewDueFlagsContentChangedAfterReview(t *testing.T) {
	dir := t.TempDir()
	writeDoc(t, dir, "content/notes/N-0001.md", "a")
	writeDoc(t, dir, "content/runbooks/RB-0001.md", "b")
	writeDoc(t, dir, "content/decisions/D-0001.md", "c")
	n := rdNote("N-0001", 400, false, rdReview(t, dir, "note", "N-0001", 5))
	rb := rdRunbook("RB-0001", 400, rdReview(t, dir, "runbook", "RB-0001", 5))
	d := store.Decision{ID: "D-0001", State: domain.DecisionActive, Review: rdReview(t, dir, "decision", "D-0001", 5), CreatedAt: rdAgo(400)}
	if got := rdFindings(t, dir, []store.Decision{d}, []store.Note{n}, []store.Runbook{rb}); len(got) != 0 {
		t.Fatalf("unchanged content flagged: %v", got)
	}
	writeDoc(t, dir, "content/notes/N-0001.md", "a changed")
	writeDoc(t, dir, "content/runbooks/RB-0001.md", "b changed")
	writeDoc(t, dir, "content/decisions/D-0001.md", "c changed")
	if err := store.AppendErrata(dir, "D-0001", "x", "u", rdAgo(1)); err != nil { // errata also count
		t.Fatal(err)
	}
	got := rdFindings(t, dir, []store.Decision{d}, []store.Note{n}, []store.Runbook{rb})
	for id, keep := range map[string]string{"N-0001": "cerne note keep", "RB-0001": "cerne runbook keep", "D-0001": "cerne decision keep"} {
		if !strings.Contains(got[id], "changed after its last review") || !strings.Contains(got[id], keep+" "+id) {
			t.Errorf("%s finding = %q, want 'changed after its last review' and the keep command", id, got[id])
		}
	}
	// errata alone move the hash too
	writeDoc(t, dir, "content/decisions/D-0001.md", "c")
	if got := rdFindings(t, dir, []store.Decision{d}, nil, nil); !strings.Contains(got["D-0001"], "changed") {
		t.Errorf("errata after review not flagged: %v", got)
	}
}

// F-0578 crit. 6: a never-reviewed entity counts its window from the rule's
// entry day, not from its creation.
func TestReviewDueCountsFromTheRuleEntry(t *testing.T) {
	dir := t.TempDir()
	n := rdNote("N-0001", 1000, false, nil)
	run := func(now time.Time) int {
		got, err := reviewDue(dir, nil, []store.Note{n}, nil, 0, now)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	if run(reviewDueSince.Add(179*24*time.Hour)) != 0 {
		t.Error("flagged inside the window counted from the rule's entry")
	}
	if run(reviewDueSince.Add(181*24*time.Hour)) != 1 {
		t.Error("not flagged past the window counted from the rule's entry")
	}
}

// F-0578 crit. 7: advisory, in the report order, ranked, and wired into the
// pass; the entities stay as they were.
func TestReviewDueIsAdvisoryAndWired(t *testing.T) {
	if !Advisory(RuleReviewDue) {
		t.Fatal("review-due must be advisory")
	}
	if !slices.Contains(RuleOrder, RuleReviewDue) {
		t.Fatalf("review-due missing from RuleOrder")
	}
	for rank, rule := range RuleOrder {
		if got, ok := ruleRank[rule]; !ok || got != rank {
			t.Errorf("ruleRank[%s] = %d (present %v), want %d", rule, got, ok, rank)
		}
	}
	dir := t.TempDir()
	n := rdNote("N-0001", 1000, false, nil)
	n.CreatedAt = time.Now().Add(-1000 * 24 * time.Hour)
	if err := store.SaveNote(dir, n); err != nil {
		t.Fatal(err)
	}
	// reviewDueSince is a past date, so a note never reviewed is flagged once
	// the window has passed since it: shift is not needed with a long-ago review.
	n.Review = &store.Review{At: time.Now().Add(-400 * 24 * time.Hour), By: "human"}
	if err := store.SaveNote(dir, n); err != nil {
		t.Fatal(err)
	}
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(findings, func(f Finding) bool { return f.Rule == RuleReviewDue && f.Entity == "N-0001" }) {
		t.Fatalf("Run did not report review-due for N-0001: %+v", findings)
	}
	if after, _ := store.LoadNote(dir, "N-0001"); after.State != domain.NoteActive {
		t.Fatalf("state = %s, want active", after.State)
	}
}

// F-0578 crit. 8: a durable note stays out of the age warning, but not out of
// the content-changed one.
func TestReviewDueSkipsDurableNotesByAge(t *testing.T) {
	dir := t.TempDir()
	writeDoc(t, dir, "content/notes/N-0001.md", "a")
	n := rdNote("N-0001", 1000, true, rdReview(t, dir, "note", "N-0001", 300))
	if got := rdFindings(t, dir, nil, []store.Note{n}, nil); len(got) != 0 {
		t.Fatalf("durable note flagged by age: %v", got)
	}
	writeDoc(t, dir, "content/notes/N-0001.md", "a changed")
	if got := rdFindings(t, dir, nil, []store.Note{n}, nil); !strings.Contains(got["N-0001"], "changed") {
		t.Fatalf("durable note with changed content not flagged: %v", got)
	}
}

// reviewDue is both halves of the rule, as RunBases joins them.
func reviewDue(dir string, ds []store.Decision, ns []store.Note, rs []store.Runbook, days int, now time.Time) ([]Finding, error) {
	changed, err := reviewChangedFindings(dir, ds, ns, rs)
	return append(reviewAgeFindings(ds, ns, rs, days, now), changed...), err
}
