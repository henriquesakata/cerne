package app

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/tracker"
	"github.com/henriquesakata/cerne/internal/tracker/trackertest"
)

// F-0570: under [gates] approve = "tracker", an idea whose issue reaches one
// of its tracker's approved_statuses is promoted to a card by the sync.

// ideaFromIssue opens an issue on pub in Backlog, syncs it in as an idea and
// tags the idea, as a triage in cerne would.
func ideaFromIssue(t *testing.T, repoDir, projDir string, pub *trackertest.Fake, title string) (store.Idea, tracker.Ref) {
	t.Helper()
	r := pub.Open(title, "Body of "+title, "")
	pub.Issues[r.ID].Status = "Backlog"
	syncOrFail(t, repoDir, projDir)
	i, ok := ideaByURL(t, repoDir, r.URL)
	if !ok || i.State != domain.IdeaActive {
		t.Fatalf("issue %s in Backlog: idea %+v (found %v), want an active idea", r.ID, i, ok)
	}
	i, err := RetagIdea(repoDir, projDir, i.ID, []string{"code"}, []string{"mirror"}, true, true, false)
	if err != nil {
		t.Fatal(err)
	}
	return i, r
}

// TestSyncPromotesIdeaOnApprovedStatus: the idea whose issue moved to an
// approval status becomes a candidate linked to the issue, from the idea and
// with its tags, and the idea is promoted to it.
// F-0570 crit. 1
func TestSyncPromotesIdeaOnApprovedStatus(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	i, r := ideaFromIssue(t, repoDir, projDir, pub, "Export the report as CSV")
	pub.Issues[r.ID].Status = "approved"
	rep := syncOrFail(t, repoDir, projDir)
	cards := cardsLinkedTo(t, repoDir, r.URL)
	if len(cards) != 1 || len(rep.Promoted) != 1 || rep.Promoted[0] != cards[0].ID {
		t.Fatalf("cards %v, report promoted %v; want one promoted card", cards, rep.Promoted)
	}
	c := cards[0]
	if c.State != domain.StateCandidate || c.FromIdea != i.ID || c.Mirror.ID != r.ID || !slicesEq(c.Facets, []string{"code"}) || !slicesEq(c.Components, []string{"mirror"}) {
		t.Fatalf("card = %+v (mirror %+v), want a candidate from %s, linked to %s, tagged code/mirror", c, c.Mirror, i.ID, r.ID)
	}
	if got := loadIdea(t, repoDir, i.ID); got.State != domain.IdeaPromoted || got.PromotedTo != c.ID {
		t.Fatalf("idea = %s promoted to %q, want promoted to %s", got.State, got.PromotedTo, c.ID)
	}
	if len(rep.Ideas) != 0 {
		t.Fatalf("report ideas %v, want none imported", rep.Ideas)
	}
}

func slicesEq(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }

// TestSyncPromotedCardNoteThenApproved: the sync that promotes tries the
// approve on the card at once; its spec is the idea's text, so the card stays
// a candidate with a note naming the issue; once completed, the next sync
// approves it from the tracker.
// F-0570 crit. 2
func TestSyncPromotedCardNoteThenApproved(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	_, r := ideaFromIssue(t, repoDir, projDir, pub, "Export the report as CSV")
	pub.Issues[r.ID].Status = "Approved"
	rep := syncOrFail(t, repoDir, projDir)
	if len(rep.Promoted) != 1 || len(rep.Approved) != 0 || len(rep.Warnings) != 0 || len(rep.Notes) != 1 || !strings.Contains(rep.Notes[0], rep.Promoted[0]) || !strings.Contains(rep.Notes[0], r.ID) {
		t.Fatalf("promoted %v, approved %v, warnings %q, notes %q; want one card noted with its impediments", rep.Promoted, rep.Approved, rep.Warnings, rep.Notes)
	}
	id := rep.Promoted[0]
	writeApprovableSpec(t, repoDir, id)
	if rep := syncOrFail(t, repoDir, projDir); len(rep.Approved) != 1 || rep.Approved[0] != id {
		t.Fatalf("second sync approved %v (notes %q), want [%s]", rep.Approved, rep.Notes, id)
	}
	if f := reload(t, repoDir, id); f.State != domain.StateApproved || f.ApprovedVia != project.GateTracker {
		t.Fatalf("%s = %s via %q, want approved via tracker", id, f.State, f.ApprovedVia)
	}
}

// TestSyncPromoteTitleClashIsNote: a promotion the title guard refuses leaves
// the idea active and notes the idea, the issue and the command that resolves
// it; the note fails no sync.
// F-0570 crit. 4
func TestSyncPromoteTitleClashIsNote(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	i, r := ideaFromIssue(t, repoDir, projDir, pub, "Export the report as CSV")
	if _, err := CreateFeature(repoDir, projDir, "Export the report as CSV", "", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	pub.Issues[r.ID].Status = "Approved"
	rep := syncOrFail(t, repoDir, projDir)
	if len(rep.Promoted) != 0 || len(rep.Warnings) != 0 || len(rep.Notes) != 1 {
		t.Fatalf("promoted %v, warnings %q, notes %q; want one note and nothing else", rep.Promoted, rep.Warnings, rep.Notes)
	}
	for _, want := range []string{i.ID, r.ID, "cerne idea promote " + i.ID + " --title"} {
		if !strings.Contains(rep.Notes[0], want) {
			t.Fatalf("note %q lacks %q", rep.Notes[0], want)
		}
	}
	if got := loadIdea(t, repoDir, i.ID); got.State != domain.IdeaActive {
		t.Fatalf("idea = %s, want active", got.State)
	}
}

// TestSyncUnpromotedIdeaHeld: an idea a person handed back to active stays an
// idea while its issue sits in an approval status; the sync promotes it again
// after it sees the issue leave and come back.
// F-0570 crit. 5
func TestSyncUnpromotedIdeaHeld(t *testing.T) {
	for _, undo := range []string{"unpromote", "unlink", "reject"} {
		t.Run(undo, func(t *testing.T) {
			repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
			i, r := ideaFromIssue(t, repoDir, projDir, pub, "Export the report as CSV")
			pub.Issues[r.ID].Status = "Approved"
			card := syncOrFail(t, repoDir, projDir).Promoted[0]
			var err error
			switch undo {
			case "unpromote":
				_, _, err = UnpromoteIdea(repoDir, projDir, i.ID)
			case "unlink":
				if _, err = UnlinkIdea(repoDir, projDir, i.ID); err == nil { // the card stays: retire it so the title is free again
					_, err = TransitionFeature(repoDir, projDir, card, domain.ActionReject, "", "unlinked", nil)
				}
			case "reject":
				_, err = TransitionFeature(repoDir, projDir, card, domain.ActionReject, "", "not now", nil)
			}
			if err != nil {
				t.Fatalf("%s: %v", undo, err)
			}
			if got := loadIdea(t, repoDir, i.ID); got.State != domain.IdeaActive || !got.PromotionHeld {
				t.Fatalf("after %s idea = %s held %v, want active and held", undo, got.State, got.PromotionHeld)
			}
			if rep := syncOrFail(t, repoDir, projDir); len(rep.Promoted) != 0 || len(rep.Warnings) != 0 {
				t.Fatalf("issue still Approved: promoted %v, warnings %q; want nothing", rep.Promoted, rep.Warnings)
			}
			pub.Issues[r.ID].Status = "Backlog"
			syncOrFail(t, repoDir, projDir)
			if got := loadIdea(t, repoDir, i.ID); got.PromotionHeld {
				t.Fatal("issue left the approval status: the idea is still held")
			}
			pub.Issues[r.ID].Status = "Approved"
			if rep := syncOrFail(t, repoDir, projDir); len(rep.Promoted) != 1 {
				t.Fatalf("issue back in Approved: promoted %v (notes %q, warnings %q), want the idea promoted again", rep.Promoted, rep.Notes, rep.Warnings)
			}
		})
	}
}

// TestSyncTwicePromotesOnce: a second sync promotes nothing more, and an idea
// a person already promoted is skipped without a word.
// F-0570 crit. 6
func TestSyncTwicePromotesOnce(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	_, r := ideaFromIssue(t, repoDir, projDir, pub, "Export the report as CSV")
	pub.Issues[r.ID].Status = "Approved"
	syncOrFail(t, repoDir, projDir)
	if rep := syncOrFail(t, repoDir, projDir); len(rep.Promoted) != 0 || len(cardsLinkedTo(t, repoDir, r.URL)) != 1 {
		t.Fatalf("second sync promoted %v, cards %v; want one card only", rep.Promoted, cardsLinkedTo(t, repoDir, r.URL))
	}

	j, s := ideaFromIssue(t, repoDir, projDir, pub, "Dark theme for the dashboard")
	if _, _, err := PromoteIdea(repoDir, projDir, j.ID, PromoteOptions{}); err != nil {
		t.Fatal(err)
	}
	pub.Issues[s.ID].Status = "Approved"
	if rep := syncOrFail(t, repoDir, projDir); len(rep.Promoted) != 0 || len(rep.Warnings) != 0 || len(cardsLinkedTo(t, repoDir, s.URL)) != 1 {
		t.Fatalf("idea promoted by a person: sync promoted %v, warnings %q, cards %v; want nothing new", rep.Promoted, rep.Warnings, cardsLinkedTo(t, repoDir, s.URL))
	}
}

// TestSyncDroppedIdeaStays: a dropped or resolved idea is not reopened nor
// promoted by its issue's status.
// F-0570 crit. 7
func TestSyncDroppedIdeaStays(t *testing.T) {
	for _, end := range []domain.IdeaState{domain.IdeaDropped, domain.IdeaResolved} {
		t.Run(string(end), func(t *testing.T) {
			repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
			i, r := ideaFromIssue(t, repoDir, projDir, pub, "Export the report as CSV")
			var err error
			if end == domain.IdeaDropped {
				_, err = DropIdea(repoDir, projDir, i.ID, "not worth it")
			} else {
				_, err = ResolveIdea(repoDir, projDir, i.ID, "done elsewhere")
			}
			if err != nil {
				t.Fatal(err)
			}
			pub.Issues[r.ID].Status = "Approved"
			if rep := syncOrFail(t, repoDir, projDir); len(rep.Promoted) != 0 || len(cardsLinkedTo(t, repoDir, r.URL)) != 0 {
				t.Fatalf("promoted %v; want nothing", rep.Promoted)
			}
			if got := loadIdea(t, repoDir, i.ID); got.State != end {
				t.Fatalf("idea = %s, want %s", got.State, end)
			}
		})
	}
}

// TestSyncPromotesInAgentShell: the human act was the move in Jira, so a sync
// run in an agent's shell promotes just the same.
// F-0570 crit. 8
func TestSyncPromotesInAgentShell(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	_, r := ideaFromIssue(t, repoDir, projDir, pub, "Export the report as CSV")
	pub.Issues[r.ID].Status = "Approved"
	t.Setenv("CERNE_ACTOR", "agent")
	rep := syncOrFail(t, repoDir, projDir)
	if len(rep.Promoted) != 1 {
		t.Fatalf("agent shell: promoted %v (warnings %q), want one card", rep.Promoted, rep.Warnings)
	}
	writeApprovableSpec(t, repoDir, rep.Promoted[0])
	if rep2 := syncOrFail(t, repoDir, projDir); len(rep2.Approved) != 1 {
		t.Fatalf("agent shell: approved %v (notes %q), want the promoted card", rep2.Approved, rep2.Notes)
	}
}

// TestSyncIdeaUnchangedWithoutTrackerGate: under another gate, or with no
// approval status, the idea stays an idea whatever its issue's status.
// F-0570 crit. 9
func TestSyncIdeaUnchangedWithoutTrackerGate(t *testing.T) {
	for _, c := range []struct{ name, gate, approved string }{
		{"human", project.GateHuman, "Approved"},
		{"auto", project.GateAuto, "Approved"},
		{"empty list", project.GateTracker, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			repoDir, projDir, pub := trackerApproveProject(t, c.gate, c.approved)
			i, r := ideaFromIssue(t, repoDir, projDir, pub, "Export the report as CSV")
			pub.Issues[r.ID].Status = "Approved"
			if rep := syncOrFail(t, repoDir, projDir); len(rep.Promoted) != 0 || len(cardsLinkedTo(t, repoDir, r.URL)) != 0 {
				t.Fatalf("promoted %v; want nothing", rep.Promoted)
			}
			if got := loadIdea(t, repoDir, i.ID); got.State != domain.IdeaActive {
				t.Fatalf("idea = %s, want active", got.State)
			}
		})
	}
}

// TestSyncPromoteRaceSilent: an idea a person promoted after the sync read it
// is refused inside the promote's lock, and the sync says nothing about it
// nor mints a second card (critic 2).
// F-0570 crit. 6
func TestSyncPromoteRaceSilent(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	stale, r := ideaFromIssue(t, repoDir, projDir, pub, "Export the report as CSV")
	if _, _, err := PromoteIdea(repoDir, projDir, stale.ID, PromoteOptions{}); err != nil {
		t.Fatal(err)
	}
	var rep MirrorSyncReport
	promoteIdeaOnStatus(repoDir, projDir, project.MirrorSettings(projDir), stale, "Approved", &rep)
	if len(rep.Promoted) != 0 || len(rep.Warnings) != 0 || len(rep.Notes) != 0 || len(cardsLinkedTo(t, repoDir, r.URL)) != 1 {
		t.Fatalf("stale idea: promoted %v, warnings %q, notes %q, cards %v; want silence and one card", rep.Promoted, rep.Warnings, rep.Notes, cardsLinkedTo(t, repoDir, r.URL))
	}
}
