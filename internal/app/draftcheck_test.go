package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/plantmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// as makes the next writes those of agent session sess; "" is an agent with no
// recognised session.
func as(t *testing.T, sess string) {
	t.Helper()
	t.Setenv("CERNE_ACTOR", "agent:m")
	t.Setenv("CERNE_SESSION", sess)
}

func asPerson(t *testing.T) {
	t.Helper()
	t.Setenv("CERNE_ACTOR", "")
	t.Setenv("CERNE_SESSION", "")
}

type draftBackend struct {
	t                        *testing.T
	repoDir, projDir, origin string
}

func newDraftBackend(t *testing.T, state domain.FeatureState) draftBackend {
	t.Helper()
	asPerson(t)
	repoDir, projDir, origin := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", state, "spec.md", "plan.md", "result.md")
	return draftBackend{t, repoDir, projDir, origin}
}

func (b draftBackend) read(doc string) string {
	got, _ := os.ReadFile(FeatureDocPath(b.repoDir, "F-0001", doc+".md"))
	return string(got)
}

func (b draftBackend) base(doc string) string { return ContentHash([]byte(b.read(doc)))[:12] }

// draft is the current document with extra lines added after its title.
func (b draftBackend) draft(doc string, lines ...string) string {
	return strings.Replace(b.read(doc), "# Doc\n", "# Doc\n\n"+strings.Join(lines, "\n")+"\n", 1)
}

// write amends doc with body through the command that takes it.
func (b draftBackend) write(doc, body string, from *DraftBase) error {
	f, err := store.LoadFeature(b.repoDir, "F-0001")
	if err != nil {
		b.t.Fatal(err)
	}
	var opt []*DraftBase
	if from != nil {
		opt = append(opt, from)
	}
	switch {
	case doc == "result":
		_, _, err = AmendFeatureResultFromDraft(b.repoDir, b.projDir, "F-0001", body, "r", from)
	case doc == "spec" && f.State == domain.StateCandidate:
		_, _, err = UpdateCandidateSpec(b.repoDir, b.projDir, "F-0001", body, opt...)
	default:
		_, _, _, _, err = AmendFeatureDoc(b.repoDir, b.projDir, "F-0001", doc, body, "r", false, opt...)
	}
	return err
}

func (b draftBackend) must(doc, body string, from *DraftBase) {
	b.t.Helper()
	if err := b.write(doc, body, from); err != nil {
		b.t.Fatalf("write %s: %v", doc, err)
	}
}

// refused asserts the write is refused with want in the message and leaves no
// document, event or commit behind.
func (b draftBackend) refused(doc, body string, from *DraftBase, want ...string) string {
	b.t.Helper()
	before := b.read(doc)
	head, _ := gitback.HeadSHA(b.origin)
	evs, _ := store.ReadEvents(b.repoDir)
	err := b.write(doc, body, from)
	if !errors.Is(err, ErrContentConflict) {
		b.t.Fatalf("write %s: err = %v, want a refusal", doc, err)
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			b.t.Errorf("refusal lacks %q:\n%s", w, err)
		}
	}
	after, _ := store.ReadEvents(b.repoDir)
	if h, _ := gitback.HeadSHA(b.origin); h != head || b.read(doc) != before || len(after) != len(evs) || gitOut(b.t, b.repoDir, "status", "--porcelain") != "" {
		b.t.Fatalf("the refusal left something behind")
	}
	return err.Error()
}

func (b draftBackend) approve() {
	b.t.Helper()
	if err := keepApprovedSpec(b.repoDir, "F-0001"); err != nil {
		b.t.Fatal(err)
	}
	if err := store.AppendEvent(b.repoDir, domain.NewEvent("F-0001", "feature.approved", nil, "ana")); err != nil {
		b.t.Fatal(err)
	}
	b.commit("approve")
}

func (b draftBackend) commit(msg string) {
	b.t.Helper()
	if _, err := gitback.CommitAndPush(b.repoDir, msg); err != nil {
		b.t.Fatal(err)
	}
}

func (b draftBackend) lastEvent() domain.Event {
	evs, _ := store.ReadEvents(b.repoDir)
	return evs[len(evs)-1]
}

// F-0714 crit. 4, 5
func TestDraftCheckRefusalSaysWhoAndWhatItCauses(t *testing.T) {
	for _, tc := range []struct {
		state    domain.FeatureState
		doc      string
		approved bool
		effect   string
	}{
		{domain.StateCandidate, "spec", false, "candidate: the spec is still a draft, with no approval"},
		{domain.StateApproved, "spec", false, "approved: this write stales the approval, and the owner has to re-approve"},
		{domain.StateApproved, "spec", true, "approved: this write stales the approval, and the owner has to re-approve"},
		{domain.StateApproved, "plan", false, "approved: the plan amend takes effect at once, with no re-approval"},
		{domain.StateInDevelopment, "spec", true, "in_development: the spec amend takes effect at once, with no re-approval"},
		{domain.StateInDevelopment, "plan", false, "in_development: the plan amend takes effect at once, with no re-approval"},
		{domain.StateImplemented, "spec", false, "implemented: this write sends the card back to development"},
		{domain.StateImplemented, "plan", false, "implemented: this write sends the card back to development"},
		{domain.StateImplemented, "result", false, "implemented: the result is the text the owner reads at the accept"},
	} {
		t.Run(fmt.Sprintf("%s-%s-%v", tc.state, tc.doc, tc.approved), func(t *testing.T) {
			b := newDraftBackend(t, tc.state)
			draft, base := b.draft(tc.doc, "Mine."), b.base(tc.doc)
			as(t, "sess-other-1234")
			var theirs []string
			for i := range 23 {
				theirs = append(theirs, fmt.Sprintf("Theirs %02d.", i))
			}
			b.must(tc.doc, b.draft(tc.doc, theirs...), nil)
			asPerson(t)
			// A spec or plan write on a Ready card sends it back: put it back there.
			if tc.state == domain.StateImplemented && tc.doc != "result" {
				if err := store.SaveFeature(b.repoDir, store.Feature{ID: "F-0001", Title: "Feature F-0001", State: tc.state}); err != nil {
					t.Fatal(err)
				}
				b.commit("state")
			}
			if tc.approved {
				b.approve()
			}
			as(t, "sess-me")
			msg := b.refused(tc.doc, draft, &DraftBase{Hash: base},
				"the "+tc.doc+" of F-0001 changed after the version your draft starts from ("+base+", now "+b.base(tc.doc)+"): nothing was written",
				"last written by agent:m, session sess-oth, ", " UTC", tc.effect,
				"\n- Theirs 00.\n", "- Theirs 19.\n", "3 more",
				"'cerne show F-0001 --doc "+tc.doc+" > <file>'", "add --base "+b.base(tc.doc))
			if strings.Contains(msg, "Theirs 20.") {
				t.Errorf("more than 20 lines:\n%s", msg)
			}
			if got := strings.Contains(msg, "a human approved this text on "); got != tc.approved {
				t.Errorf("approval shown = %v, want %v:\n%s", got, tc.approved, msg)
			}
		})
	}
}

// F-0714 crit. 6
func TestDraftCheckDeclaredBase(t *testing.T) {
	b := newDraftBackend(t, domain.StateInDevelopment)
	old := b.base("spec")
	draft := b.draft("spec", "Mine.")
	as(t, "sess-other")
	b.must("spec", b.draft("spec", "Theirs."), nil)
	as(t, "sess-me")
	named := b.base("spec")
	b.refused("spec", draft, &DraftBase{Hash: old, Declared: true}, "- Theirs.")
	as(t, "sess-other")
	b.must("spec", b.draft("spec", "Theirs again."), nil)
	as(t, "sess-me")
	b.refused("spec", draft, &DraftBase{Hash: named, Declared: true}, "Theirs again.")
	b.must("spec", draft, &DraftBase{Hash: b.base("spec"), Declared: true})
	if got := b.lastEvent().Payload["base"]; got != "declared" {
		t.Errorf("event base = %q", got)
	}
	b.must("spec", b.draft("spec", "More."), &DraftBase{Hash: b.base("spec")})
	if got := b.lastEvent().Payload["base"]; got != "" {
		t.Errorf("a base read from the draft is not declared: %q", got)
	}

	// --force does not skip this check, and --base does not skip the session guard.
	stale := b.base("spec")
	draft = b.draft("spec", "Mine two.")
	as(t, "sess-other")
	b.must("spec", b.draft("spec", "Theirs three."), nil)
	as(t, "sess-me")
	if _, _, _, _, err := AmendFeatureDoc(b.repoDir, b.projDir, "F-0001", "spec", draft, "r", true, &DraftBase{Hash: stale}); !errors.Is(err, ErrContentConflict) {
		t.Errorf("--force: %v", err)
	}
	if err := store.SaveWork(b.repoDir, store.Work{ID: "W-0001", Actor: "agent:other", State: domain.WorkActive, Refs: []string{"F-0001"}, Title: "t"}); err != nil {
		t.Fatal(err)
	}
	b.commit("work")
	if err := b.write("spec", draft, &DraftBase{Hash: b.base("spec"), Declared: true}); !errors.Is(err, ErrActiveWorkElsewhere) {
		t.Errorf("--base: %v", err)
	}
}

// F-0714 crit. 7
func TestDraftCheckWithoutABase(t *testing.T) {
	b := newDraftBackend(t, domain.StateInDevelopment)
	draft := b.draft("plan", "Mine.")
	b.refused("plan", strings.Replace(b.read("plan"), "Corpo real", "Outro", 1), &DraftBase{},
		"does not say which version it starts from", `last written by the commit "seed F-0001", `, "- Corpo real")

	as(t, "sess-me")
	b.must("plan", draft, &DraftBase{})
	d := &DraftBase{}
	b.must("plan", b.draft("plan", "Other."), d)
	if d.Warning != "" || !strings.Contains(b.read("plan"), "Other.") {
		t.Errorf("own last write: warning %q", d.Warning)
	}

	cut := strings.Replace(b.read("plan"), "Other.\n", "", 1)
	as(t, "sess-other")
	b.refused("plan", cut, &DraftBase{}, "last written by agent:m, session sess-me, ", "- Other.")

	// The same actor with a session on one side only, then on neither: write and warn.
	for _, sess := range []string{"", ""} {
		as(t, sess)
		d = &DraftBase{}
		b.must("plan", strings.Replace(b.read("plan"), "# Doc", "# Doc\n\nAgain "+b.base("plan")+".", 1), d)
		if !strings.Contains(d.Warning, "could not check") {
			t.Errorf("warning = %q", d.Warning)
		}
	}
	b.must("plan", cut, &DraftBase{})
}

// F-0714 crit. 4
func TestDraftCheckAgentsWithoutASessionAndThePersonAtTheTerminal(t *testing.T) {
	for _, agent := range []bool{true, false} {
		b := newDraftBackend(t, domain.StateInDevelopment)
		if agent {
			as(t, "")
		}
		base := b.base("spec")
		draft := b.draft("spec", "One.")
		b.must("spec", draft, &DraftBase{Hash: base})
		d := &DraftBase{Hash: base}
		b.must("spec", strings.Replace(draft, "One.", "Two.", 1), d)
		if agent != strings.Contains(d.Warning, "could not tell") {
			t.Errorf("agent %v: warning = %q", agent, d.Warning)
		}
	}
}

// F-0714 crit. 4, 8
func TestDraftCheckTwoSessionsFromTheSameVersion(t *testing.T) {
	for _, tc := range []struct {
		state domain.FeatureState
		doc   string
	}{{domain.StateCandidate, "spec"}, {domain.StateInDevelopment, "spec"}, {domain.StateInDevelopment, "plan"}, {domain.StateImplemented, "result"}} {
		b := newDraftBackend(t, tc.state)
		base := b.base(tc.doc)
		first, second := b.draft(tc.doc, "A."), b.draft(tc.doc, "B.")
		as(t, "sess-a")
		b.must(tc.doc, first, &DraftBase{Hash: base})
		as(t, "sess-b")
		b.refused(tc.doc, second, &DraftBase{Hash: base}, "- A.")

		// B writes over keeping A's text; A sends the old draft again.
		b.must(tc.doc, b.draft(tc.doc, "B."), &DraftBase{Hash: b.base(tc.doc)})
		as(t, "sess-a")
		b.refused(tc.doc, first, &DraftBase{Hash: base}, "- B.")
	}
}

// F-0714 crit. 5, 7
func TestDraftCheckResultDraftedBeforeTheComplete(t *testing.T) {
	for _, stamped := range []bool{false, true} {
		b := newDraftBackend(t, domain.StateImplemented)
		as(t, "sess-me")
		b.must("result", b.draft("result", "Mine."), &DraftBase{Hash: b.base("result")})
		draft := b.draft("result", "Rewritten.")
		// The complete's delivery block: a commit with no author event.
		if err := os.WriteFile(FeatureDocPath(b.repoDir, "F-0001", "result.md"), []byte(b.read("result")+"\n## Delivery\n\ncommit abc\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		b.commit("cerne: complete F-0001")
		want := `last written by the commit "cerne: complete F-0001", `
		if stamped {
			if _, _, err := AmendFeatureResult(b.repoDir, b.projDir, "F-0001", b.read("result")+"\ncost: 1\n", cost.ReasonStamp); err != nil {
				t.Fatal(err)
			}
			want = "last written by cerne itself: " + cost.ReasonStamp + ", "
		}
		b.refused("result", draft, &DraftBase{}, want, "- commit abc")
	}
}

// F-0714 crit. 9
func TestDraftCheckLeavesCernesOwnWritesAlone(t *testing.T) {
	b := newDraftBackend(t, domain.StateImplemented)
	as(t, "sess-other")
	b.must("result", b.draft("result", "Theirs."), &DraftBase{Hash: b.base("result")})
	as(t, "sess-me")
	for _, reason := range []string{cost.ReasonStamp, cost.ReasonRolesBackfill, cost.ReasonEffortBackfill} {
		body := strings.Replace(b.read("result"), "Theirs.", "cerne_base: x\n"+reason, 1)
		body = strings.Replace(body, "cerne_id: F-0001", "cerne_id: F-0001\ncerne_base: 0123456789ab", 1)
		if _, changed, err := AmendFeatureResult(b.repoDir, b.projDir, "F-0001", body, reason); err != nil || !changed {
			t.Fatalf("%s: %v", reason, err)
		}
		b.must("result", b.draft("result", "Theirs."), nil)
	}
}

// F-0714 crit. 10
func TestDraftCheckSameTextIsANoOpWhateverTheBase(t *testing.T) {
	for _, tc := range []struct {
		state domain.FeatureState
		doc   string
	}{{domain.StateCandidate, "spec"}, {domain.StateInDevelopment, "plan"}, {domain.StateImplemented, "result"}} {
		b := newDraftBackend(t, tc.state)
		if tc.doc != "plan" {
			// The command stores its stamp first: the seed has no frontmatter.
			b.must(tc.doc, b.read(tc.doc), nil)
		} else {
			b.must(tc.doc, b.draft(tc.doc, "x"), nil)
		}
		head, _ := gitback.HeadSHA(b.origin)
		b.must(tc.doc, b.read(tc.doc), &DraftBase{Hash: "000000000000", Declared: true})
		if h, _ := gitback.HeadSHA(b.origin); h != head {
			t.Errorf("%s: an equal draft wrote", tc.doc)
		}
	}
}

// F-0714 crit. 4, 7
func TestDraftCheckFirstSpecOverTheTemplate(t *testing.T) {
	b := newDraftBackend(t, domain.StateCandidate)
	if err := writeSpecStub(b.repoDir, "F-0001", "Feature F-0001", false); err != nil {
		t.Fatal(err)
	}
	b.commit("cerne: new F-0001")
	as(t, "sess-me")
	b.must("spec", "## Problema\n\nDo zero.\n", &DraftBase{})

	b = newDraftBackend(t, domain.StateCandidate)
	stub := "---\ncerne_id: F-0001\n---\n\n" + strings.Replace(stubOf(t, b), "\n## Objetivo", "\nContexto de outra pessoa.\n\n## Objetivo", 1)
	if err := os.WriteFile(FeatureDocPath(b.repoDir, "F-0001", "spec.md"), []byte(stub), 0o644); err != nil {
		t.Fatal(err)
	}
	b.commit("cerne: new F-0001")
	as(t, "sess-me")
	msg := b.refused("spec", "## Problema\n\nDo zero.\n", &DraftBase{}, "- Contexto de outra pessoa.")
	if strings.Count(msg, "\n- ") != 1 {
		t.Errorf("only their line is shown:\n%s", msg)
	}
}

func stubOf(t *testing.T, b draftBackend) string {
	t.Helper()
	if err := writeSpecStub(b.repoDir, "F-0001", "Feature F-0001", false); err != nil {
		t.Fatal(err)
	}
	_, stub, _ := strings.Cut(b.read("spec"), "---\n\n")
	return stub
}

// The case that motivated F-0714, in invented text of the same shape: one
// session takes a draft, another amends, the owner approves that text, the card
// starts and the first session amends with its old draft. Four lines of the
// approved text would be gone.
//
// F-0714 crit. 4, 5
// F-0719 crit. 2
func TestDraftCheckOldDraftOverAnApprovedAmend(t *testing.T) {
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("testdata", "f0714", name))
		if err != nil {
			t.Fatal(err)
		}
		return "---\ncerne_id: F-0001\n---\n\n" + string(data)
	}
	b := newDraftBackend(t, domain.StateApproved)
	as(t, "sess-a")
	b.must("spec", read("base.md"), nil)
	draftedAt := b.base("spec")
	as(t, "sess-b")
	b.must("spec", read("theirs.md"), &DraftBase{Hash: draftedAt})
	asPerson(t)
	b.approve()
	f, err := store.LoadFeature(b.repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	f.State = domain.StateInDevelopment
	if err := store.SaveFeature(b.repoDir, f); err != nil {
		t.Fatal(err)
	}
	b.commit("cerne: start F-0001")
	as(t, "sess-a")
	msg := b.refused("spec", read("draft.md"), &DraftBase{Hash: draftedAt},
		"last written by agent:m, session sess-b, ", "a human approved this text on ",
		"in_development: the spec amend takes effect at once, with no re-approval",
		"- 2. WHEN a shelf is below its minimum, THE SYSTEM SHALL open the report with it. The opening block is not counted as a shelf line.\n",
		"- - The opening block adds no shelf line to the count (criterion 2).\n")
	if strings.Contains(msg, "--merge") {
		t.Errorf("the two edits cross: no merge to offer:\n%s", msg)
	}
	if got := strings.Count(msg, "\n- "); got != 4 {
		t.Errorf("lost lines = %d, want 4:\n%s", got, msg)
	}
}

// F-0803 crit. 4: an unfilled plan.md of either model, in either language, with
// or without children, holds nothing anybody wrote.
func TestStubLinesOfOldAndNewEmptyPlan(t *testing.T) {
	b := newDraftBackend(t, domain.StateApproved)
	if err := store.SaveFeature(b.repoDir, store.Feature{ID: "T-0002", Title: "Child", State: domain.StateCandidate, Parent: "F-0001"}); err != nil {
		t.Fatal(err)
	}
	f, err := store.LoadFeature(b.repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	isStub := stubLines(b.repoDir, f, "plan")
	for _, l := range []doclang.Lang{doclang.PT, doclang.EN} {
		for _, children := range [][]plantmpl.EpicChild{nil, {{ID: "T-0002", Title: "Child"}}} {
			for _, stub := range []string{
				plantmpl.StubForEpicIn(l, f.Title, children),
				plantmpl.LegacyStubForEpicIn(l, f.Title, children),
			} {
				for line := range strings.SplitSeq(stub, "\n") {
					if !isStub(line) {
						t.Errorf("%s (%d children): template line counts as text: %q", l, len(children), line)
					}
				}
			}
		}
	}
}
