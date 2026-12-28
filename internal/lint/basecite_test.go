package lint

import (
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// sameIDs is a project whose N-0001 and D-0001 are superseded, so any reader
// that took a base id of the same number for its own would say so.
func sameIDs(t *testing.T, spec string) string {
	t.Helper()
	dir, now := t.TempDir(), time.Now().UTC()
	for _, err := range []error{
		store.SaveNote(dir, store.Note{ID: "N-0001", Title: "old rule of here", State: domain.NoteSuperseded, SupersededBy: "N-0002", CreatedAt: now}),
		store.SaveDecision(dir, store.Decision{ID: "D-0001", Title: "old choice of here", State: domain.DecisionSuperseded, SupersededBy: "D-0002", CreatedAt: now, UpdatedAt: now}),
		store.SaveFeature(dir, store.Feature{ID: "F-0001", Title: "Card", State: domain.StateCandidate, Facets: []string{"code"}, CreatedAt: now, UpdatedAt: now}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	writeDoc(t, dir, "content/features/F-0001/spec.md", spec)
	return dir
}

func ruleFindings(t *testing.T, dir, rule string) []Finding {
	t.Helper()
	all, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []Finding
	for _, f := range all {
		if f.Rule == rule {
			out = append(out, f)
		}
	}
	return out
}

// F-0766 crit. 1
func TestBaseIDIsNotAMentionOfTheProjects(t *testing.T) {
	for _, spec := range []string{
		"the rule plat:N-0001 and plat:D-0001\n",
		"see [[plat:N-0001]] and [[plat:D-0001|the choice]]\n",
	} {
		if got := ruleFindings(t, sameIDs(t, spec), RuleRefToSuperseded); len(got) != 0 {
			t.Errorf("%q: %v", spec, got)
		}
	}
	for _, spec := range []string{"the rule N-0001\n", "Ver:N-0001\n", "regra: N-0001\n", "(N-0001)\n"} {
		if got := ruleFindings(t, sameIDs(t, spec), RuleRefToSuperseded); len(got) != 1 {
			t.Errorf("%q: want one finding, got %v", spec, got)
		}
	}
}

// F-0766 crit. 1 — a marker that lists a base id still clears the local one.
func TestAckListWithABaseID(t *testing.T) {
	dir := sameIDs(t, "N-0001 was the old one <!-- lint:ok-superseded plat:N-0009, N-0001 -->\n")
	if got := ruleFindings(t, dir, RuleRefToSuperseded); len(got) != 0 {
		t.Errorf("%v", got)
	}
	// ... and a marker for the base id clears nothing of the project.
	dir = sameIDs(t, "N-0001 is here <!-- lint:ok-superseded plat:N-0001 -->\n")
	if got := ruleFindings(t, dir, RuleRefToSuperseded); len(got) != 1 {
		t.Errorf("want one finding, got %v", got)
	}
}

// F-0766 crit. 1
func TestBaseIDInTheOtherLintReaders(t *testing.T) {
	if containsWord("closes plat:N-0001", "N-0001") {
		t.Error("learning note: a base id is the project's")
	}
	if got := HookCitations("see plat:N-0001 and rule 2 of plat:N-0003"); len(got) != 0 {
		t.Errorf("hook citations: %v", got)
	}
	if got := ParseTestMarks("x_test.go", "// plat:F-0001 crit. 1 and plat:B-0001"); len(got) != 0 {
		t.Errorf("criterion marks: %v", got)
	}
}

// F-0766 crit. 1: a swapped glossary term is reported line by line, and a line
// that cites the base's note of the same number is not one of them.
func TestBaseIDIsNotALineOfASwappedTerm(t *testing.T) {
	dir := sameIDs(t, "use N-0001 here\nand plat:N-0001 there\n")
	now := time.Now().UTC()
	for _, n := range []store.Note{
		{ID: "N-0001", Title: "old term", State: domain.NoteSuperseded, SupersededBy: "N-0002", Components: []string{domain.GlossaryComponent}, CreatedAt: now},
		{ID: "N-0002", Title: "new term", State: domain.NoteActive, Components: []string{domain.GlossaryComponent}, CreatedAt: now},
	} {
		if err := store.SaveNote(dir, n); err != nil {
			t.Fatal(err)
		}
	}
	got := ruleFindings(t, dir, RuleRefToSuperseded)
	if len(got) != 1 || got[0].Line != 1 {
		t.Errorf("want line 1 alone, got %v", got)
	}
}

// F-0766 crit. 1: the marker clears the project's mention; the base's id on an
// unmarked line is not a second one.
func TestBaseIDNeedsNoMarkerOfTheProjects(t *testing.T) {
	dir := sameIDs(t, "N-0001 is history <!-- lint:ok-superseded N-0001 -->\nplat:N-0001 holds\n")
	if got := ruleFindings(t, dir, RuleRefToSuperseded); len(got) != 0 {
		t.Errorf("%v", got)
	}
}

// F-0766 crit. 1: a delivered card that cites the base's decision keeps none
// of this project's in force.
func TestBaseIDKeepsNoDecisionAlive(t *testing.T) {
	dir, old := t.TempDir(), time.Now().UTC().Add(-400*24*time.Hour)
	for _, err := range []error{
		store.SaveFeature(dir, store.Feature{ID: "F-0001", Title: "Rejected", State: domain.StateRejected, CreatedAt: old, UpdatedAt: old}),
		store.SaveFeature(dir, store.Feature{ID: "F-0002", Title: "Delivered", State: domain.StateDone, CreatedAt: old, UpdatedAt: old}),
		store.SaveDecision(dir, store.Decision{ID: "D-0001", Title: "Old", State: domain.DecisionActive, Facets: []string{"code"}, CreatedAt: old, UpdatedAt: old}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	writeDoc(t, dir, "content/features/F-0001/spec.md", "follows D-0001\n")
	writeDoc(t, dir, "content/features/F-0002/spec.md", "follows plat:D-0001\n")
	if got := ruleFindings(t, dir, RuleStaleDecision); len(got) != 1 {
		t.Errorf("want D-0001 stale, got %v", got)
	}
}
