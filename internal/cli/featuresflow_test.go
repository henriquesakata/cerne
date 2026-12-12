package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0589 crit. 6, 9, 5: with features.enabled off the four card-creating
// commands refuse, naming the key and the command that turns it on, and write
// nothing; turned on again they work, and show still finds a feature that
// existed before.
func TestFeaturesDisabledRefusesCardCreation(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, repoDir := setupProject(t)
	if out, err := execCerne(t, "feature", "new", "Antiga", "--context", "existia", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"feature", "new", "Nova", "--context", "x"},
		{"epic", "new", "Nova", "--context", "x"},
		{"task", "new", "Nova", "--context", "x", "--parent", "F-0001"},
		{"bug", "new", "Nova", "--context", "x"},
	} {
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if !errors.Is(err, app.ErrFeaturesDisabled) { // F-0589 crit. 6
			t.Errorf("%v: err = %v (%s), want ErrFeaturesDisabled", args, err, out)
			continue
		}
		if !strings.Contains(err.Error(), "features.enabled") || !strings.Contains(err.Error(), "cerne settings set features.enabled true --scope project") {
			t.Errorf("%v: message %q must name the key and the command that turns it on", args, err)
		}
	}
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil || len(feats) != 1 { // nothing written
		t.Fatalf("features = %d (%v), want only the old one", len(feats), err)
	}
	if out, err := execCerne(t, "show", "F-0001", "--dir", projDir); err != nil || !strings.Contains(out, "Antiga") { // crit. 5
		t.Errorf("show with the flow off: %v\n%s", err, out)
	}
	if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "feature", "new", "Nova", "--context", "x", "--dir", projDir); err != nil { // crit. 9
		t.Errorf("feature new after turning the flow on: %v\n%s", err, out)
	}
}

// F-0589 crit. 6: promoting an idea or a pending mints a card too, so both
// refuse with the same error, write nothing and leave the source untouched;
// the message names the key even before --context or a title is checked.
func TestFeaturesDisabledRefusesPromote(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, repoDir := setupProject(t)
	newOriginFeature(t, projDir, "Origem")
	ideaCmd(t, projDir, "new", "Uma ideia")
	pendingNew(t, projDir, "Um debito", "--from", "F-0001")
	if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"idea", "promote", "I-0001", "--allow-incomplete"},
		{"pending", "promote", "P-0001", "--as", "feature"},
		{"pending", "promote", "P-0001", "--as", "task"},
		{"feature", "new"}, // no title, no context: the remedy still comes first
	} {
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if !errors.Is(err, app.ErrFeaturesDisabled) {
			t.Errorf("%v: err = %v (%s), want ErrFeaturesDisabled", args, err, out)
		}
	}
	if feats, err := store.LoadAllFeatures(repoDir); err != nil || len(feats) != 1 {
		t.Errorf("features = %d (%v), want only the origin", len(feats), err)
	}
	if i, err := store.LoadIdea(repoDir, "I-0001"); err != nil || i.PromotedTo != "" {
		t.Errorf("idea after refusal = %+v (%v), want untouched", i, err)
	}
}
