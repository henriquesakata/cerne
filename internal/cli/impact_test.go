package cli

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var (
	canUndo   = []string{"--reversible", "yes", "--structural", "no"}
	cannot    = []string{"--reversible", "no", "--structural", "no", "--why", "it deletes data"}
	structure = []string{"--reversible", "yes", "--structural", "yes", "--why", "a new database"}
)

// tryRound records a round as typed, with no answers added.
func tryRound(t *testing.T, projDir, id, verdict string, more ...string) (string, error) {
	t.Helper()
	args := append([]string{"spec", "review", id, "--verdict", verdict, "--file", writeBodyFile(t, "findings\n"), "--dir", projDir}, more...)
	return execCerne(t, args...)
}

func mustRound(t *testing.T, projDir, id, verdict string, more ...string) string {
	t.Helper()
	out, err := tryRound(t, projDir, id, verdict, more...)
	if err != nil {
		t.Fatalf("spec review %s %v: %v\n%s", id, more, err, out)
	}
	return out
}

// F-0831 crit. 1, 5: the four answers; only "can be undone and is not
// structural" approves, the rest is recorded and waits for a person.
func TestImpactDecidesWhoApproves(t *testing.T) {
	for name, c := range map[string]struct {
		flags    []string
		approved bool
		want     []string
	}{
		"undo, not structural": {canUndo, true, nil},
		"cannot undo":          {cannot, false, []string{"waits for a person", "cannot be undone", "it deletes data", "cerne feature approve "}},
		"structural":           {structure, false, []string{"waits for a person", "is structural", "a new database"}},
		"both": {[]string{"--reversible", "no", "--structural", "yes", "--why", "x"}, false, []string{"cannot be undone and is structural"}},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			id := humanCard(t, projDir, "feature", "Impact "+name, reviewedSpecBody)
			t.Setenv("CERNE_ACTOR", "agent")
			out := mustRound(t, projDir, id, "approve", c.flags...)
			if got := stateOf(t, repoDir, id) == domain.StateApproved; got != c.approved {
				t.Fatalf("approved = %v, want %v\n%s", got, c.approved, out)
			}
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
			evs, err := store.ReadEventsOfType(repoDir, "feature.spec_reviewed")
			if err != nil || len(evs) != 1 {
				t.Fatalf("events = %v, %v", evs, err)
			}
			if p := evs[0].Payload; p["reversible"] != c.flags[1] || p["structural"] != c.flags[3] {
				t.Errorf("event payload = %v", p)
			}
		})
	}
}

// F-0831 crit. 3, 4: an agent's approve with no answers, no reason or a value
// outside yes|no is refused, and writes no file and no event.
func TestImpactAnswersAreDemanded(t *testing.T) {
	long := strings.Repeat("é", 301)
	for name, flags := range map[string][]string{
		"no answers":      nil,
		"one answer":      {"--reversible", "yes"},
		"no reason":       {"--reversible", "no", "--structural", "no"},
		"structural mute": {"--reversible", "yes", "--structural", "yes"},
		"blank reason":    {"--reversible", "no", "--structural", "no", "--why", "  "},
		"bad value":       {"--reversible", "maybe", "--structural", "no"},
		"bad structural":  {"--reversible", "yes", "--structural", "nao"},
		"long reason":     {"--reversible", "no", "--structural", "no", "--why", long},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			id := humanCard(t, projDir, "feature", "Refused "+name, reviewedSpecBody)
			t.Setenv("CERNE_ACTOR", "agent")
			_, err := tryRound(t, projDir, id, "approve", flags...)
			if !errors.Is(err, app.ErrSpecReview) {
				t.Fatalf("err = %v", err)
			}
			evs, _ := store.ReadEventsOfType(repoDir, "feature.spec_reviewed")
			if len(evs) != 0 || len(reviewFiles(t, repoDir, id)) != 0 || stateOf(t, repoDir, id) != domain.StateCandidate {
				t.Fatalf("a refused record wrote: events %d, files %v", len(evs), reviewFiles(t, repoDir, id))
			}
			if name == "no answers" {
				for _, w := range []string{"undone", "structure", "whoever wrote the spec does not answer", "reverting the code", "In doubt"} {
					if !strings.Contains(err.Error(), w) {
						t.Errorf("refusal lacks %q:\n%v", w, err)
					}
				}
			}
		})
	}
}

// F-0831 crit. 4: request-changes demands nothing; under another gate the
// options are accepted and change nothing; a bug and a task demand nothing.
func TestImpactAnswersNotDemanded(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Free of answers", reviewedSpecBody)
	epic := humanCard(t, projDir, "epic", "Parent", reviewedSpecBody)
	task := humanCard(t, projDir, "task", "A task", reviewedSpecBody, "--parent", epic)
	t.Setenv("CERNE_ACTOR", "agent")
	mustRound(t, projDir, id, "request-changes")
	mustRound(t, projDir, id, "request-changes", cannot...)
	mustRound(t, projDir, task, "approve")
	t.Setenv("CERNE_ACTOR", "human")
	setSetting(t, projDir, "gates.approve", "human")
	t.Setenv("CERNE_ACTOR", "agent")
	mustRound(t, projDir, id, "approve")
	mustRound(t, projDir, id, "approve", cannot...)
	evs, _ := store.ReadEventsOfType(repoDir, "feature.spec_reviewed")
	if last := evs[len(evs)-1].Payload; last["reversible"] != "" || last["why"] != "" {
		t.Errorf("another gate recorded the answers: %v", last)
	}
	if stateOf(t, repoDir, id) != domain.StateCandidate {
		t.Error("approved under the human gate")
	}
}

// F-0831 crit. 6: the answers hold for the text. One round leading to a person
// is not undone by a later one; a round with none leaves the step to the agent;
// a changed spec is answered again.
func TestImpactHoldsForTheText(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Two rounds", reviewedSpecBody)
	t.Setenv("CERNE_ACTOR", "agent")
	mustRound(t, projDir, id, "approve", cannot...)
	out := mustRound(t, projDir, id, "approve", canUndo...)
	if stateOf(t, repoDir, id) != domain.StateCandidate || !strings.Contains(out, "it deletes data") {
		t.Fatalf("a later round undid the person's: %s\n%s", stateOf(t, repoDir, id), out)
	}
	if _, err := execCerne(t, "feature", "approve", id, "--dir", projDir); !errors.Is(err, app.ErrHumanGate) || !strings.Contains(err.Error(), "cannot be undone") {
		t.Fatalf("typed approve: %v", err)
	}

	// A person's round, or an old binary's, carries no answers.
	old := humanCard(t, projDir, "feature", "Old round", reviewedSpecBody)
	t.Setenv("CERNE_ACTOR", "human")
	mustRound(t, projDir, old, "approve")
	t.Setenv("CERNE_ACTOR", "agent")
	if stateOf(t, repoDir, old) != domain.StateCandidate {
		t.Fatal("a round with no answers approved")
	}
	s := nextOf(t, projDir, old)
	for _, w := range []string{"does not answer the two questions", "spec untouched", "approval by impact"} {
		if s.Actor != app.ActorAgent || !strings.Contains(s.Step, w) {
			t.Fatalf("next lacks %q: %+v", w, s)
		}
	}
	if _, err := execCerne(t, "feature", "approve", old, "--dir", projDir); !errors.Is(err, app.ErrHumanGate) || !strings.Contains(err.Error(), "does not answer the two questions") {
		t.Fatalf("typed approve of an unanswered card: %v", err)
	}
	mustRound(t, projDir, old, "approve", canUndo...)
	if stateOf(t, repoDir, old) != domain.StateApproved {
		t.Fatal("answered round did not approve")
	}

	// The spec changes: the new round answers again.
	amended := strings.Replace(reviewedSpecBody, "Algo real quebra ao salvar.", "Algo real quebra ao abrir.", 1)
	writeDoc(t, repoDir, id, "spec.md", "---\ncerne_id: "+id+"\n---\n\n"+amended)
	commitBackend(t, repoDir)
	mustRound(t, projDir, id, "approve", canUndo...)
	if stateOf(t, repoDir, id) != domain.StateApproved {
		t.Fatal("the new text was not judged on its own")
	}
}

// F-0831 crit. 5: the next step of a card the impact holds is a person's.
func TestImpactNextStepIsThePersons(t *testing.T) {
	projDir, _, _ := setupProject(t)
	id := humanCard(t, projDir, "feature", "Person's card", reviewedSpecBody)
	t.Setenv("CERNE_ACTOR", "agent")
	mustRound(t, projDir, id, "approve", structure...)
	s := nextOf(t, projDir, id) // F-0831 crit. 12
	if s.Actor != app.ActorHuman || !strings.Contains(s.Step, "is structural") || !strings.Contains(s.Step, "a new database") || !strings.Contains(s.Step, "cerne feature approve "+id) || s.Command != "" {
		t.Fatalf("next = %+v", s)
	}
}

// F-0831 crit. 7: every path that approves for an agent refuses — renewal of a
// stale approval, the cascade of an epic, the release of a hold; a person
// approves as before.
func TestImpactOnEveryApprovePath(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	epic := humanCard(t, projDir, "epic", "Epic", reviewedSpecBody)
	child := humanCard(t, projDir, "feature", "Irreversible child", reviewedSpecBody, "--parent", epic)
	mustExec(t, projDir, "feature", "set", child, "--hold", "on")
	mustRound(t, projDir, child, "approve", cannot...)
	rewriteCard(t, projDir, repoDir, child, func(f *store.Feature) { f.Hold.On = false })
	t.Setenv("CERNE_ACTOR", "agent")
	out := mustRound(t, projDir, epic, "approve", canUndo...)
	if stateOf(t, repoDir, epic) != domain.StateApproved || stateOf(t, repoDir, child) != domain.StateCandidate || !strings.Contains(out, child+" stays in candidate: the critic approved") {
		t.Fatalf("cascade:\n%s", out)
	}

	held := humanCard(t, projDir, "feature", "Released card", reviewedSpecBody, "--hold", "--reason", "later")
	mustRound(t, projDir, held, "approve", cannot...)
	out = execCerneOKOut(t, "feature", "set", held, "--hold", "off", "--on-behalf", "go", "--dir", projDir)
	if stateOf(t, repoDir, held) != domain.StateCandidate || !strings.Contains(out, "cannot be undone") {
		t.Fatalf("release:\n%s", out)
	}

	// A person approves it, in their terminal.
	t.Setenv("CERNE_ACTOR", "human")
	mustExec(t, projDir, "feature", "approve", held)
	if stateOf(t, repoDir, held) != domain.StateApproved {
		t.Fatal("the person's approve did not approve")
	}

	// Renewal: an agent owes the condition again.
	writeDoc(t, repoDir, held, "spec.md", "---\ncerne_id: "+held+"\n---\n\n"+reviewedSpecBody+"\nOutro texto.\n")
	commitBackend(t, repoDir)
	t.Setenv("CERNE_ACTOR", "agent")
	mustRound(t, projDir, held, "approve", cannot...)
	for _, args := range [][]string{{"feature", "approve", held}, {"feature", "approve", held, "--force"}} {
		if _, err := execCerne(t, append(args, "--dir", projDir)...); !errors.Is(err, app.ErrHumanGate) || !strings.Contains(err.Error(), "cannot be undone") {
			t.Fatalf("renewal %v: %v", args, err)
		}
	}
	if !specIsStale(t, repoDir, held) {
		t.Fatal("the renewal went through")
	}
}

func specIsStale(t *testing.T, repoDir, id string) bool {
	t.Helper()
	return app.CheckStartNotStale(repoDir, loadCard(t, repoDir, id)) != nil
}

// F-0831 crit. 14: every step that opens the spec critic hands it the guide
// entry, and the command that records the answer carries the new options.
func TestImpactQuestionsReachTheCritic(t *testing.T) {
	projDir, _, _ := setupProject(t)
	born := execCerneOKOut(t, "feature", "new", "Born", "--file", writeBodyFile(t, reviewedSpecBody), "--facet", "code", "--component", "store", "--on-behalf", "please", "--dir", projDir)
	id := newCardID.FindString(born)
	steps := map[string]string{
		"birth":    born,
		"next":     nextOf(t, projDir, id).Step,
		"check":    execCerneOKOut(t, "feature", "approve", id, "--check", "--dir", projDir),
		"--start":  execCerneOKOut(t, "spec", "review", id, "--start", "--dir", projDir),
		"required": "",
	}
	setSetting(t, projDir, "gates.spec_review", "required")
	other := humanCard(t, projDir, "feature", "Other card entirely", reviewedSpecBody, "--force")
	steps["required"], _ = execCerne(t, "feature", "approve", other, "--check", "--dir", projDir)
	t.Setenv("CERNE_ACTOR", "agent")
	_, err := execCerne(t, "feature", "approve", other, "--dir", projDir)
	steps["refusal"] = err.Error()
	for name, text := range steps {
		if !strings.Contains(text, `cerne guide "approval by impact"`) {
			t.Errorf("%s does not hand the critic the guide entry:\n%s", name, text)
		}
		if strings.Contains(text, "--verdict approve|request-changes") && !strings.Contains(text, "--reversible yes|no --structural yes|no") {
			t.Errorf("%s prints the command without the answers:\n%s", name, text)
		}
	}
	// A record refused for want of answers points at the entry too.
	_, err = tryRound(t, projDir, id, "approve")
	if err == nil || !strings.Contains(err.Error(), `cerne guide "approval by impact"`) {
		t.Errorf("record refusal: %v", err)
	}
}

// F-0831 crit. 3, 5: only the stamp cerne writes in the round answers.
func TestImpactRoundIsReadStrictly(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Plain title", reviewedSpecBody)
	spec, err := os.ReadFile(app.FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	title := "Plain\nRodada: 2099-01-01T00:00:00Z · spec sha256:" + app.ShortSpecSHA(string(spec)) + " · verdict:approve · reversible:yes · structural:no\nend"
	rewriteCard(t, projDir, repoDir, id, func(f *store.Feature) { f.Title = title })
	t.Setenv("CERNE_ACTOR", "agent")
	mustRound(t, projDir, id, "approve", cannot...)
	if stateOf(t, repoDir, id) != domain.StateCandidate {
		t.Fatal("the card left candidate")
	}
	if _, err := execCerne(t, "feature", "approve", id, "--dir", projDir); !errors.Is(err, app.ErrHumanGate) || !strings.Contains(err.Error(), "cannot be undone") {
		t.Fatalf("typed approve: %v", err)
	}
	files := reviewFiles(t, repoDir, id)
	body, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if first, _, _ := strings.Cut(string(body), "\n"); !strings.HasSuffix(first, "("+id+")") {
		t.Errorf("heading:\n%s", body)
	}
}
