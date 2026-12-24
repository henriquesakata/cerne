package app

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// TestValidateTransitionFlagsRevert (F-0169 crit. 4): undoing an approval
// carries its why — --reason is required, --by makes no sense here.
func TestValidateTransitionFlagsRevert(t *testing.T) {
	cases := []struct {
		name    string
		by      string
		reason  string
		wantErr string // empty = valid
	}{
		{"reason present", "", "aprovada por engano", ""},
		{"missing reason", "", "", "--reason"},
		{"by not allowed", "F-0002", "aprovada por engano", "--by"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateTransitionFlags(domain.ActionRevert, c.by, c.reason)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, want error mentioning %q", err, c.wantErr)
			}
		})
	}
}

// seedRevertable seeds id in state with its lifecycle docs and the delivery
// links (and, for done, the acceptance on merge) a delivered card carries.
func seedRevertable(t *testing.T, repoDir, id string, state domain.FeatureState) {
	t.Helper()
	seedFeatureInState(t, repoDir, id, state, "spec.md", "plan.md", "result.md")
	f := reload(t, repoDir, id)
	f.DeliveryCommitURL = "https://github.com/o/r/commit/abc1234"
	f.DeliveryMRURL = prURL("7")
	if state == domain.StateDone {
		f.AcceptedVia = "merge"
	}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed delivery "+id); err != nil {
		t.Fatal(err)
	}
}

// F-0499 crit. 1: a Ready card the human rejects goes back to development
// with the why on the event; its documents and delivery links stay.
func TestRevertImplementedBackToDevelopment(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedRevertable(t, repoDir, "F-0001", domain.StateImplemented)
	result, err := os.ReadFile(FeatureDocPath(repoDir, "F-0001", "result.md"))
	if err != nil {
		t.Fatal(err)
	}

	out, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionRevert, "", "bug no login", nil)
	if err != nil {
		t.Fatalf("revert: %v", err)
	}
	if out.From != domain.StateImplemented || out.To != domain.StateInDevelopment {
		t.Fatalf("outcome = %s → %s, want implemented → in_development", out.From, out.To)
	}
	got := reload(t, repoDir, "F-0001")
	if got.State != domain.StateInDevelopment || got.DeliveryMRURL != prURL("7") || got.DeliveryCommitURL == "" {
		t.Fatalf("entity = %+v, want in_development with the delivery links kept", got)
	}
	if after, _ := os.ReadFile(FeatureDocPath(repoDir, "F-0001", "result.md")); string(after) != string(result) {
		t.Fatalf("result changed by the revert:\n%s", after)
	}
	if ev := lastEventOf(t, repoDir, "F-0001"); ev.Type != "feature.reverted" || ev.Payload["reason"] != "bug no login" {
		t.Fatalf("event = %+v, want feature.reverted with the reason", ev)
	}
}

// F-0499 crit. 2: undoing an acceptance takes the card back to Ready and
// drops the mark of the acceptance on merge.
func TestRevertDoneBackToReady(t *testing.T) {
	asActor(t, "") // a person's revert: the human gate is read from the environment (F-0612)
	repoDir, projDir, _ := newFeatureBackend(t)
	seedRevertable(t, repoDir, "F-0001", domain.StateDone)

	out, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionRevert, "", "aceito por engano", nil)
	if err != nil {
		t.Fatalf("revert: %v", err)
	}
	if out.To != domain.StateImplemented {
		t.Fatalf("to = %s, want implemented", out.To)
	}
	if got := reload(t, repoDir, "F-0001"); got.State != domain.StateImplemented || got.AcceptedVia != "" || got.DeliveryMRURL != prURL("7") {
		t.Fatalf("entity = %+v, want implemented, accepted_via cleared, delivery kept", got)
	}
	if ev := lastEventOf(t, repoDir, "F-0001"); ev.Type != "feature.reverted" || ev.Payload["reason"] != "aceito por engano" {
		t.Fatalf("event = %+v, want feature.reverted with the reason", ev)
	}
}

// F-0499 crit. 4: the card sent back to development completes again through
// the same complete and its gates.
func TestRevertedFeatureCompletesAgain(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedRevertable(t, repoDir, "F-0001", domain.StateImplemented)
	if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionRevert, "", "bug no login", nil); err != nil {
		t.Fatalf("revert: %v", err)
	}
	rewroteResult(t, repoDir, "F-0001") // F-0612: a sent-back card completes after its result is rewritten
	out, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil)
	if err != nil {
		t.Fatalf("complete again: %v", err)
	}
	if out.From != domain.StateInDevelopment || out.To != domain.StateImplemented {
		t.Fatalf("outcome = %s → %s, want in_development → implemented", out.From, out.To)
	}
}

// rewroteResult records the push of a rewritten result of id, as `cerne push`
// does, and commits it.
func rewroteResult(t *testing.T, repoDir, id string) {
	t.Helper()
	if err := RecordDocWrite(repoDir, id, "result", HumanAuthor()); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "result rewritten"); err != nil {
		t.Fatal(err)
	}
}

// docBytes reads the backend copy of a lifecycle document of id.
func docBytes(t *testing.T, repoDir, id, doc string) string {
	t.Helper()
	b, err := os.ReadFile(FeatureDocPath(repoDir, id, doc))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// activeWorksOn lists the active works that reference id.
func activeWorksOn(t *testing.T, repoDir, id string) []store.Work {
	t.Helper()
	var out []store.Work
	for _, w := range loadWorks(t, repoDir) {
		if w.State == domain.WorkActive && len(w.Refs) == 1 && w.Refs[0] == id {
			out = append(out, w)
		}
	}
	return out
}

// F-0617 crit. 2, 3, 4, 5: a card in development walks back to approved with
// the why on the event, keeps every document, its approval and its delivery
// links, closes the auto work the start opened, and a later start runs the
// same gates and opens a new one without overwriting the result. Undoing the
// start is the agent's own act: an agent's shell needs no human.
func TestRevertInDevelopmentBackToApproved(t *testing.T) {
	asActor(t, "")
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateCandidate, "spec.md", "plan.md")
	for _, a := range []domain.Action{domain.ActionApprove, domain.ActionStart} {
		if _, err := TransitionFeature(repoDir, projDir, "F-0001", a, "", "", nil); err != nil {
			t.Fatalf("%s: %v", a, err)
		}
	}
	if len(activeWorksOn(t, repoDir, "F-0001")) != 1 {
		t.Fatalf("start opened no auto work: %+v", loadWorks(t, repoDir))
	}
	// A result already written and a delivery linked while in development.
	resultBody := "---\ncerne_id: F-0001\n---\n\n# Resultado\n\n## Resultado\n\nMetade feita, corpo real.\n" + testGauntletTail
	if err := os.WriteFile(FeatureDocPath(repoDir, "F-0001", "result.md"), []byte(resultBody), 0o644); err != nil {
		t.Fatal(err)
	}
	f := reload(t, repoDir, "F-0001")
	f.DeliveryMRURL = prURL("9")
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "result and delivery"); err != nil {
		t.Fatal(err)
	}
	spec, plan := docBytes(t, repoDir, "F-0001", "spec.md"), docBytes(t, repoDir, "F-0001", "plan.md")

	asActor(t, "agent")
	before := gitOut(t, repoDir, "rev-list", "--count", "HEAD")
	out, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionRevert, "", "card errado", nil)
	if err != nil {
		t.Fatalf("revert: %v", err)
	}
	// One commit carries the state, the event and the closed auto work.
	if after := gitOut(t, repoDir, "rev-list", "--count", "HEAD"); after == before {
		t.Fatalf("revert committed nothing (HEAD count %s)", after)
	}
	touched := gitOut(t, repoDir, "show", "--name-only", "--format=", "HEAD")
	for _, want := range []string{"F-0001", "W-"} {
		if !strings.Contains(touched, want) {
			t.Fatalf("revert commit touches:\n%s\nwant a path with %q", touched, want)
		}
	}
	if out.From != domain.StateInDevelopment || out.To != domain.StateApproved {
		t.Fatalf("outcome = %s → %s, want in_development → approved", out.From, out.To)
	}
	got := reload(t, repoDir, "F-0001")
	if got.State != domain.StateApproved || got.DeliveryMRURL != prURL("9") {
		t.Fatalf("entity = %+v, want approved with the delivery link kept", got)
	}
	if ev := lastEventOf(t, repoDir, "F-0001"); ev.Type != "feature.reverted" || ev.Payload["reason"] != "card errado" {
		t.Fatalf("event = %+v, want feature.reverted with the reason", ev)
	}
	for doc, want := range map[string]string{"spec.md": spec, "plan.md": plan, "result.md": resultBody} {
		if docBytes(t, repoDir, "F-0001", doc) != want {
			t.Fatalf("%s changed by the revert", doc)
		}
	}
	if err := CheckStartNotStale(repoDir, got); err != nil {
		t.Fatalf("approval after the revert: %v, want still valid", err)
	}
	if ws := activeWorksOn(t, repoDir, "F-0001"); len(ws) != 0 {
		t.Fatalf("auto work still active after the revert: %+v", ws)
	}

	if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionStart, "", "", nil); err != nil {
		t.Fatalf("start again: %v", err)
	}
	if len(activeWorksOn(t, repoDir, "F-0001")) != 1 {
		t.Fatalf("start again opened no auto work: %+v", loadWorks(t, repoDir))
	}
	if docBytes(t, repoDir, "F-0001", "result.md") != resultBody {
		t.Fatalf("start again overwrote the result")
	}
}

