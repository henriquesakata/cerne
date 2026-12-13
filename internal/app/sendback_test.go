package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// markReady puts a card back in implemented, as a second complete would.
func markReady(t *testing.T, repoDir, id string) {
	t.Helper()
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	f.State = domain.StateImplemented
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "ready "+id); err != nil {
		t.Fatal(err)
	}
}

// TestSendBackAmendOfReadyCard: amending the spec or plan of a Ready card
// archives the delivered text, writes the new one and sends the card back to
// development in the same commit, with a feature.reverted event carrying the
// reason; every round archives its own revision.
// F-0612 crit. 1, 10
func TestSendBackAmendOfReadyCard(t *testing.T) {
	repoDir, projDir, origin := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateImplemented, "spec.md", "plan.md")
	delivered, _ := os.ReadFile(FeatureDocPath(repoDir, "F-0001", "spec.md"))
	head0, _ := gitback.HeadSHA(origin)

	f, rev, changed, _, err := AmendFeatureDoc(repoDir, projDir, "F-0001", "spec", amendedSpec, "o botão sumiu", false)
	if err != nil || !changed || rev != 1 || f.State != domain.StateInDevelopment {
		t.Fatalf("amend = %s, rev %d, changed %v, err %v", f.State, rev, changed, err)
	}
	if r1, _ := os.ReadFile(filepath.Join(repoDir, "content", "revisions", "F-0001", "spec", "r1.md")); string(r1) != string(delivered) {
		t.Fatalf("r1 = %q, want the delivered spec %q", r1, delivered)
	}
	if loaded, _ := store.LoadFeature(repoDir, "F-0001"); loaded.State != domain.StateInDevelopment {
		t.Fatalf("persisted state = %s, want in_development", loaded.State)
	}
	evs, _ := store.ReadEvents(repoDir)
	last := evs[len(evs)-1]
	if last.Type != "feature.reverted" || last.Payload["reason"] != "o botão sumiu" || last.Payload["doc"] != "spec" || last.Payload["rev"] != "1" {
		t.Fatalf("last event = %+v, want feature.reverted{reason,doc:spec,rev:1}", last)
	}
	if log := gitOut(t, origin, "log", "--format=%s", head0+"..HEAD"); log != "cerne: amend F-0001/spec.md" {
		t.Fatalf("origin commits = %q, want one commit", log)
	}

	// Round two: complete again, then the plan; its revisions count apart.
	markReady(t, repoDir, "F-0001")
	if _, _, _, _, err := AmendFeatureDoc(repoDir, projDir, "F-0001", "spec", amendedSpec+"\nMais.\n", "de novo", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "content", "revisions", "F-0001", "spec", "r2.md")); err != nil {
		t.Fatalf("second round revision: %v", err)
	}
	markReady(t, repoDir, "F-0001")
	if f, rev, _, _, err := AmendFeatureDoc(repoDir, projDir, "F-0001", "plan", "# Plano\n\n1. Tarefa nova.\n", "plano errado", false); err != nil || rev != 1 || f.State != domain.StateInDevelopment {
		t.Fatalf("plan amend = %s rev %d err %v", f.State, rev, err)
	}
}

// TestSaveReadyCardDocSendsBack: the editor's save on a Ready card's spec or
// plan, with the reason the human gave, sends the card back like the amend;
// without a reason nothing is written; the result keeps its own path.
// F-0612 crit. 3
func TestSaveReadyCardDocSendsBack(t *testing.T) {
	repoDir, projDir, origin := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateImplemented, "spec.md", "plan.md", "result.md")
	delivered, _ := os.ReadFile(FeatureDocPath(repoDir, "F-0001", "spec.md"))
	head0, _ := gitback.HeadSHA(origin)
	edited := "---\ncerne_id: F-0001\n---\n\n" + amendedSpec + "\n"

	err := SaveFeatureDocWithReason(repoDir, projDir, "F-0001", "spec", edited, "", "", HumanAuthor())
	if !errors.Is(err, ErrSendBackReason) {
		t.Fatalf("no reason: err = %v, want ErrSendBackReason", err)
	}
	if h, _ := gitback.HeadSHA(origin); h != head0 {
		t.Fatal("a refused save moved origin")
	}
	err = SaveFeatureDocWithReason(repoDir, projDir, "F-0001", "result", "x", "", "r", HumanAuthor())
	if !errors.Is(err, ErrFeatureFrozen) {
		t.Fatalf("result: err = %v, want ErrFeatureFrozen", err)
	}

	if err := SaveFeatureDocWithReason(repoDir, projDir, "F-0001", "spec", edited, "", "não atendeu", HumanAuthor()); err != nil {
		t.Fatal(err)
	}
	if f, _ := store.LoadFeature(repoDir, "F-0001"); f.State != domain.StateInDevelopment {
		t.Fatalf("state = %s, want in_development", f.State)
	}
	if r1, _ := os.ReadFile(filepath.Join(repoDir, "content", "revisions", "F-0001", "spec", "r1.md")); string(r1) != string(delivered) {
		t.Fatalf("r1 = %q, want the delivered spec", r1)
	}
	evs, _ := store.ReadEvents(repoDir)
	last := evs[len(evs)-1]
	if last.Type != "feature.reverted" || last.Payload["reason"] != "não atendeu" || last.Payload["rev"] != "1" {
		t.Fatalf("last event = %+v", last)
	}
}
