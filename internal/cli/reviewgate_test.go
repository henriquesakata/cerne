package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/verbs"
)

var newCardID = regexp.MustCompile(`[FETB]-\d{4}`)

// humanCard registers a candidate a person asked for, with a written spec;
// args are extra flags.
func humanCard(t *testing.T, projDir, verb, title, body string, args ...string) string {
	t.Helper()
	full := append([]string{verb, "new", title, "--file", writeBodyFile(t, body), "--facet", "code", "--component", "store", "--on-behalf", "please", "--dir", projDir}, args...)
	out, err := execCerne(t, full...)
	if err != nil {
		t.Fatalf("%s new: %v\n%s", verb, err, out)
	}
	return newCardID.FindString(out)
}

// round records a review round and returns what the command printed.
func round(t *testing.T, projDir, id, verdict string, more ...string) string {
	t.Helper()
	args := append([]string{"spec", "review", id, "--verdict", verdict, "--file", writeBodyFile(t, "findings\n"), "--dir", projDir}, more...)
	out, err := execCerne(t, args...)
	if err != nil {
		t.Fatalf("spec review %s: %v\n%s", id, err, out)
	}
	return out
}

func nextOf(t *testing.T, projDir, id string) app.Step {
	t.Helper()
	out, err := execCerne(t, "next", id, "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("next %s: %v\n%s", id, err, out)
	}
	var s app.Step
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("next json: %v\n%s", err, out)
	}
	return s
}

func stateOf(t *testing.T, repoDir, id string) domain.FeatureState {
	t.Helper()
	return loadCard(t, repoDir, id).State
}

// F-0810 crit. 3, 12: a confirmed round approves in the same command and marks
// who approved.
func TestReviewRoundApprovesTheCard(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Approved by review", reviewedSpecBody)
	t.Setenv("CERNE_ACTOR", "agent")
	out := round(t, projDir, id, "approve")
	f := loadCard(t, repoDir, id)
	files := reviewFiles(t, repoDir, id)
	if f.State != domain.StateApproved || f.ApprovedVia != "review" || len(files) != 1 || !strings.HasSuffix(files[0], f.ApprovedReview) || f.Hold == nil || f.Hold.On {
		t.Fatalf("card = %+v, files %v\n%s", f, files, out)
	}
	for _, want := range []string{id + " approved by the spec review", "next: "} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	var via map[string]string
	for _, ev := range evs {
		if ev.EntityID == id && ev.Type == "feature.approved" {
			via = ev.Payload
		}
	}
	if via["via"] != "review" || via["file"] != f.ApprovedReview {
		t.Errorf("event payload = %v", via)
	}
	show, err := execCerne(t, "show", id, "--dir", projDir)
	if err != nil || !strings.Contains(show, "approved: by the spec review ("+f.ApprovedReview+")") || !strings.Contains(show, "asked: please") {
		t.Errorf("show: %v\n%s", err, show)
	}
}

// F-0810 crit. 2, 3: each condition missing alone keeps the card a candidate
// and the command says it.
func TestReviewRoundLeavesACandidateAndSaysWhy(t *testing.T) {
	light := strings.Replace(reviewedSpecBody, "**Nível:** padrão", "**Nível:** leve", 1)
	noLevel := strings.Replace(reviewedSpecBody, "**Nível:** padrão\n\n", "", 1)
	question := strings.Replace(reviewedSpecBody, "1. QUANDO", "[ESCLARECER: qual arquivo?]\n\n1. QUANDO", 1)
	for name, c := range map[string]struct {
		body    string
		setup   func(t *testing.T, projDir, repoDir, id string)
		verdict string
		want    []string
	}{
		"agent origin": {reviewedSpecBody, func(t *testing.T, projDir, _, id string) {
			mustExec(t, projDir, "feature", "set", id, "--origin", "agent")
		}, "approve", []string{"origin is not human"}},
		"on hold": {reviewedSpecBody, func(t *testing.T, projDir, _, id string) {
			mustExec(t, projDir, "feature", "set", id, "--hold", "on")
		}, "approve", []string{"on hold", "cerne feature set "}},
		"says nothing": {reviewedSpecBody, func(t *testing.T, projDir, repoDir, id string) {
			forgetHold(t, projDir, repoDir, id)
		}, "approve", []string{"waits to be released"}},
		"untagged": {reviewedSpecBody, func(t *testing.T, projDir, _, id string) {
			mustExec(t, projDir, "feature", "retag", id, "--facet", "", "--component", "")
		}, "approve", []string{"untagged:"}},
		"open question": {question, nil, "approve", []string{"open-clarification:"}},
		"no level":      {noLevel, nil, "approve", []string{"level-missing:"}},
		"asks changes":  {reviewedSpecBody, nil, "request-changes", nil},
		"request then approve": {reviewedSpecBody, func(t *testing.T, projDir, _, id string) {
			round(t, projDir, id, "request-changes")
		}, "approve", []string{"asked for changes and another approved"}},
		"third request": {reviewedSpecBody, func(t *testing.T, projDir, _, id string) {
			for range 3 {
				round(t, projDir, id, "request-changes", "--spec-changed")
			}
		}, "approve", []string{"3 rounds asked for changes"}},
		"two requests": {reviewedSpecBody, func(t *testing.T, projDir, _, id string) {
			for range 2 {
				round(t, projDir, id, "request-changes", "--spec-changed")
			}
		}, "approve", nil},
		"light":       {light, nil, "approve", nil},
		"review off":  {reviewedSpecBody, onSetting("gates.spec_review", "off"), "approve", nil},
		"review must": {reviewedSpecBody, onSetting("gates.spec_review", "required"), "approve", nil},
		"screen round after": {reviewedSpecBody, func(t *testing.T, _, repoDir, id string) {
			writeArtifact(t, repoDir, id, "roast-20991231T000000Z.md", "Rodada: 2099-12-31T00:00:00Z\n\n## x\n")
		}, "approve", nil},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			id := humanCard(t, projDir, "feature", "Card "+name, c.body)
			if c.setup != nil {
				c.setup(t, projDir, repoDir, id)
			}
			t.Setenv("CERNE_ACTOR", "agent")
			out := round(t, projDir, id, c.verdict)
			approved := c.verdict == "approve" && c.want == nil
			if got := stateOf(t, repoDir, id) == domain.StateApproved; got != approved {
				t.Fatalf("approved = %v, want %v\n%s", got, approved, out)
			}
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
			if name != "third request" && name != "request then approve" && len(reviewFiles(t, repoDir, id)) == 0 {
				t.Error("the round was not recorded")
			}
		})
	}
}

// F-0810 crit. 2: a round that read an earlier text approves nothing.
func TestReviewOfAnEarlierTextApprovesNothing(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Earlier text", reviewedSpecBody)
	out := round(t, projDir, id, "approve", "--spec-changed")
	if stateOf(t, repoDir, id) != domain.StateCandidate || !strings.Contains(out, "no spec review round on the current text") {
		t.Fatalf("%s\n%s", stateOf(t, repoDir, id), out)
	}
}

// F-0810 crit. 4: an agent's approve needs the conditions, --force skips
// none, and the fix of an impediment opens it with no new round.
func TestAgentApproveUnderReview(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Typed approve", reviewedSpecBody)
	mustExec(t, projDir, "feature", "retag", id, "--facet", "", "--component", "")
	round(t, projDir, id, "approve")
	t.Setenv("CERNE_ACTOR", "agent")
	for _, args := range [][]string{{"feature", "approve", id}, {"feature", "approve", id, "--force"}} {
		_, err := execCerne(t, append(args, "--dir", projDir)...)
		if !errors.Is(err, app.ErrHumanGate) || !strings.Contains(err.Error(), "untagged:") {
			t.Fatalf("%v: err = %v", args, err)
		}
	}
	if stateOf(t, repoDir, id) != domain.StateCandidate {
		t.Fatal("a refused approve wrote")
	}
	mustExec(t, projDir, "feature", "retag", id, "--facet", "code", "--component", "store")
	mustExec(t, projDir, "feature", "approve", id)
	if f := loadCard(t, repoDir, id); f.State != domain.StateApproved || f.ApprovedVia != "review" || f.ApprovedReview == "" {
		t.Fatalf("card = %+v", f)
	}
}

// F-0810 crit. 4: a task left behind is approved only under an approved
// parent; a bug with the check off waits for a person.
func TestAgentApproveTaskAndBugUnderReview(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	epic := humanCard(t, projDir, "epic", "Parent of tasks", reviewedSpecBody)
	task := humanCard(t, projDir, "task", "Task left behind", reviewedSpecBody, "--parent", epic)
	mustExec(t, projDir, "feature", "retag", task, "--facet", "", "--component", "")
	mustExec(t, projDir, "feature", "approve", epic) // a person: the untagged task stays
	mustExec(t, projDir, "feature", "retag", task, "--facet", "code", "--component", "store")
	setSetting(t, projDir, "gates.bug_check", "off")
	b := agentBug(t, projDir, "A bug the agent found")
	t.Setenv("CERNE_ACTOR", "agent")
	mustExec(t, projDir, "feature", "approve", task)
	if stateOf(t, repoDir, task) != domain.StateApproved {
		t.Fatal("the task was not approved")
	}
	if _, err := execCerne(t, "feature", "approve", b, "--force", "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
		t.Fatalf("bug approve: %v", err)
	}
}

// F-0810 crit. 4: a task is the agent's to approve only as a candidate left
// behind. A changed spec, or an approval with no recorded text, is not renewed
// with no review on any card.
func TestAgentRenewsNothingUnreviewed(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	parent := humanCard(t, projDir, "feature", "Parent of a task", reviewedSpecBody)
	mustExec(t, projDir, "feature", "approve", parent)
	task := humanCard(t, projDir, "task", "Task of the parent", reviewedSpecBody, "--parent", parent)
	if stateOf(t, repoDir, task) != domain.StateApproved {
		t.Fatal("the task was not born approved")
	}
	refused := func(id, when string) {
		t.Helper()
		t.Setenv("CERNE_ACTOR", "agent")
		if _, err := execCerne(t, "feature", "approve", id, "--force", "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
			t.Errorf("%s, %s: %v", id, when, err)
		}
		t.Setenv("CERNE_ACTOR", "human")
	}
	if err := os.Remove(store.ApprovedSpecPath(repoDir, parent)); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	refused(parent, "no recorded text")
	refused(task, "no recorded text")
	mustExec(t, projDir, "feature", "approve", task) // a person records it
	writeDoc(t, repoDir, task, "spec.md", "---\ncerne_id: "+task+"\n---\n\n"+reviewedSpecBody+"\nApaga os backups.\n")
	commitBackend(t, repoDir)
	refused(task, "changed spec")
}

func onSetting(id, v string) func(t *testing.T, projDir, repoDir, card string) {
	return func(t *testing.T, projDir, _, _ string) { setSetting(t, projDir, id, v) }
}

// forgetHold rewrites card as an older binary would: with no hold field.
func forgetHold(t *testing.T, projDir, repoDir, id string) {
	t.Helper()
	rewriteCard(t, projDir, repoDir, id, func(f *store.Feature) { f.Hold = nil })
}

func rewriteCard(t *testing.T, projDir, repoDir, id string, edit func(*store.Feature)) {
	t.Helper()
	err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			return "", err
		}
		edit(&f)
		return "test: edit", store.SaveFeature(repoDir, f)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// F-0810 crit. 5: every creation path writes the card released, --hold on the
// three commands marks it.
func TestCreationWritesTheHold(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	held := func(id string) bool {
		f := loadCard(t, repoDir, id)
		if f.Hold == nil || f.Hold.By == "" || f.Hold.At.IsZero() {
			t.Fatalf("%s hold = %+v", id, f.Hold)
		}
		return f.Hold.On
	}
	if held(humanCard(t, projDir, "feature", "Born released", reviewedSpecBody)) {
		t.Error("born on hold")
	}
	if !held(humanCard(t, projDir, "feature", "Born on hold", reviewedSpecBody, "--hold")) {
		t.Error("--hold did not mark the feature")
	}
	if !held(humanCard(t, projDir, "epic", "Another epic, parked", reviewedSpecBody, "--hold")) {
		t.Error("--hold did not mark the epic")
	}
}

// F-0810 crit. 5, 13: idea promote takes --hold and --on-behalf, and show says
// the words the card was asked with.
func TestPromoteIdeaHoldAndOnBehalf(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	out := execCerneOKOut(t, "idea", "new", "Export the report", "--facet", "code", "--component", "store", "--dir", projDir)
	idea := regexp.MustCompile(`I-\d{4}`).FindString(out)
	t.Setenv("CERNE_ACTOR", "agent")
	out = execCerneOKOut(t, "idea", "promote", idea, "--hold", "--on-behalf", "promote it, for later", "--dir", projDir)
	f := loadCard(t, repoDir, newCardID.FindString(strings.SplitN(out, "->", 2)[1]))
	if f.Origin != "human" || f.Hold == nil || !f.Hold.On {
		t.Fatalf("card = %+v\n%s", f, out)
	}
	show := execCerneOKOut(t, "show", f.ID, "--dir", projDir)
	if !strings.Contains(show, "asked: promote it, for later") || !strings.Contains(show, "on hold") {
		t.Errorf("show:\n%s", show)
	}
}

// F-0810 crit. 6: a held idea of an issue holds the sync of its card too.
func TestPromoteLinkedIdeaOnHold(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	out := execCerneOKOut(t, "idea", "new", "Export the report", "--facet", "code", "--component", "store", "--dir", projDir)
	idea := regexp.MustCompile(`I-\d{4}`).FindString(out)
	err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		i, err := store.LoadIdea(repoDir, idea)
		if err != nil {
			return "", err
		}
		i.Mirror = &store.MirrorRef{Tracker: "jira", Kind: "jira", ID: "AB-1", URL: "https://x/AB-1"}
		return "test: link", store.SaveIdea(repoDir, i)
	})
	if err != nil {
		t.Fatal(err)
	}
	out = execCerneOKOut(t, "idea", "promote", idea, "--hold", "--dir", projDir)
	f := loadCard(t, repoDir, newCardID.FindString(strings.SplitN(out, "->", 2)[1]))
	if f.Mirror == nil || !f.ApprovalHeld {
		t.Fatalf("the sync is not held: %+v", f)
	}
}

// F-0810 crit. 5: marking is free, releasing is the person's, and a release
// that meets the conditions approves in the same write.
func TestSetHold(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Hold and release", reviewedSpecBody)
	t.Setenv("CERNE_ACTOR", "agent")
	mustExec(t, projDir, "feature", "set", id, "--hold", "on")
	round(t, projDir, id, "approve")
	if stateOf(t, repoDir, id) != domain.StateCandidate {
		t.Fatal("a held card was approved")
	}
	if _, err := execCerne(t, "feature", "set", id, "--hold", "off", "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
		t.Fatalf("release with no quote: %v", err)
	}
	out := execCerneOKOut(t, "feature", "set", id, "--hold", "off", "--on-behalf", "you may do it now", "--dir", projDir)
	f := loadCard(t, repoDir, id)
	if f.State != domain.StateApproved || f.ApprovedVia != "review" || f.Hold == nil || f.Hold.On || !strings.Contains(out, "approved by the spec review") {
		t.Fatalf("card = %+v\n%s", f, out)
	}
	evs, _ := store.ReadEvents(repoDir)
	found := false
	for _, ev := range evs {
		found = found || ev.EntityID == id && ev.Type == "feature.hold" && ev.Payload["hold"] == "off" && ev.Payload["on_behalf"] == "you may do it now"
	}
	if !found {
		t.Error("the release event lacks the quote")
	}
	// Outside candidate, or a task, is refused.
	for _, args := range [][]string{{"feature", "set", id, "--hold", "on"}} {
		if _, err := execCerne(t, append(args, "--dir", projDir)...); !errors.Is(err, app.ErrHold) {
			t.Errorf("%v: %v", args, err)
		}
	}
	epic := humanCard(t, projDir, "epic", "Epic with a task", reviewedSpecBody)
	task := humanCard(t, projDir, "task", "Its task", reviewedSpecBody, "--parent", epic)
	if _, err := execCerne(t, "feature", "set", task, "--hold", "on", "--dir", projDir); !errors.Is(err, app.ErrHold) {
		t.Errorf("hold a task: %v", err)
	}
	if _, err := execCerne(t, "feature", "set", epic, "--hold", "maybe", "--dir", projDir); !errors.Is(err, app.ErrHold) {
		t.Errorf("--hold maybe: %v", err)
	}
}

// F-0810 crit. 5: a candidate that says nothing is held only under review.
func TestAbsentHoldOnlyUnderReview(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Old card", reviewedSpecBody)
	forgetHold(t, projDir, repoDir, id)
	if s := nextOf(t, projDir, id); s.Actor != app.ActorHuman || !strings.Contains(s.Step, "waits to be released") {
		t.Errorf("next = %+v", s)
	}
	setSetting(t, projDir, "gates.approve", "auto")
	t.Setenv("CERNE_ACTOR", "agent")
	mustExec(t, projDir, "feature", "approve", id)
}

// F-0810 crit. 2, 6: an epic on hold holds its children; a candidate child of
// an epic past candidacy is free.
func TestEpicHoldHoldsChildren(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	epic := humanCard(t, projDir, "epic", "Held epic", reviewedSpecBody, "--hold")
	child := humanCard(t, projDir, "feature", "Child of held", reviewedSpecBody, "--parent", epic)
	t.Setenv("CERNE_ACTOR", "agent")
	out := round(t, projDir, child, "approve")
	if stateOf(t, repoDir, child) != domain.StateCandidate || !strings.Contains(out, "cerne feature set "+epic+" --hold off") {
		t.Fatalf("%s\n%s", stateOf(t, repoDir, child), out)
	}
	setSetting(t, projDir, "gates.approve", "auto")
	if _, err := execCerne(t, "feature", "approve", child, "--dir", projDir); !errors.Is(err, app.ErrHumanGate) || !strings.Contains(err.Error(), "on hold") {
		t.Fatalf("auto approve of a child of a held epic: %v", err)
	}
}

// F-0810 crit. 6: a held card refuses an agent under every value; a person's
// approve releases it; an epic a person approves leaves the held child.
func TestHoldAgainstEveryGate(t *testing.T) {
	for _, gate := range []string{"review", "human", "auto", "tracker"} {
		t.Run(gate, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			setSetting(t, projDir, "gates.approve", gate)
			id := humanCard(t, projDir, "feature", "Held "+gate, reviewedSpecBody, "--hold")
			t.Setenv("CERNE_ACTOR", "agent")
			if _, err := execCerne(t, "feature", "approve", id, "--force", "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
				t.Fatalf("agent approve: %v", err)
			}
			t.Setenv("CERNE_ACTOR", "")
			mustExec(t, projDir, "feature", "approve", id)
			if f := loadCard(t, repoDir, id); f.State != domain.StateApproved || f.Hold == nil || f.Hold.On {
				t.Fatalf("card = %+v", f)
			}
		})
	}
}

// F-0810 crit. 6
func TestPersonApprovesEpicAndHeldChildStays(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	epic := humanCard(t, projDir, "epic", "Epic with held child", reviewedSpecBody)
	held := humanCard(t, projDir, "feature", "Parked delivery", reviewedSpecBody, "--parent", epic, "--hold")
	out := execCerneOKOut(t, "feature", "approve", epic, "--dir", projDir)
	if stateOf(t, repoDir, held) != domain.StateCandidate || !strings.Contains(out, held+" stays in candidate: it is on hold") {
		t.Fatalf("%s\n%s", stateOf(t, repoDir, held), out)
	}
}

// F-0810 crit. 6: the check of a held bug is recorded and does not approve;
// on a linked card the mark holds the sync.
func TestHeldBugAndLinkedCard(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	b := agentBug(t, projDir, "A held bug")
	t.Setenv("CERNE_ACTOR", "agent")
	mustExec(t, projDir, "feature", "set", b, "--hold", "on")
	out := execCerneOKOut(t, "bug", "verify", b, "--verdict", "confirmed", "--source", "the spec", "--file", writeBodyFile(t, "ran it\n"), "--dir", projDir)
	if stateOf(t, repoDir, b) != domain.StateCandidate || !strings.Contains(out, "on hold") {
		t.Fatalf("%s\n%s", stateOf(t, repoDir, b), out)
	}
	id := humanCard(t, projDir, "feature", "Linked card", reviewedSpecBody)
	linkIssue(t, projDir, repoDir, id)
	mustExec(t, projDir, "feature", "set", id, "--hold", "on")
	if !loadCard(t, repoDir, id).ApprovalHeld {
		t.Error("the sync is not held")
	}
}

// F-0810 crit. 7, 8: a card sent back to the Backlog waits, so the round that
// approved it does not approve it again; an amended approved card is renewed
// by a new round.
func TestRevertHoldsAndAmendRenews(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Back and forth", reviewedSpecBody)
	t.Setenv("CERNE_ACTOR", "agent")
	round(t, projDir, id, "approve")
	mustExec(t, projDir, "feature", "revert", id, "--reason", "not now")
	if f := loadCard(t, repoDir, id); f.State != domain.StateCandidate || f.Hold == nil || !f.Hold.On || f.ApprovedVia != "" || f.ApprovedReview != "" {
		t.Fatalf("card = %+v", f)
	}
	round(t, projDir, id, "approve")
	if stateOf(t, repoDir, id) != domain.StateCandidate {
		t.Fatal("the reverted card was approved again")
	}
	mustExec(t, projDir, "feature", "set", id, "--hold", "off", "--on-behalf", "go")
	if stateOf(t, repoDir, id) != domain.StateApproved {
		t.Fatal("release did not approve")
	}
	amended := strings.Replace(reviewedSpecBody, "Algo real quebra ao salvar.", "Algo real quebra ao salvar e ao abrir.", 1)
	writeDoc(t, repoDir, id, "spec.md", "---\ncerne_id: "+id+"\n---\n\n"+amended)
	commitBackend(t, repoDir)
	if s := nextOf(t, projDir, id); s.Actor != app.ActorAgent || !strings.Contains(s.Step, "no spec review round on the current text") {
		t.Fatalf("next on the stale card = %+v", s)
	}
	mustExec(t, projDir, "feature", "retag", id, "--facet", "", "--component", "")
	if s := nextOf(t, projDir, id); s.Actor != app.ActorAgent || !strings.Contains(s.Step, "untagged") {
		t.Fatalf("next on the stale card with an impediment = %+v", s)
	}
	mustExec(t, projDir, "feature", "retag", id, "--facet", "code", "--component", "store")
	first := loadCard(t, repoDir, id).ApprovedReview
	round(t, projDir, id, "approve")
	if f := loadCard(t, repoDir, id); f.ApprovedReview == first {
		t.Fatalf("not renewed: %+v", f)
	}
}

// F-0810 crit. 9: an epic the review approves takes the ready tasks and only
// the children that meet the conditions themselves.
func TestReviewApprovedEpicCascade(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	epic := humanCard(t, projDir, "epic", "Epic by review", reviewedSpecBody)
	task := humanCard(t, projDir, "task", "Ready task", reviewedSpecBody, "--parent", epic)
	ready := humanCard(t, projDir, "feature", "Ready child", reviewedSpecBody, "--parent", epic)
	bare := humanCard(t, projDir, "feature", "Child with no round", reviewedSpecBody, "--parent", epic)
	// The ready child has its approving round and is still a candidate.
	mustExec(t, projDir, "feature", "set", ready, "--hold", "on")
	round(t, projDir, ready, "approve")
	rewriteCard(t, projDir, repoDir, ready, func(f *store.Feature) { f.Hold.On = false })
	t.Setenv("CERNE_ACTOR", "agent")
	out := round(t, projDir, epic, "approve")
	for id, want := range map[string]domain.FeatureState{epic: domain.StateApproved, task: domain.StateApproved, ready: domain.StateApproved, bare: domain.StateCandidate} {
		if got := stateOf(t, repoDir, id); got != want {
			t.Errorf("%s = %s, want %s\n%s", id, got, want, out)
		}
	}
	if !strings.Contains(out, bare+" stays in candidate: no spec review round") {
		t.Errorf("output lacks the reason of %s:\n%s", bare, out)
	}
	if f := loadCard(t, repoDir, task); f.ApprovedVia != "review" {
		t.Errorf("task = %+v", f)
	}
}

// F-0810 crit. 10: the next step is the first line that applies.
func TestReviewNextStep(t *testing.T) {
	for name, c := range map[string]struct {
		setup   func(t *testing.T, projDir, repoDir, id string)
		actor   string
		want    string
		command string
	}{
		"held before agent origin": {func(t *testing.T, projDir, _, id string) {
			mustExec(t, projDir, "feature", "set", id, "--hold", "on")
			mustExec(t, projDir, "feature", "set", id, "--origin", "agent")
		}, app.ActorHuman, "on hold", ""},
		"agent origin": {func(t *testing.T, projDir, _, id string) {
			mustExec(t, projDir, "feature", "set", id, "--origin", "agent")
		}, app.ActorHuman, "origin is not human", ""},
		"three requests": {func(t *testing.T, projDir, _, id string) {
			for range 3 {
				round(t, projDir, id, "request-changes")
			}
		}, app.ActorHuman, "3 rounds asked for changes", ""},
		"impediment": {func(t *testing.T, projDir, _, id string) {
			mustExec(t, projDir, "feature", "retag", id, "--facet", "", "--component", "")
		}, app.ActorAgent, "untagged", ""},
		"both verdicts": {func(t *testing.T, projDir, repoDir, id string) {
			mustExec(t, projDir, "feature", "set", id, "--hold", "on")
			round(t, projDir, id, "approve")
			round(t, projDir, id, "request-changes")
			rewriteCard(t, projDir, repoDir, id, func(f *store.Feature) { f.Hold.On = false })
		}, app.ActorHuman, "asked for changes and another approved", ""},
		"request only": {func(t *testing.T, projDir, _, id string) {
			round(t, projDir, id, "request-changes")
		}, app.ActorAgent, "fix the spec (run 'cerne pull', edit .docs/current/features/", ""}, // no copy in this checkout: F-0805 crit. 10
		"no round":           {nil, app.ActorAgent, "no spec review round on the current text", ""},
		"required, no round": {onSetting("gates.spec_review", "required"), app.ActorAgent, "no spec review round on the current text", ""},
		"ready": {func(t *testing.T, projDir, repoDir, id string) {
			mustExec(t, projDir, "feature", "retag", id, "--facet", "", "--component", "")
			round(t, projDir, id, "approve")
			mustExec(t, projDir, "feature", "retag", id, "--facet", "code", "--component", "store")
		}, app.ActorAgent, "the spec review approved this text", "cerne feature approve ID"},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			id := humanCard(t, projDir, "feature", "Next "+name, reviewedSpecBody)
			if c.setup != nil {
				c.setup(t, projDir, repoDir, id)
			}
			s := nextOf(t, projDir, id)
			if s.Actor != c.actor || !strings.Contains(s.Step, c.want) || s.Command != strings.Replace(c.command, "ID", id, 1) {
				t.Fatalf("next = %+v, want %s %q", s, c.actor, c.want)
			}
			check, _ := execCerne(t, "feature", "approve", id, "--check", "--dir", projDir)
			if !strings.Contains(check, "Next: "+s.Step) {
				t.Errorf("--check ends otherwise than next:\n%s", check)
			}
		})
	}
}

// F-0810 crit. 10: the block after a birth gives the same step.
func TestBirthBlockGivesTheNextStep(t *testing.T) {
	projDir, _, _ := setupProject(t)
	out := execCerneOKOut(t, "feature", "new", "Born under review", "--file", writeBodyFile(t, reviewedSpecBody), "--facet", "code", "--component", "store", "--on-behalf", "please", "--dir", projDir)
	id := newCardID.FindString(out)
	if s := nextOf(t, projDir, id); !strings.Contains(out, s.Step) {
		t.Errorf("birth block lacks the next step %q:\n%s", s.Step, out)
	}
}

// F-0810 crit. 11: held cards leave CANDIDATES.
func TestHeldCardsInTheQueue(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	free := humanCard(t, projDir, "feature", "Free card", reviewedSpecBody)
	held := humanCard(t, projDir, "feature", "Held card", reviewedSpecBody, "--hold")
	unsaid := humanCard(t, projDir, "feature", "Silent card", reviewedSpecBody)
	forgetHold(t, projDir, repoDir, unsaid)

	out := execCerneOKOut(t, "next", "--dir", projDir)
	if strings.Contains(out, held) || strings.Contains(out, unsaid) || !strings.Contains(out, free) || !strings.Contains(out, "ON HOLD (2)") || !strings.Contains(out, "cerne feature list --hold") {
		t.Errorf("next:\n%s", out)
	}
	out = execCerneOKOut(t, "status", "--dir", projDir)
	if strings.Contains(out, held) || strings.Contains(out, unsaid) || !strings.Contains(out, free) {
		t.Errorf("status:\n%s", out)
	}
	out = execCerneOKOut(t, "feature", "list", "--hold", "--dir", projDir)
	if strings.Contains(out, free) || !strings.Contains(out, held) || !strings.Contains(out, unsaid) {
		t.Errorf("list --hold:\n%s", out)
	}
	for _, args := range [][]string{{"next", "--json"}, {"status", "--json"}, {"status", "--json", "--open"}, {"feature", "list", "--json"}} {
		out = execCerneOKOut(t, append(args, "--dir", projDir)...)
		if !strings.Contains(out, `"on_hold": "marked"`) || !strings.Contains(out, `"on_hold": "unsaid"`) {
			t.Errorf("%v lacks the marks:\n%s", args, out)
		}
	}
}

// F-0810 crit. 15: the Backlog chat records no round and releases nothing.
func TestChatIsDeniedReviewAndRelease(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Chat card", reviewedSpecBody, "--hold")
	t.Setenv("CERNE_ORIGIN", "chat")
	for _, v := range verbs.From(Root()) {
		if v.Path == "spec review" && !v.Lifecycle {
			t.Error("spec review is not a lifecycle verb")
		}
	}
	if _, err := execCerne(t, "feature", "set", id, "--hold", "off", "--on-behalf", "go", "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
		t.Fatalf("release in chat: %v", err)
	}
	mustExec(t, projDir, "feature", "set", id, "--hold", "on")
	out := execCerneOKOut(t, "feature", "new", "Registered by chat", "--context", "c", "--hold", "--dir", projDir)
	if f := loadCard(t, repoDir, newCardID.FindString(out)); f.Hold == nil || !f.Hold.On {
		t.Errorf("chat --hold: %+v", f.Hold)
	}
	free := humanCard(t, projDir, "feature", "Chat next", reviewedSpecBody)
	if s := nextOf(t, projDir, free); s.Actor != app.ActorHuman || !strings.Contains(s.Step, "cerne feature approve "+free) {
		t.Errorf("chat next = %+v", s)
	}
}

func writeArtifact(t *testing.T, repoDir, id, name, body string) {
	t.Helper()
	dir := filepath.Join(repoDir, "content", "artifacts", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
}
