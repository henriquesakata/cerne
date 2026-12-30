package lint

import (
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0797 crit. 5: the key frees a standard feature only, never a bug or a task
// spec that names the level, nor an epic.
func TestPlanKeyWaivesOnlyAStandardFeature(t *testing.T) {
	gates := project.GatesConfig{Plan: "advanced"}
	spec := []byte("# t\n\n**Level:** standard\n")
	repo := t.TempDir()
	for id, want := range map[string]bool{"F-0001": true, "E-0001": false, "B-0001": false, "T-0001": false} {
		if got := PlanKeyWaives(repo, id, spec, gates); got != want {
			t.Errorf("%s: waived = %v, want %v", id, got, want)
		}
	}
}
