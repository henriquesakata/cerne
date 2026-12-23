package app

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/tracker"
	"github.com/henriquesakata/cerne/internal/tracker/trackertest"
)

// F-0567: under [gates] approve = "tracker", the human's move of a linked
// issue to one of the tracker's approved_statuses is the approval, and
// `cerne mirror sync` records it.

// trackerApproveProject is a project mirrored on the fake tracker pub, whose
// record names approved ("" = none), under the approve gate given ("" = unset).
func trackerApproveProject(t *testing.T, gate, approved string) (repoDir, projDir string, pub *trackertest.Fake) {
	t.Helper()
	asHuman(t)
	repoDir, projDir, _ = newFeatureBackend(t)
	pub = &trackertest.Fake{Name: "pub"}
	mirrorProject(t, projDir, mirrorConf{approved: map[string]string{"pub": approved}}, pub)
	if gate != "" {
		if err := project.SetSettingValue(projDir, "gates.approve", project.ScopeProject, gate); err != nil {
			t.Fatal(err)
		}
	}
	return repoDir, projDir, pub
}

// linkedCandidate is candidate id, with an approvable spec (tagged unless
// untagged), linked to an outside issue on pub in status.
func linkedCandidate(t *testing.T, repoDir string, pub *trackertest.Fake, id, status string, untagged bool) tracker.Ref {
	t.Helper()
	r := pub.Open("Outside "+id, "Outside body", "")
	pub.Issues[r.ID].Status = status
	seedMirrored(t, repoDir, id, domain.StateCandidate, r, "spec.md")
	if !untagged {
		f := reload(t, repoDir, id)
		f.Facets, f.Components = []string{"code"}, []string{"mirror"}
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
		if _, err := gitback.CommitAndPush(repoDir, "tag "+id); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func syncOrFail(t *testing.T, repoDir, projDir string) MirrorSyncReport {
	t.Helper()
	rep, err := SyncMirror(repoDir, projDir)
	if err != nil {
		t.Fatalf("SyncMirror: %v", err)
	}
	return rep
}

// TestSyncApprovesLinkedCandidate: a candidate whose issue sits in an
// approval status (case ignored) is approved by the sync, marked tracker with
// the status the issue holds; a candidate whose issue is elsewhere is not.
// F-0567 crit. 4
func TestSyncApprovesLinkedCandidate(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Ready for Dev, Approved")
	linkedCandidate(t, repoDir, pub, "F-0001", "ready for dev", false)
	linkedCandidate(t, repoDir, pub, "F-0002", "Backlog", false)
	rep := syncOrFail(t, repoDir, projDir)
	if len(rep.Warnings) != 0 || len(rep.Approved) != 1 || rep.Approved[0] != "F-0001" {
		t.Fatalf("report approved %v, warnings %q; want [F-0001] and none", rep.Approved, rep.Warnings)
	}
	f := reload(t, repoDir, "F-0001")
	if f.State != domain.StateApproved || f.ApprovedVia != project.GateTracker || f.ApprovedStatus != "ready for dev" {
		t.Fatalf("F-0001 = %s via %q status %q, want approved via tracker in \"ready for dev\"", f.State, f.ApprovedVia, f.ApprovedStatus)
	}
	if g := reload(t, repoDir, "F-0002"); g.State != domain.StateCandidate {
		t.Fatalf("F-0002 = %s, want candidate", g.State)
	}
}

// TestSyncApproveImpedimentWarns: a card the approve check stops stays a
// candidate; every sync notes the card, the issue and the impediment, and the
// note fails no sync: the card waits for a person (critic 6).
// F-0567 crit. 6
func TestSyncApproveImpedimentWarns(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	r := linkedCandidate(t, repoDir, pub, "F-0001", "Approved", true)
	for range 2 {
		rep := syncOrFail(t, repoDir, projDir)
		if len(rep.Approved) != 0 || len(rep.Warnings) != 0 || len(rep.Notes) != 1 {
			t.Fatalf("report approved %v, warnings %q, notes %q; want none approved and one note (waiting for a person is no failure)", rep.Approved, rep.Warnings, rep.Notes)
		}
		w := rep.Notes[0]
		for _, want := range []string{"F-0001", r.ID, ImpedimentUntagged} {
			if !strings.Contains(w, want) {
				t.Fatalf("warning %q lacks %q", w, want)
			}
		}
		if f := reload(t, repoDir, "F-0001"); f.State != domain.StateCandidate {
			t.Fatalf("F-0001 = %s, want candidate", f.State)
		}
	}
}

// TestTrackerApprovalEventPayload: the approval event says it came from the
// tracker, with the issue and its status, beside the accepted bar; the actor
// is the human and the shell that ran the sync is recorded apart.
// F-0567 crit. 7
func TestTrackerApprovalEventPayload(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	r := linkedCandidate(t, repoDir, pub, "F-0001", "Approved", false)
	syncOrFail(t, repoDir, projDir)
	ev := lastEventOf(t, repoDir, "F-0001")
	if ev.Type != "feature.approved" || ev.Actor != "human" {
		t.Fatalf("event = %s by %s, want feature.approved by human", ev.Type, ev.Actor)
	}
	for k, want := range map[string]string{"via": project.GateTracker, "issue": r.ID, "status": "Approved", "recorded_by": EventActor()} {
		if ev.Payload[k] != want {
			t.Fatalf("payload[%s] = %q, want %q (payload %v)", k, ev.Payload[k], want, ev.Payload)
		}
	}
	if ev.Payload["bar"] == "" {
		t.Fatalf("payload lost the accepted bar: %v", ev.Payload)
	}
}

// TestSyncApprovesInAgentShell: the human act was the move on the tracker, so
// a sync run in an agent's shell records it just the same.
// F-0567 crit. 8
func TestSyncApprovesInAgentShell(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	linkedCandidate(t, repoDir, pub, "F-0001", "Approved", false)
	t.Setenv("CERNE_ACTOR", "agent")
	rep := syncOrFail(t, repoDir, projDir)
	if f := reload(t, repoDir, "F-0001"); f.State != domain.StateApproved || f.ApprovedVia != project.GateTracker || len(rep.Approved) != 1 {
		t.Fatalf("F-0001 = %s via %q (approved %v), want approved via tracker", f.State, f.ApprovedVia, rep.Approved)
	}
	if ev := lastEventOf(t, repoDir, "F-0001"); ev.Actor != "human" {
		t.Fatalf("actor = %s, want human", ev.Actor)
	}
}

// TestSyncUnchangedWithoutTrackerGate: with the gate anything but tracker, or
// with no approved_statuses, the sync approves nothing and warns nothing.
// F-0567 crit. 11
func TestSyncUnchangedWithoutTrackerGate(t *testing.T) {
	for _, tc := range []struct{ name, gate, approved string }{
		{"human", "", "Approved"},
		{"auto", project.GateAuto, "Approved"},
		{"no statuses", project.GateTracker, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoDir, projDir, pub := trackerApproveProject(t, tc.gate, tc.approved)
			linkedCandidate(t, repoDir, pub, "F-0001", "Approved", false)
			rep := syncOrFail(t, repoDir, projDir)
			if len(rep.Approved) != 0 || len(rep.Warnings) != 0 {
				t.Fatalf("report approved %v, warnings %q; want none", rep.Approved, rep.Warnings)
			}
			if f := reload(t, repoDir, "F-0001"); f.State != domain.StateCandidate {
				t.Fatalf("F-0001 = %s, want candidate", f.State)
			}
		})
	}
}

// cardsLinkedTo is every feature linked to url.
func cardsLinkedTo(t *testing.T, repoDir, url string) []store.Feature {
	t.Helper()
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.Feature
	for _, f := range all {
		if f.Mirror != nil && f.Mirror.URL == url {
			out = append(out, f)
		}
	}
	return out
}

// TestSyncCreatesApprovedCardFromIssue: an outside issue no card is linked to,
// already in an approval status, arrives as a card linked to it, titled by the
// issue, its spec carrying the issue's text; the approve check then holds it
// (no tag yet) with a warning, and once tagged the next sync approves it.
// F-0567 crit. 5
func TestSyncCreatesApprovedCardFromIssue(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	r := pub.Open("Export the report as CSV", "Finance needs the monthly report in CSV.", "")
	pub.Issues[r.ID].Status = "Approved"
	rep := syncOrFail(t, repoDir, projDir)
	cards := cardsLinkedTo(t, repoDir, r.URL)
	if len(cards) != 1 || len(rep.Ideas) != 0 || len(rep.Cards) != 1 || rep.Cards[0] != cards[0].ID {
		t.Fatalf("cards %v, report cards %v, ideas %v; want one card and no idea", cards, rep.Cards, rep.Ideas)
	}
	c := cards[0]
	if c.Title != "Export the report as CSV" || c.State != domain.StateCandidate || c.Mirror.ID != r.ID || c.Mirror.Title != "" {
		t.Fatalf("card = %+v (mirror %+v), want a candidate titled by the issue, linked, with no public text", c, c.Mirror)
	}
	spec, err := os.ReadFile(FeatureDocPath(repoDir, c.ID, "spec.md"))
	if err != nil || !strings.Contains(string(spec), "Finance needs the monthly report in CSV.") || !strings.Contains(string(spec), r.ID) || strings.Contains(string(spec), r.URL) {
		t.Fatalf("spec (err %v) lacks the issue's text and key, or holds its URL:\n%s", err, spec)
	}
	if len(rep.Warnings) != 0 || len(rep.Notes) != 1 || !strings.Contains(rep.Notes[0], ImpedimentUntagged) {
		t.Fatalf("warnings %q, notes %q; want no warning and the untagged impediment noted", rep.Warnings, rep.Notes)
	}
	c.Facets, c.Components = []string{"code"}, []string{"mirror"}
	if err := store.SaveFeature(repoDir, c); err != nil {
		t.Fatal(err)
	}
	writeApprovableSpec(t, repoDir, c.ID)
	if rep := syncOrFail(t, repoDir, projDir); len(rep.Approved) != 1 || rep.Approved[0] != c.ID {
		t.Fatalf("second sync approved %v (warnings %q), want [%s]", rep.Approved, rep.Warnings, c.ID)
	}
}

// TestSyncCardKeepsLongIssueTitle: an approved issue whose title passes 80
// runes becomes a card with the whole title, never cut with "…".
// B-0108
func TestSyncCardKeepsLongIssueTitle(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	title := "Export the monthly finance report as CSV with one column per cost center and the totals per quarter"
	r := pub.Open(title, "Finance needs it.", "")
	pub.Issues[r.ID].Status = "Approved"
	syncOrFail(t, repoDir, projDir)
	cards := cardsLinkedTo(t, repoDir, r.URL)
	if len(cards) != 1 || cards[0].Title != title {
		t.Fatalf("cards = %+v, want one card titled %q", cards, title)
	}
}

// writeApprovableSpec replaces id's spec with one the approve check passes.
func writeApprovableSpec(t *testing.T, repoDir, id string) {
	t.Helper()
	body := "---\ncerne_id: " + id + "\n---\n\n# Doc\n\n## Conteúdo real\n\nCorpo real do documento, não um stub.\n" + testBarTail
	if err := os.WriteFile(FeatureDocPath(repoDir, id, "spec.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "spec "+id); err != nil {
		t.Fatal(err)
	}
}

// TestSyncIssueOtherStatusStaysIdea: an outside issue in any other status
// still arrives as an idea, as before the tracker gate.
// F-0567 crit. 5
func TestSyncIssueOtherStatusStaysIdea(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	r := pub.Open("Not yet", "Body", "")
	pub.Issues[r.ID].Status = "Backlog"
	rep := syncOrFail(t, repoDir, projDir)
	if _, ok := ideaByURL(t, repoDir, r.URL); !ok || len(rep.Cards) != 0 || len(cardsLinkedTo(t, repoDir, r.URL)) != 0 {
		t.Fatalf("issue in Backlog: idea %v, cards %v; want an idea and no card", ok, rep.Cards)
	}
}

// TestSyncTwiceNoDuplicateCard: the issue's URL is the key, so a second sync
// creates no second card and no idea for it.
// F-0567 crit. 6
func TestSyncTwiceNoDuplicateCard(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	r := pub.Open("Approved outside", "Body", "")
	pub.Issues[r.ID].Status = "Approved"
	syncOrFail(t, repoDir, projDir)
	rep := syncOrFail(t, repoDir, projDir)
	if n := len(cardsLinkedTo(t, repoDir, r.URL)); n != 1 || len(rep.Cards) != 0 || len(rep.Ideas) != 0 {
		t.Fatalf("after two syncs: %d card(s), second sync cards %v ideas %v; want 1, none, none", n, rep.Cards, rep.Ideas)
	}
	if _, ok := ideaByURL(t, repoDir, r.URL); ok {
		t.Fatal("the issue also became an idea")
	}
}

// TestNextStepTrackerGate: under the tracker gate the next step of a linked
// candidate is the human's move on the tracker, then the sync; a candidate
// with no issue still waits for the approve typed by a person.
// F-0567 crit. 7
func TestNextStepTrackerGate(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Ready for Dev, Approved")
	r := linkedCandidate(t, repoDir, pub, "F-0001", "Backlog", false)
	s, err := NextStep(repoDir, projDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{r.ID, "Ready for Dev, Approved", "cerne mirror sync"} {
		if s.Actor != ActorHuman || !strings.Contains(s.Step, want) || strings.Contains(s.Step, "cerne feature approve") {
			t.Fatalf("next = %+v, want the human's move on the tracker naming %q", s, want)
		}
	}
	seedFeatureInState(t, repoDir, "F-0002", domain.StateCandidate, "spec.md")
	g := reload(t, repoDir, "F-0002")
	g.Facets = []string{"code"}
	if err := store.SaveFeature(repoDir, g); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "tag F-0002"); err != nil {
		t.Fatal(err)
	}
	if s, err := NextStep(repoDir, projDir, "F-0002"); err != nil || !strings.Contains(s.Step, "cerne feature approve F-0002") {
		t.Fatalf("next F-0002 = %+v (%v), want the typed approve", s, err)
	}
}

// TestSyncRevertedApprovalHolds: a person's revert of an approval sticks: the
// sync does not approve the card again while its issue stays in an approval
// status, and approves it after it sees the issue leave and come back
// (critic 1).
// F-0567 crit. 4
func TestSyncRevertedApprovalHolds(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	r := linkedCandidate(t, repoDir, pub, "F-0001", "Approved", false)
	syncOrFail(t, repoDir, projDir)
	if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionRevert, "", "rework the spec", nil); err != nil {
		t.Fatalf("revert: %v", err)
	}
	if f := reload(t, repoDir, "F-0001"); f.State != domain.StateCandidate || !f.ApprovalHeld {
		t.Fatalf("after revert F-0001 = %s held %v, want candidate held", f.State, f.ApprovalHeld)
	}
	rep := syncOrFail(t, repoDir, projDir)
	if f := reload(t, repoDir, "F-0001"); f.State != domain.StateCandidate || len(rep.Approved) != 0 || len(rep.Notes) != 1 || !strings.Contains(rep.Notes[0], r.ID) {
		t.Fatalf("issue still Approved: F-0001 = %s, approved %v, notes %q; want candidate and one note naming the issue", f.State, rep.Approved, rep.Notes)
	}
	pub.Issues[r.ID].Status = "Backlog"
	syncOrFail(t, repoDir, projDir)
	if f := reload(t, repoDir, "F-0001"); f.State != domain.StateCandidate || f.ApprovalHeld {
		t.Fatalf("issue left: F-0001 = %s held %v, want candidate no longer held", f.State, f.ApprovalHeld)
	}
	pub.Issues[r.ID].Status = "Approved"
	if rep := syncOrFail(t, repoDir, projDir); len(rep.Approved) != 1 || reload(t, repoDir, "F-0001").State != domain.StateApproved {
		t.Fatalf("issue back in Approved: approved %v, want F-0001 approved again", rep.Approved)
	}
}

// An agent's revert of a tracker approval holds it too: the next sync must not
// approve the card the agent just sent back.
// F-0712 crit. 5
func TestSyncAgentRevertedApprovalHolds(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	linkedCandidate(t, repoDir, pub, "F-0001", "Approved", false)
	syncOrFail(t, repoDir, projDir)
	asActor(t, "agent")
	if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionRevert, "", "rework the spec", nil); err != nil {
		t.Fatalf("revert as agent: %v", err)
	}
	if f := reload(t, repoDir, "F-0001"); f.State != domain.StateCandidate || !f.ApprovalHeld {
		t.Fatalf("after revert F-0001 = %s held %v, want candidate held", f.State, f.ApprovalHeld)
	}
	rep := syncOrFail(t, repoDir, projDir)
	if f := reload(t, repoDir, "F-0001"); f.State != domain.StateCandidate || len(rep.Approved) != 0 {
		t.Fatalf("after sync F-0001 = %s, approved %v, want still candidate", f.State, rep.Approved)
	}
}

// TestNextStepTrackerGateWithoutStatuses: under the tracker gate, a linked
// card whose tracker names no approval status cannot be approved by the sync,
// so the next step is the person's typed approve (critic 5).
// F-0567 crit. 11
func TestNextStepTrackerGateWithoutStatuses(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "")
	linkedCandidate(t, repoDir, pub, "F-0001", "Backlog", false)
	if s, err := NextStep(repoDir, projDir, "F-0001"); err != nil || !strings.Contains(s.Step, "cerne feature approve F-0001") {
		t.Fatalf("next = %+v (%v), want the typed approve", s, err)
	}
}

// TestImportMirrorLeavesApprovedIssue: the quick import cerne ui runs every few
// seconds brings a new issue as an idea, but leaves one already in an approval
// status to the full sync, so it arrives as an approved card and not as an idea.
// B-0157
func TestImportMirrorLeavesApprovedIssue(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	ready := pub.Open("Export the board as CSV", "Steps", "")
	pub.Issues[ready.ID].Status = "Approved"
	pub.Open("Crash on start", "Steps", "")
	rep, err := ImportMirror(repoDir, projDir)
	if err != nil {
		t.Fatalf("ImportMirror: %v", err)
	}
	if len(rep.Ideas) != 1 || len(rep.Cards) != 0 || rep.Trackers[0].Imported != 1 {
		t.Fatalf("quick import = %+v, want the open issue as the only idea and no card", rep)
	}
	if full := syncOrFail(t, repoDir, projDir); len(full.Cards) != 1 || len(full.Ideas) != 0 {
		t.Fatalf("full sync = %+v, want the approved issue as a card", full)
	}
}
