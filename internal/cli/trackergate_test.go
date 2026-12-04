package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/tracker/trackertest"
)

// setApproveGate writes [gates] approve in the project's .cernerc.
func setApproveGate(t *testing.T, projDir, v string) {
	t.Helper()
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	cfg.Gates.Approve = v
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
}

// TestApproveTypedByAgentRefusedUnderTracker: under approve = "tracker" the
// approval comes from the tracker; an agent typing the approve is refused
// exactly as under the human gate.
// F-0567 crit. 9
func TestApproveTypedByAgentRefusedUnderTracker(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := seedBarlessCandidate(t, projDir, repoDir)
	setGauntlet(t, projDir, "off")
	setApproveGate(t, projDir, project.GateTracker)
	t.Setenv("CERNE_ACTOR", "agent")
	if _, err := execCerne(t, "feature", "approve", id, "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
		t.Fatalf("agent approve under tracker: err = %v, want ErrHumanGate", err)
	}
	if f, _ := store.LoadFeature(repoDir, id); f.State != domain.StateCandidate {
		t.Fatalf("state = %s, want candidate", f.State)
	}
}

// TestApproveTypedByHumanUnderTracker: a person typing the approve still
// approves under approve = "tracker" (a card linked to no issue), with no
// tracker mark.
// F-0567 crit. 9
func TestApproveTypedByHumanUnderTracker(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := seedBarlessCandidate(t, projDir, repoDir)
	setGauntlet(t, projDir, "off")
	setApproveGate(t, projDir, project.GateTracker)
	if out, err := execCerne(t, "feature", "approve", id, "--dir", projDir); err != nil {
		t.Fatalf("human approve under tracker: %v\n%s", err, out)
	}
	f, _ := store.LoadFeature(repoDir, id)
	if f.State != domain.StateApproved || f.ApprovedVia != "" {
		t.Fatalf("state = %s via %q, want approved with no mark", f.State, f.ApprovedVia)
	}
}

// TestShowApprovedOnTracker: a card the sync approved from its Jira issue
// says so, with the issue key and the status it held.
// F-0567 crit. 7
func TestShowApprovedOnTracker(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	f := store.Feature{ID: "F-0001", Title: "From Jira", State: domain.StateApproved, ApprovedVia: project.GateTracker, ApprovedStatus: "Ready for Dev",
		Mirror: &store.MirrorRef{Tracker: "jira", Kind: "jira", ID: "PROJ-12", URL: "https://acme.atlassian.net/browse/PROJ-12"}}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	out, err := execCerne(t, "show", "F-0001", "--dir", projDir)
	if err != nil || !strings.Contains(out, "\napproved: in Jira (PROJ-12, Ready for Dev)\n") || strings.Contains(out, "automatically") {
		t.Fatalf("show = %v\n%s\nwant the approval from Jira", err, out)
	}
}

// TestMirrorSyncPrintsPromoted: the sync prints one line per idea it
// promoted, with the idea, the card and the issue, before the approved lines.
// F-0570 crit. 3
func TestMirrorSyncPrintsPromoted(t *testing.T) {
	pub := &trackertest.Fake{Name: "pub"}
	projDir, repoDir := mirrorCLIProject(t, pub)
	setGauntlet(t, projDir, "off") // SaveConfig drops [mirror]: the registry writes go after it
	for k, v := range map[string]any{
		"mirror.trackers": []any{map[string]any{"name": "pub", "kind": "fake", "url": "https://fake.test/o/pub", "approved_statuses": "Approved"}},
		"mirror.enabled":  true,
		"gates.approve":   project.GateTracker,
	} {
		if err := project.SetSettingValue(projDir, k, project.ScopeProject, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	id := seedBarlessCandidate(t, projDir, repoDir)
	mustCerne(t, "feature", "mirror", id, "--title", "Public title", "--summary", "Public summary.", "--dir", projDir)
	idea := pub.Open("Export the report as CSV", "Finance needs it.", "")
	pub.Issues[idea.ID].Status = "Backlog"
	mustCerne(t, "mirror", "sync", "--dir", projDir)
	pub.Issues["1"].Status, pub.Issues[idea.ID].Status = "Approved", "Approved"

	out, _ := execCerne(t, "mirror", "sync", "--dir", projDir)
	promoted := "promoted I-0001 to F-0002 from " + idea.URL
	approved := "approved " + id + " from pub 1 (Approved)"
	p, a := strings.Index(out, promoted), strings.Index(out, approved)
	if p < 0 || a < 0 || p > a {
		t.Fatalf("output lacks %q before %q:\n%s", promoted, approved, out)
	}
}
