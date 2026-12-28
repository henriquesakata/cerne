package app

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0766 crit. 1 — a work or session is not tied to this project's card by a
// card id of a linked base.
func TestHandoffCardsIgnoreBaseIDs(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment, "spec.md", "plan.md")
	w := startW(t, repoDir, projDir, "Operação", nil)
	ho, err := HandoffWork(repoDir, projDir, w.ID, "veja plat:F-0001", "[[plat:F-0001]]", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := UncoveredCards(repoDir, ho); err != nil || len(got) != 0 {
		t.Fatalf("UncoveredCards = %v, %v", got, err)
	}
}

// F-0766 crit. 1
func TestNoteCitationsIgnoreBaseIDs(t *testing.T) {
	ids := []string{"N-0001"}
	if got := citedIDs([]byte("plat:N-0001 and [[plat:N-0001]]"), ids); len(got) != 0 {
		t.Errorf("citedIDs = %v", got)
	}
	if got := citedIDs([]byte("Ver:N-0001"), ids); !slices.Equal(got, ids) {
		t.Errorf("citedIDs = %v", got)
	}
}

// F-0766 crit. 1
func TestLessonCardsIgnoreBaseIDs(t *testing.T) {
	if sameLesson("x plat:F-0001", "y plat:F-0001") {
		t.Error("two lessons share a card of a base and are taken as one")
	}
	repoDir := t.TempDir()
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "Card", State: domain.StateDone}); err != nil {
		t.Fatal(err)
	}
	parts, dropped := checkLessons(repoDir, LessonsPass{Cards: []string{"F-0001"}}, []RawLesson{
		{Part: lessonParts[1], Text: "follow plat:F-0009", Cards: []string{"F-0001"}},
	})
	if len(dropped) != 0 || len(parts[1]) != 1 || !slices.Equal(parts[1][0].cards, []string{"F-0001"}) {
		t.Errorf("parts = %v, dropped = %v", parts, dropped)
	}
}

// F-0766 crit. 1 — the move of R- to RB- leaves a base's R- alone.
func TestRunbookMigrationLeavesBaseIDs(t *testing.T) {
	repoDir := t.TempDir()
	path := filepath.Join(repoDir, "content", "notes", "N-0001.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("R-0001 and plat:R-0001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := rewriteRunbookCrossLinks(repoDir, map[string]string{"R-0001": "RB-0001"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "RB-0001 and plat:R-0001\n" {
		t.Errorf("got %q", got)
	}
}

// F-0766 crit. 1 — citing a base's pending of the same number pays nothing.
func TestPaidPendingNotCitedByABaseID(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment, "spec.md", "plan.md")
	if err := store.SavePending(repoDir, store.Pending{ID: "P-0001", Title: "Debt", State: domain.PendingPromoted, PromotedTo: "F-0001"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(FeatureDocPath(repoDir, "F-0001", "result.md"), []byte("paid [[plat:P-0001]]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckPaidCited(repoDir, f); !errors.Is(err, ErrPaidPendingUncited) {
		t.Errorf("CheckPaidCited = %v", err)
	}
}

// F-0766 crit. 1
func TestCheckCallIgnoresBaseIDs(t *testing.T) {
	cache := t.TempDir()
	if err := SeeEnforceCommand(cache, t.TempDir(), "s", "", "cerne note check N-0001 --record --why plat:N-0002"); err != nil {
		t.Fatal(err)
	}
	if got := loadEnforceSeen(cache, seenCheck, "N-0002"); len(got) != 0 {
		t.Errorf("seen %v for the base's note", got)
	}
	if got := loadEnforceSeen(cache, seenCheck, "N-0001"); len(got) != 1 {
		t.Errorf("seen %v for the project's note", got)
	}
}

// F-0766 crit. 2: what the screen says of a cited id, from the copy alone.
func TestCitedBaseDocs(t *testing.T) {
	o := newLinkedOwner(t, "platform\nrule")
	projDir := linkedReader(t, o.base("plat"))
	if got := CitedBaseDocs(projDir, "plat:N-0001"); len(got) != 0 {
		t.Errorf("without a copy: %v", got)
	}
	refresh(t, projDir, o.base("plat"))
	got := CitedBaseDocs(projDir, "see [[plat:N-0001]], N-0001", "plat:N-0009 and far:N-0001")
	want := map[string]CitedBaseDoc{"plat:N-0001": {Title: "platform rule", State: "active", InForce: true}}
	if !maps.Equal(got, want) {
		t.Errorf("CitedBaseDocs = %v, want %v", got, want)
	}
}

// F-0766 crit. 1: a queued page counts the cards its lines cite, never a card
// of a linked base with the number of one here.
func TestLessonsPageCountsNoBaseCard(t *testing.T) {
	repoDir, projDir := seedLessons(t, 20)
	got, err := IngestLessons(repoDir, projDir, lessonsPass(t, repoDir), []RawLesson{
		{"wrong", "as in plat:F-1003", []string{"F-1001", "F-1002"}},
	}, DreamRun{}, dreamNow)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"card:F-1001", "card:F-1002"}; !slices.Equal(got.Proposal.Sessions, want) {
		t.Errorf("sessions = %v, want %v", got.Proposal.Sessions, want)
	}
}

// F-0766 crit. 1: the new note cites the successor of a note of this project
// and leaves the base's note of the same number as written.
func TestAcceptDreamRenamesNoBaseID(t *testing.T) {
	repo, proj, cache := eachQueued(t, "N-0001", "N-0002", map[string]string{"N-0001": "Unlike N-0002, as plat:N-0002 says."})
	got, err := AcceptDream(repo, proj, cache, nil, "1", "both", "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := "Unlike " + got.Also + ", as plat:N-0002 says."
	if body, _ := dreamNoteText(repo, got.ID); body != want {
		t.Errorf("body = %q, want %q", body, want)
	}
}
