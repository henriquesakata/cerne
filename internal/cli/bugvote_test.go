package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/store"
)

// bugIn seeds an agent's bug in one of the three situations of the second vote.
func bugIn(t *testing.T, projDir, situation, title string, extra ...string) string {
	t.Helper()
	id := agentBug(t, projDir, title, append([]string{"--force"}, extra...)...)
	mustVerify(t, projDir, id, "not-a-bug")
	switch situation {
	case "reject":
		mustVerify(t, projDir, id, "not-a-bug")
	case "person":
		mustVerify(t, projDir, id, "unsure")
	}
	return id
}

var voteSteps = map[string][]string{
	"second vote": {"takes a second vote", "fresh context", "did not make the first check", "do not tell it", "cerne bug verify"},
	"reject":      {"two independent checks answered not-a-bug", "bug-check-", "cerne idea new", `cerne feature reject %s --reason "…"`},
	"person":      {"the independent checks disagreed", "bug-check-", "cerne feature approve %s", `cerne feature reject %s --reason "…"`},
}

// F-0802 crit. 4: the four outputs and the refused approve give the same step,
// also with an impediment and an open clarification in the spec.
func TestVoteStepEverywhere(t *testing.T) {
	for situation, wants := range voteSteps {
		for name, extra := range map[string][]string{"ready": nil, "clarify": {"--context", "breaks at save [ESCLARECER: which one?]"}} {
			t.Run(situation+"/"+name, func(t *testing.T) {
				projDir, repoDir := routeProject(t)
				id := bugIn(t, projDir, situation, "Save crashes", extra...)
				if name == "clarify" { // and an impediment: no facet left
					stripTags(t, projDir, repoDir, id)
				}
				outs := map[string]string{
					"next <id>": runOK(t, "next", id, "--dir", projDir),
					"next":      runOK(t, "next", "--dir", projDir),
				}
				check, err := execCerne(t, "feature", "approve", id, "--check", "--dir", projDir)
				if (name == "clarify") != (err != nil) {
					t.Fatalf("--check: %v\n%s", err, check)
				}
				if name == "clarify" {
					wantAll(t, "--check", check, "which one?", "untagged")
				}
				outs["--check"] = check
				_, err = approve(t, projDir, id)
				if err == nil {
					t.Fatal("an agent approved")
				}
				outs["approve"] = err.Error()
				for what, out := range outs {
					for _, w := range wants {
						wantAll(t, what, out, strings.ReplaceAll(w, "%s", id))
					}
				}
			})
		}
	}
}

// F-0802 crit. 4: the verify that leads to each situation prints the step.
func TestVerifyPrintsTheStep(t *testing.T) {
	projDir, _ := routeProject(t)
	for situation, last := range map[string]string{"second vote": "not-a-bug", "reject": "not-a-bug", "person": "unsure"} {
		id := agentBug(t, projDir, "Save crashes "+situation, "--force")
		if situation != "second vote" {
			mustVerify(t, projDir, id, "not-a-bug")
		}
		out := mustVerify(t, projDir, id, last)
		for _, w := range voteSteps[situation] {
			wantAll(t, situation, out, strings.ReplaceAll(w, "%s", id))
		}
		wantAll(t, situation, out, "stays candidate")
	}
}

// stripTags leaves the card untagged, an impediment of its approve.
func stripTags(t *testing.T, projDir, repoDir, id string) {
	t.Helper()
	editCard(t, projDir, repoDir, id, func(f *store.Feature) { f.Facets, f.Components = nil, nil })
}

func editCard(t *testing.T, projDir, repoDir, id string, edit func(*store.Feature)) {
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

// F-0802 crit. 1: an undone approval and the tracker decide before the table.
func TestUndoneAndTrackerComeFirst(t *testing.T) {
	projDir, repoDir := routeProject(t)
	undone := agentBug(t, projDir, "Save crashes")
	mustVerify(t, projDir, undone, "confirmed", fromSpec...)
	runOK(t, "feature", "revert", undone, "--reason", "later", "--dir", projDir)
	mustVerify(t, projDir, undone, "not-a-bug")
	out := runOK(t, "next", undone, "--dir", projDir)
	wantAll(t, "undone", out, "approval was undone")
	wantNone(t, "undone", out, "second vote")

	linked := bugIn(t, projDir, "second vote", "Export hangs")
	linkIssue(t, projDir, repoDir, linked)
	setSetting(t, projDir, "gates.approve", "tracker")
	out = runOK(t, "next", linked, "--dir", projDir)
	wantAll(t, "tracker", out, "issue AB-1")
	wantNone(t, "tracker", out, "second vote")
}

// F-0802 crit. 1: a confirmed past "to check" is recorded and does not approve.
func TestConfirmedAfterNotABugGoesToAPerson(t *testing.T) {
	projDir, repoDir := routeProject(t)
	id := bugIn(t, projDir, "second vote", "Save crashes")
	stripTags(t, projDir, repoDir, id) // judged before the impediments
	out := mustVerify(t, projDir, id, "confirmed", fromSpec...)
	wantAll(t, "output", out, "disagreed", "a human decides")
	if f := loadCard(t, repoDir, id); f.State != domain.StateCandidate {
		t.Errorf("state = %s", f.State)
	}
}

// F-0802 crit. 2: the cited card goes into the header and the event.
func TestHandledBy(t *testing.T) {
	projDir, repoDir := routeProject(t)
	other := agentBug(t, projDir, "Export hangs")
	id := agentBug(t, projDir, "Save crashes", "--force")
	out := mustVerify(t, projDir, id, "not-a-bug", "--handled-by", other)
	wantAll(t, "output", out, other+" handles the defect", "cerne feature reject "+id)
	_, evs := cardEvents(t, repoDir, id)
	p := evs["feature.bug_checked"].Payload
	report, err := os.ReadFile(filepath.Join(repoDir, "content", "artifacts", id, p["file"]))
	if err != nil {
		t.Fatal(err)
	}
	if p["handled_by"] != other || !strings.Contains(string(report), "\nhandled_by: "+other+"\n") {
		t.Errorf("payload = %v\n%s", p, report)
	}
}

// F-0802 crit. 2: one row per refusal; nothing is written.
func TestHandledByRefusals(t *testing.T) {
	projDir, origin, repoDir := checkProject(t)
	id := agentBug(t, projDir, "Save crashes")
	gone := agentBug(t, projDir, "Export hangs", "--force")
	runOK(t, "feature", "reject", gone, "--reason", "no", "--dir", projDir)
	replaced := agentBug(t, projDir, "Menu flickers", "--force")
	runOK(t, "feature", "supersede", replaced, "--by", id, "--reason", "no", "--dir", projDir)
	for name, r := range map[string]struct{ verdict, card, want string }{
		"verdict":    {"unsure", gone, "only with --verdict not-a-bug"},
		"missing":    {"not-a-bug", "F-0999", "F-0999 not found"},
		"itself":     {"not-a-bug", id, "is the bug itself"},
		"rejected":   {"not-a-bug", gone, "without --handled-by"},
		"superseded": {"not-a-bug", replaced, "without --handled-by"},
	} {
		head := gitOut(t, origin, "rev-parse", "main")
		out, err := verifyBug(t, projDir, id, r.verdict, "--handled-by", r.card)
		if err == nil || !strings.Contains(err.Error(), r.want) {
			t.Errorf("%s: err = %v, want %q\n%s", name, err, r.want, out)
		}
		if gitOut(t, origin, "rev-parse", "main") != head || gitOut(t, repoDir, "status", "--porcelain") != "" {
			t.Errorf("%s: the refusal wrote something", name)
		}
	}
}

// F-0802 crit. 2: two bugs that cite each other cannot both fall.
func TestHandledByEachOther(t *testing.T) {
	projDir, _ := routeProject(t)
	a := agentBug(t, projDir, "Save crashes")
	b := agentBug(t, projDir, "Export hangs", "--force")
	mustVerify(t, projDir, a, "not-a-bug", "--handled-by", b)
	mustVerify(t, projDir, b, "not-a-bug", "--handled-by", a)
	runOK(t, "feature", "reject", a, "--reason", b+" handles it", "--dir", projDir)
	wantAll(t, "next", runOK(t, "next", b, "--dir", projDir), "takes a second vote")
	if out, err := execCerne(t, "feature", "reject", b, "--reason", "x", "--dir", projDir); err == nil {
		t.Fatalf("the second one fell too:\n%s", out)
	}
}

// F-0802 crit. 3: the same report does not vote twice, whatever the verdict.
func TestSameReportDoesNotVoteTwice(t *testing.T) {
	projDir, origin, repoDir := checkProject(t)
	id := agentBug(t, projDir, "Save crashes")
	run := func(verdict, report string) (string, error) {
		return execCerne(t, "bug", "verify", id, "--verdict", verdict, "--source", "s", "--file", writeBodyFile(t, report), "--dir", projDir)
	}
	if out, err := run("not-a-bug", "by design\n"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	head := gitOut(t, origin, "rev-parse", "main")
	for _, c := range []struct{ verdict, report string }{
		{"not-a-bug", "by design\n"}, {"unsure", "by design\n"}, {"confirmed", "\n\n  by design  \n\n"},
	} {
		out, err := run(c.verdict, c.report)
		if err == nil || !strings.Contains(err.Error(), "already recorded") {
			t.Errorf("%s %q: err = %v\n%s", c.verdict, c.report, err, out)
		}
		if gitOut(t, origin, "rev-parse", "main") != head || gitOut(t, repoDir, "status", "--porcelain") != "" {
			t.Errorf("%s: the refusal wrote something", c.verdict)
		}
	}
}

// F-0802 crit. 5: what an agent may still end, and what it may not.
func TestAgentEndsACandidateBug(t *testing.T) {
	refused := map[string]string{"second vote": "only after a second one", "reject": "", "person": "a person"}
	for situation, verdicts := range map[string][]string{
		"no check": {}, "one unsure": {"unsure"},
		"second vote": {"not-a-bug"}, "reject": {"not-a-bug", "not-a-bug"}, "person": {"not-a-bug", "unsure"},
	} {
		for _, verb := range []string{"reject", "supersede"} {
			for _, force := range []bool{false, true} {
				t.Run(situation+"/"+verb+"/"+map[bool]string{true: "force"}[force], func(t *testing.T) {
					projDir, repoDir := routeProject(t)
					by := agentBug(t, projDir, "Export hangs")
					id := agentBug(t, projDir, "Save crashes", "--force")
					for _, v := range verdicts {
						mustVerify(t, projDir, id, v)
					}
					args := []string{"feature", verb, id, "--reason", "x", "--dir", projDir}
					if verb == "supersede" {
						args = append(args, "--by", by)
					}
					if force {
						args = append(args, "--force")
					}
					out, err := execCerne(t, args...)
					want := refused[situation]
					if want == "" {
						if err != nil {
							t.Fatalf("refused: %v\n%s", err, out)
						}
						return
					}
					if err == nil {
						t.Fatalf("ended:\n%s", out)
					}
					wantAll(t, "refusal", err.Error(), want, "a person may decide")
					if f := loadCard(t, repoDir, id); f.State != domain.StateCandidate {
						t.Errorf("state = %s", f.State)
					}
					for _, m := range quotedCmd.FindAllStringSubmatch(err.Error(), -1) {
						runOK(t, append(strings.Fields(m[1]), "--dir", projDir)...)
					}
					// A person ends it in any situation, in the terminal.
					t.Setenv("CERNE_ACTOR", "human")
					runOK(t, args...)
				})
			}
		}
	}
}

// F-0802 crit. 5: an undone approval sends the agent to the person only, and
// with the key off it ends it as before.
func TestAgentEndsAfterUndoneApprovalOrKeyOff(t *testing.T) {
	projDir, repoDir := routeProject(t)
	id := agentBug(t, projDir, "Save crashes")
	mustVerify(t, projDir, id, "confirmed", fromSpec...)
	runOK(t, "feature", "revert", id, "--reason", "later", "--dir", projDir)
	mustVerify(t, projDir, id, "not-a-bug", "--source", "again")
	_, err := execCerne(t, "feature", "reject", id, "--reason", "x", "--dir", projDir)
	if err == nil {
		t.Fatal("ended")
	}
	wantAll(t, "refusal", err.Error(), "only a person")
	wantNone(t, "refusal", err.Error(), "cerne next", "second")
	setSetting(t, projDir, "gates.bug_check", "off")
	runOK(t, "feature", "reject", id, "--reason", "x", "--dir", projDir)
	if f := loadCard(t, repoDir, id); f.State != domain.StateRejected {
		t.Errorf("state = %s", f.State)
	}
}

// F-0802 crit. 6: the epic keeps the bug and gives the step.
func TestEpicHoldsAVotedBug(t *testing.T) {
	for _, situation := range []string{"second vote", "reject"} {
		t.Run(situation, func(t *testing.T) {
			projDir, repoDir := routeProject(t)
			setSetting(t, projDir, "gates.approve", "auto")
			setSetting(t, projDir, "gates.gauntlet", "off")
			id := bugIn(t, projDir, situation, "Save crashes")
			seedCard(t, repoDir, store.Feature{ID: "E-0001", State: domain.StateCandidate}, realDoc("E-0001", "Épico."))
			runOK(t, "feature", "reparent", id, "E-0001", "--dir", projDir)
			out := runOK(t, "feature", "approve", "E-0001", "--force", "--dir", projDir)
			wantAll(t, "epic", out, id+" stays in candidate")
			for _, w := range voteSteps[situation] {
				wantAll(t, "epic", out, strings.ReplaceAll(w, "%s", id))
			}
			wantNone(t, "epic", out, "needs the independent check")
			if f := loadCard(t, repoDir, id); f.State != domain.StateCandidate {
				t.Errorf("state = %s", f.State)
			}
		})
	}
}

// F-0802 crit. 7: the chat is denied verify and reject, so both are a person's.
func TestVoteStepInTheChat(t *testing.T) {
	for situation, run := range map[string]string{"second vote": "cerne feature approve %s", "reject": `cerne feature reject %s --reason "…"`} {
		t.Run(situation, func(t *testing.T) {
			projDir, _ := routeProject(t)
			id := bugIn(t, projDir, situation, "Save crashes")
			t.Setenv(llm.DenyLifecycleEnv, "1")
			for what, out := range queueOutputs(t, projDir, id) {
				wantAll(t, what, out, "not-a-bug", "a human", strings.ReplaceAll(run, "%s", id))
				wantNone(t, what, out, "bug verify", "run:")
				if situation == "reject" && what == "next <id>" { // the queue names approve for other cards
					wantNone(t, what, out, "cerne feature approve")
				}
			}
		})
	}
}
