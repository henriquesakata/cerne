package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0592 crit. 2, 5, 6
func TestCompleteRef(t *testing.T) {
	projDir, repoDir := riskProject(t, []string{"code"}, "vitória", false, map[string]string{
		"internal/x/x.go": "package x\n", "internal/x/x_test.go": "package x\n\n// F-0001 crit. 1, 2\n"})
	t.Setenv("CERNE_ACTOR", "agent")
	gitRun(t, projDir, "checkout", "-q", "main") // the checkout is not the delivery's branch

	out, err := execCerne(t, "feature", "complete", "F-0001", "--ref", "nope", "--no-stamp", "--dir", projDir)
	if !errors.Is(err, gauntlet.ErrBadRef) || !strings.Contains(err.Error(), "ref not found: nope") {
		t.Fatalf("bad ref: err=%v out=%s", err, out)
	}
	if f, _ := store.LoadFeature(repoDir, "F-0001"); f.State != domain.StateInDevelopment {
		t.Fatalf("a bad ref moved the card to %s", f.State)
	}

	out, err = execCerne(t, "feature", "complete", "F-0001", "--ref", "feat/x", "--no-stamp", "--dir", projDir)
	if err != nil {
		t.Fatalf("complete --ref: %v\n%s", err, out)
	}
	if !strings.Contains(out, "F-0001: implemented → done (accepted as low risk:") {
		t.Errorf("the ref's delivery should be accepted as low risk:\n%s", out)
	}
	sha := strings.TrimSpace(gitIn(t, projDir, "rev-parse", "feat/x"))
	if ev := lastEventOfType(t, repoDir, "F-0001", "feature.accepted"); ev.Payload["risk_head"] != sha {
		t.Errorf("risk_head = %q, want the ref's sha %s", ev.Payload["risk_head"], sha)
	}
}

// F-0592 crit. 8
func TestOnlyCompleteTakesRef(t *testing.T) {
	projDir, _, _ := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	for _, verb := range []string{"approve", "start", "reject", "revert"} {
		if out, err := execCerne(t, "feature", verb, id, "--ref", "main", "--dir", projDir); err == nil || !strings.Contains(err.Error(), "unknown flag: --ref") {
			t.Errorf("%s --ref: err=%v out=%s", verb, err, out)
		}
	}
}
