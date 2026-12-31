package app

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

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

// sentBackCard is a Ready card the amend sent back to development with reason.
func sentBackCard(t *testing.T, reason string) (repoDir, projDir string) {
	t.Helper()
	repoDir, projDir, _ = newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateImplemented, "spec.md", "plan.md", "result.md")
	if _, _, _, _, err := AmendFeatureDoc(repoDir, projDir, "F-0001", "spec", amendedSpec, reason, false); err != nil {
		t.Fatal(err)
	}
	return repoDir, projDir
}

// TestSentBackCardNextStepAndComplete: until the result is rewritten, the next
// step names the human's reason and the delivered spec, and the complete is
// refused naming the reason; the rewritten result lifts both.
// F-0612 crit. 4, 5
func TestSentBackCardNextStepAndComplete(t *testing.T) {
	repoDir, projDir := sentBackCard(t, "o botão sumiu")

	st, err := NextStep(repoDir, projDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"o botão sumiu", "cerne show F-0001 --doc spec --rev 1"} {
		if !strings.Contains(st.Step+" "+st.Command, want) {
			t.Fatalf("next step %q (run %q) lacks %q", st.Step, st.Command, want)
		}
	}
	if strings.Contains(st.Step, "complete the feature") {
		t.Fatalf("next step still says to complete: %q", st.Step)
	}
	if tail := NextStepTail(repoDir, projDir, "F-0001"); !strings.Contains(tail, "o botão sumiu") {
		t.Fatalf("the card notice tail lacks the reason: %q", tail)
	}

	_, err = TransitionFeatureForce(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil, true)
	if !errors.Is(err, ErrSentBackResultUnchanged) || !strings.Contains(err.Error(), "o botão sumiu") {
		t.Fatalf("complete = %v, want ErrSentBackResultUnchanged naming the reason (--force included)", err)
	}

	if err := SaveFeatureDoc(repoDir, projDir, "F-0001", "result", "# Resultado\n\nCorrigido conforme o pedido.\n"); err != nil {
		t.Fatal(err)
	}
	if reason, _, ok := SentBack(repoDir, store.Feature{ID: "F-0001", State: domain.StateInDevelopment}); ok {
		t.Fatalf("still sent back (%q) after the result was rewritten", reason)
	}
	_, err = TransitionFeatureForce(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil, false)
	if errors.Is(err, ErrSentBackResultUnchanged) {
		t.Fatalf("complete still refused on the sent-back gate: %v", err)
	}
	st, _ = NextStep(repoDir, projDir, "F-0001")
	if strings.Contains(st.Step, "o botão sumiu") {
		t.Fatalf("next step still names the reason: %q", st.Step)
	}
}

// TestDeliveryDeltaOfReturnedCard: a card back in Ready after a spec amend
// shows what the spec changed since the previous delivery; one never sent
// back, or whose spec did not change, shows nothing; the next round compares
// against the spec of the delivery before it.
// F-0612 crit. 6, 10
func TestDeliveryDeltaOfReturnedCard(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateImplemented, "spec.md", "plan.md", "result.md")
	load := func() store.Feature { f, _ := store.LoadFeature(repoDir, "F-0001"); return f }
	if _, _, _, ok := DeliveryDelta(repoDir, load()); ok {
		t.Fatal("a card never sent back has no delivery delta")
	}
	if _, _, _, _, err := AmendFeatureDoc(repoDir, projDir, "F-0001", "spec", amendedSpec, "mudou", false); err != nil {
		t.Fatal(err)
	}
	if _, _, _, ok := DeliveryDelta(repoDir, load()); ok {
		t.Fatal("a card in development has no delivery delta yet")
	}
	markReady(t, repoDir, "F-0001")
	delivered, current, rev, ok := DeliveryDelta(repoDir, load())
	if !ok || rev != 1 || !strings.Contains(delivered, "Corpo real") || !strings.Contains(current, "prefixo novo") {
		t.Fatalf("delta = (%q, %q, %d, %v)", delivered, current, rev, ok)
	}
	diff := SpecLineDiff(delivered, current)
	if !strings.Contains(diff, "- Corpo real do documento") || !strings.Contains(diff, "+ 1. O critério reescrito") {
		t.Fatalf("diff = %q", diff)
	}

	// Round two compares with the spec delivered the first time round.
	if _, _, _, _, err := AmendFeatureDoc(repoDir, projDir, "F-0001", "spec", amendedSpec+"\nMais uma linha.\n", "de novo", false); err != nil {
		t.Fatal(err)
	}
	markReady(t, repoDir, "F-0001")
	if d, c, rev, ok := DeliveryDelta(repoDir, load()); !ok || rev != 2 || strings.Contains(SpecLineDiff(d, c), "prefixo") || !strings.Contains(SpecLineDiff(d, c), "+ Mais uma linha.") {
		t.Fatalf("round two delta = rev %d ok %v diff %q", rev, ok, SpecLineDiff(d, c))
	}
}

// TestSendBackNotifiesCardSessions: the sessions that worked on a card get a
// notice with the reason and the delivered spec's revision when an amend or a
// UI save sends it back; the amending session itself gets none.
// F-0612 crit. 4
func TestSendBackNotifiesCardSessions(t *testing.T) {
	repoDir, projDir, cacheDir := noticeProject(t, "F-0001", "sess-a", "sess-b")
	seedFeatureInState(t, repoDir, "F-0001", domain.StateImplemented, "spec.md", "plan.md", "result.md")
	t.Setenv("CERNE_SESSION", "sess-a")
	if _, _, _, _, err := AmendFeatureDoc(repoDir, projDir, "F-0001", "spec", amendedSpec, "o botão sumiu", true); err != nil {
		t.Fatal(err)
	}
	if got := TakeNotices(cacheDir, "sess-a", time.Now().UTC(), math.MaxInt); got != "" {
		t.Fatalf("the amending session got %q", got)
	}
	got := TakeNotices(cacheDir, "sess-b", time.Now().UTC(), math.MaxInt)
	for _, want := range []string{"F-0001: implemented → in_development", "o botão sumiu", "cerne show F-0001 --doc spec --rev 1"} {
		if !strings.Contains(got, want) {
			t.Fatalf("notice lacks %q:\n%s", want, got)
		}
	}

	markReady(t, repoDir, "F-0001")
	edited := "---\ncerne_id: F-0001\n---\n\n" + amendedSpec + "\nMais.\n"
	if err := SaveFeatureDocWithReason(repoDir, projDir, "F-0001", "spec", edited, "", "pelo editor", HumanAuthor()); err != nil {
		t.Fatal(err)
	}
	if got := TakeNotices(cacheDir, "sess-b", time.Now().UTC(), math.MaxInt); !strings.Contains(got, "pelo editor") || !strings.Contains(got, "--rev 2") {
		t.Fatalf("UI save notice = %q", got)
	}
}

// TestRevertGateReadsTheStateUnderTheLock: an agent's revert is judged by the
// state the backend holds when the lock is taken, not by a stale clone: a card
// another clone already accepted stays behind the human gate.
// F-0612 crit. 2
func TestRevertGateReadsTheStateUnderTheLock(t *testing.T) {
	repoDir, projDir, origin := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateImplemented, "spec.md", "plan.md", "result.md")
	other := filepath.Join(t.TempDir(), "other")
	if err := gitback.Clone(origin, other); err != nil {
		t.Fatal(err)
	}
	f, _ := store.LoadFeature(other, "F-0001")
	f.State = domain.StateDone // the human's accept, from another clone
	if err := store.SaveFeature(other, f); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(other, "accept"); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.LoadFeature(repoDir, "F-0001"); got.State != domain.StateImplemented {
		t.Fatalf("the clone should still say implemented, says %s", got.State)
	}

	asActor(t, "agent")
	_, err := TransitionFeatureForce(repoDir, projDir, "F-0001", domain.ActionRevert, "", "o pedido", nil, false)
	if !errors.Is(err, ErrHumanGate) {
		t.Fatalf("revert of a done card from a stale clone = %v, want ErrHumanGate", err)
	}
	if got, _ := store.LoadFeature(other, "F-0001"); got.State != domain.StateDone {
		t.Fatalf("state = %s, want done untouched", got.State)
	}
}

// TestSendBackAndRevertLeaveTheSameFields: a Ready card sent back by an amend
// and one reverted by the transition end with the same entity fields (one
// helper, resetForRevert), and the ErrSendBackReason text teaches the CLI path.
// F-0612 crit. 1, 2
func TestSendBackAndRevertLeaveTheSameFields(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	for _, id := range []string{"F-0001", "F-0002"} {
		seedFeatureInState(t, repoDir, id, domain.StateImplemented, "spec.md", "plan.md", "result.md")
		f, _ := store.LoadFeature(repoDir, id)
		f.HeldRisk = []string{"touches auth"}
		f.AcceptedVia = "risk"
		f.AcceptedRisk = "held"
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
		if _, err := gitback.CommitAndPush(repoDir, "held "+id); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, _, err := AmendFeatureDoc(repoDir, projDir, "F-0001", "spec", amendedSpec, "pedido", false); err != nil {
		t.Fatal(err)
	}
	if _, err := TransitionFeatureForce(repoDir, projDir, "F-0002", domain.ActionRevert, "", "pedido", nil, false); err != nil {
		t.Fatal(err)
	}
	a, _ := store.LoadFeature(repoDir, "F-0001")
	b, _ := store.LoadFeature(repoDir, "F-0002")
	a.ID, a.Title, a.UpdatedAt = "", "", time.Time{}
	b.ID, b.Title, b.UpdatedAt = "", "", time.Time{}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("send-back and revert differ:\n%+v\n%+v", a, b)
	}
	if len(a.HeldRisk) != 0 || a.State != domain.StateInDevelopment {
		t.Fatalf("fields = %+v, want state in_development and no held risk", a)
	}
	if !strings.Contains(ErrSendBackReason.Error(), "cerne feature amend <id> --doc <doc> --file <doc.md> --reason") {
		t.Fatalf("ErrSendBackReason does not teach the amend: %v", ErrSendBackReason)
	}
}

// TestAgentRevertNoticeCarriesTheReason: the notice of an agent's revert of a
// Ready card, with no spec change, carries the reason through the next step.
// F-0612 crit. 4
func TestAgentRevertNoticeCarriesTheReason(t *testing.T) {
	repoDir, projDir, cacheDir := noticeProject(t, "F-0001", "sess-b")
	seedFeatureInState(t, repoDir, "F-0001", domain.StateImplemented, "spec.md", "plan.md", "result.md")
	asActor(t, "agent")
	if _, err := TransitionFeatureForce(repoDir, projDir, "F-0001", domain.ActionRevert, "", "o botão sumiu", nil, false); err != nil {
		t.Fatal(err)
	}
	got := TakeNotices(cacheDir, "sess-b", time.Now().UTC(), math.MaxInt)
	if !strings.Contains(got, "F-0001: implemented → in_development") || !strings.Contains(got, "o botão sumiu") {
		t.Fatalf("notice = %q, want the move and the reason", got)
	}
}
