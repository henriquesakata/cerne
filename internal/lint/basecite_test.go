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
