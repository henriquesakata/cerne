package app

import (
	"errors"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0663 crit. 2, 3, 5
func TestSetEntitySkillPromotesDemotesAndRefuses(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "human")
	repoDir, projDir, _ := newFeatureBackend(t)
	n1, err := CreateNote(repoDir, projDir, "Nota um", "corpo", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	n2, err := CreateNote(repoDir, projDir, "Nota dois", "corpo", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := CreateRunbook(repoDir, projDir, "Runbook", "corpo")
	if err != nil {
		t.Fatal(err)
	}

	if err := SetEntitySkill(repoDir, projDir, n1.ID, "Tag a release"); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.LoadNote(repoDir, n1.ID); got.Skill != "Tag a release" {
		t.Fatalf("note skill = %q", got.Skill)
	}
	if err := SetEntitySkill(repoDir, projDir, rb.ID, "Ship runbook"); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.LoadRunbook(repoDir, rb.ID); got.Skill != "Ship runbook" {
		t.Fatalf("runbook skill = %q", got.Skill)
	}
	// same name on the same entity: no-op; a name another entity holds: refused
	if err := SetEntitySkill(repoDir, projDir, n1.ID, "Tag a release"); err != nil {
		t.Fatalf("repeat: %v", err)
	}
	if err := SetEntitySkill(repoDir, projDir, n2.ID, "tag-a-release!"); !errors.Is(err, ErrSkillNameTaken) {
		t.Fatalf("taken name: %v, want ErrSkillNameTaken", err)
	}
	// features and unknown ids are not promotable
	if err := SetEntitySkill(repoDir, projDir, "F-0001", "x"); !errors.Is(err, ErrSkillEntity) {
		t.Fatalf("feature: %v, want ErrSkillEntity", err)
	}
	if err := SetEntitySkill(repoDir, projDir, "N-9999", "x"); !errors.Is(err, ErrSkillEntity) {
		t.Fatalf("unknown: %v, want ErrSkillEntity", err)
	}
	// an invalid name is refused and leaves the entity as it was
	if err := SetEntitySkill(repoDir, projDir, n2.ID, "!!!"); err == nil {
		t.Fatal("empty slug accepted")
	}
	// superseded notes are not promotable
	if _, err := TransitionNote(repoDir, projDir, n2.ID, "", "no longer"); err != nil {
		t.Fatal(err)
	}
	if err := SetEntitySkill(repoDir, projDir, n2.ID, "Other"); !errors.Is(err, ErrSkillEntity) {
		t.Fatalf("inactive: %v, want ErrSkillEntity", err)
	}
	// demote clears the name; the name becomes free again
	if err := SetEntitySkill(repoDir, projDir, n1.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.LoadNote(repoDir, n1.ID); got.Skill != "" {
		t.Fatalf("after demote skill = %q", got.Skill)
	}
}
