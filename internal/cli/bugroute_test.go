package cli

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// todaysBugNew is what `cerne bug new --origin agent` printed before F-0789,
// captured then: the key off must keep it byte for byte.
const todaysBugNew = `cerne: new component "store" — 'cerne tags' lists the ones in use
B-0001 created (candidate) with its report as the spec. Run 'cerne pull' to materialize it locally.
Approve readiness: approvable — approving accepts Barra: não aplicável (correção com teste de regressão) — padrão alternativo: teste de regressão vermelho antes da correção e verde depois
Next step:
  - complete the card now, in this same turn, before any code
  - write the real spec: cerne pull, fill .docs/current/features/B-0001-*/spec.md, cerne push
  - run 'cerne feature approve B-0001 --check' and fix every impediment it lists except open clarifications, which go to the human with the approve request
  - human approve: ask a human to run 'cerne feature approve B-0001' (approving accepts the ` + "`Barra:`" + ` line you proposed) and stop — an agent does not approve its own spec and does not implement an unapproved feature
  - to be woken when they do: if your harness wakes you when a background command ends, leave 'cerne feature wait B-0001 --for approved' running in the background before you stop; otherwise just stop
`

// routeProject is checkProject in an attended, non-chat shell.
func routeProject(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = checkProject(t)
	for _, env := range []string{"CLAUDE_CODE_SESSION_ATTENDED", "CERNE_ORIGIN", llm.DenyLifecycleEnv} {
		t.Setenv(env, "") // restored after the test; absent during it
		os.Unsetenv(env)
	}
	return projDir, repoDir
}

func newAgentBugOutput(t *testing.T, projDir string) string {
	t.Helper()
	out, err := execCerne(t, "bug", "new", "Save crashes", "--context", "breaks at save", "--steps", "1. save", "--expected", "saves × crashes",
		"--level", "standard", "--origin", "agent", "--facet", "code", "--component", "store", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	printed, _, _ := strings.Cut(out, "cerne: wrote to project")
	return printed
}

func run(t *testing.T, args ...string) string {
	t.Helper()
	out, err := execCerne(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

func wantAll(t *testing.T, what, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("%s lacks %q:\n%s", what, w, out)
		}
	}
}

func wantNone(t *testing.T, what, out string, not ...string) {
	t.Helper()
	for _, w := range not {
		if strings.Contains(out, w) {
			t.Errorf("%s has %q:\n%s", what, w, out)
		}
	}
}

// F-0789 crit. 6: the registration teaches the check in place of the approval.
func TestBugNewTeachesTheCheck(t *testing.T) {
	for _, value := range []string{"", "on"} {
		t.Run("key "+value, func(t *testing.T) {
			projDir, _ := routeProject(t)
			if value != "" {
				setSetting(t, projDir, "gates.bug_check", value)
			}
			out := newAgentBugOutput(t, projDir)
			wantAll(t, "output", out,
				"cerne feature approve B-0001 --check",
				"fresh context", "did not find the bug", "the card id and the code",
				`cerne bug verify B-0001 --verdict <confirmed|not-a-bug|unsure> --source "<where the expected behavior is written>" --file <report.md>`,
				"cerne feature start B-0001",
				`cerne guide "check a bug an agent found"`,
				"cannot start another agent", "never check your own finding")
			wantNone(t, "output", out, "human approve:", "feature wait")
		})
	}
}

// F-0789 crit. 6: with the key off the output is today's.
func TestBugNewKeyOffIsUnchanged(t *testing.T) {
	projDir, _ := routeProject(t)
	setSetting(t, projDir, "gates.bug_check", "off")
	if got := newAgentBugOutput(t, projDir); got != todaysBugNew {
		t.Errorf("output changed:\n%s", got)
	}
}

// nextOutputs is the three places that give the next step of a candidate bug.
func nextOutputs(t *testing.T, projDir, id string) map[string]string {
	t.Helper()
	return map[string]string{
		"next <id>": run(t, "next", id, "--dir", projDir),
		"next":      run(t, "next", "--dir", projDir),
		"--check":   run(t, "feature", "approve", id, "--check", "--dir", projDir),
	}
}

// F-0789 crit. 7
func TestNextStepOfACandidateBug(t *testing.T) {
	for _, gate := range []string{"human", "auto"} {
		t.Run(gate, func(t *testing.T) {
			projDir, _ := routeProject(t)
			setSetting(t, projDir, "gates.approve", gate)
			id := agentBug(t, projDir, "Save crashes")
			for what, out := range nextOutputs(t, projDir, id) {
				wantAll(t, what, out, "an independent check decides it", "cerne bug verify "+id)
				wantNone(t, what, out, "Next: ask a human", "run: cerne feature approve", "Next: cerne feature approve")
			}
			mustVerify(t, projDir, id, "unsure")
			for what, out := range nextOutputs(t, projDir, id) {
				wantAll(t, what, out, "has not changed", "complete it")
				wantNone(t, what, out, "run: cerne bug verify")
			}
			mustVerify(t, projDir, id, "not-a-bug")
			for what, out := range nextOutputs(t, projDir, id) {
				wantAll(t, what, out, "answered not-a-bug", "a human runs 'cerne feature approve "+id+"'")
				wantNone(t, what, out, "cerne bug verify")
			}
		})
	}
}

// F-0789 crit. 7: with the key off the three outputs are today's.
func TestNextStepKeyOff(t *testing.T) {
	projDir, _ := routeProject(t)
	setSetting(t, projDir, "gates.bug_check", "off")
	id := agentBug(t, projDir, "Save crashes")
	out := nextOutputs(t, projDir, id)
	wantAll(t, "next <id>", out["next <id>"], "a human runs 'cerne feature approve "+id+"'")
	wantAll(t, "--check", out["--check"], "Next: ask a human to run 'cerne feature approve "+id+"'.")
	for what, o := range out {
		wantNone(t, what, o, "independent check", "bug verify")
	}
}

// F-0789 crit. 7: the linked issue approves, so the step is a person's.
func TestNextStepOfALinkedBug(t *testing.T) {
	projDir, repoDir := routeProject(t)
	id := agentBug(t, projDir, "Save crashes")
	linkIssue(t, projDir, repoDir, id)
	setSetting(t, projDir, "gates.approve", "tracker")
	for what, out := range nextOutputs(t, projDir, id) {
		wantNone(t, what, out, "bug verify", "Next: ask a human")
	}
}

func approve(t *testing.T, projDir, id string) (string, error) {
	t.Helper()
	return execCerne(t, "feature", "approve", id, "--dir", projDir)
}

var shellWords = regexp.MustCompile(`"[^"]*"|\S+`)

// F-0789 crit. 8: typed approval stays a person's, also under auto.
func TestAgentApproveOfACandidateBug(t *testing.T) {
	for _, gate := range []string{"human", "auto"} {
		t.Run(gate, func(t *testing.T) {
			projDir, repoDir := routeProject(t)
			setSetting(t, projDir, "gates.approve", gate)
			id := agentBug(t, projDir, "Save crashes")
			_, err := approve(t, projDir, id)
			if err == nil {
				t.Fatal("an agent approved a candidate bug")
			}
			wantAll(t, "refusal", err.Error(), "cerne bug verify "+id)
			cmds := quotedCmd.FindAllStringSubmatch(err.Error(), -1)
			if len(cmds) == 0 {
				t.Fatalf("the refusal quotes no command: %v", err)
			}
			for _, m := range cmds {
				var args []string
				for _, a := range shellWords.FindAllString(m[1], -1) { // as a shell would
					args = append(args, strings.Trim(a, `"`))
				}
				run(t, append(args, "--dir", projDir)...)
			}
			t.Setenv("CERNE_ACTOR", "human")
			if out, err := approve(t, projDir, id); err != nil {
				t.Fatalf("a person approves with no check: %v\n%s", err, out)
			}
			if f := loadCard(t, repoDir, id); f.State != domain.StateApproved || f.ApprovedVia != "" {
				t.Errorf("card = %+v", f)
			}
		})
	}
}

// F-0789 crit. 8: when a person or the issue approves, the refusal says so.
func TestAgentApproveRefusalNamesWhoDecides(t *testing.T) {
	projDir, repoDir := routeProject(t)
	setSetting(t, projDir, "gates.approve", "auto")
	id := agentBug(t, projDir, "Save crashes")
	mustVerify(t, projDir, id, "not-a-bug")
	_, err := approve(t, projDir, id)
	if err == nil {
		t.Fatal("approved after a not-a-bug")
	}
	wantAll(t, "refusal", err.Error(), "not-a-bug", "a person")
	wantNone(t, "refusal", err.Error(), "bug verify")

	linked := agentBug(t, projDir, "Load hangs", "--force")
	linkIssue(t, projDir, repoDir, linked)
	setSetting(t, projDir, "gates.approve", "tracker")
	_, err = approve(t, projDir, linked)
	if err == nil {
		t.Fatal("approved a linked bug under tracker")
	}
	wantAll(t, "refusal", err.Error(), "issue AB-1")
	wantNone(t, "refusal", err.Error(), "bug verify")
}

// F-0789 crit. 8: features keep gates.approve, and so does a bug with the key off.
func TestAgentApproveUnchangedElsewhere(t *testing.T) {
	projDir, repoDir := routeProject(t)
	setSetting(t, projDir, "gates.approve", "auto")
	setSetting(t, projDir, "gates.gauntlet", "off")
	seedCard(t, repoDir, store.Feature{ID: "F-0007", State: domain.StateCandidate}, realDoc("F-0007", "Feature."))
	if out, err := execCerne(t, "feature", "approve", "F-0007", "--force", "--dir", projDir); err != nil {
		t.Fatalf("feature under auto: %v\n%s", err, out)
	}
	id := agentBug(t, projDir, "Save crashes")
	setSetting(t, projDir, "gates.bug_check", "off")
	if out, err := approve(t, projDir, id); err != nil {
		t.Fatalf("bug with the key off: %v\n%s", err, out)
	}
	if f := loadCard(t, repoDir, id); f.ApprovedVia != project.GateAuto {
		t.Errorf("approved_via = %q, want auto", f.ApprovedVia)
	}
}

// F-0789 crit. 8: a bug already approved is re-approved as before.
func TestAgentReapprovesAnApprovedBug(t *testing.T) {
	projDir, repoDir := routeProject(t)
	setSetting(t, projDir, "gates.approve", "auto")
	id := agentBug(t, projDir, "Save crashes")
	mustVerify(t, projDir, id, "confirmed", fromSpec...)
	body := strings.Replace(bugSpec(t, repoDir, id), "breaks at save", "breaks at save, twice", 1)
	run(t, "feature", "spec", id, "--file", writeBodyFile(t, body), "--dir", projDir)
	if out, err := approve(t, projDir, id); err != nil {
		t.Fatalf("re-approval: %v\n%s", err, out)
	}
	if f := loadCard(t, repoDir, id); f.ApprovedVia != project.GateAuto || f.ApprovedCheck != "" {
		t.Errorf("card = via %q check %q, want the check mark replaced", f.ApprovedVia, f.ApprovedCheck)
	}
}

// F-0789 crit. 8: an epic approved by an agent leaves its candidate bugs; a
// person's approval takes them.
func TestEpicApprovalAndCandidateBugs(t *testing.T) {
	for actor, want := range map[string]domain.FeatureState{"agent": domain.StateCandidate, "human": domain.StateApproved} {
		t.Run(actor, func(t *testing.T) {
			projDir, repoDir := routeProject(t)
			setSetting(t, projDir, "gates.approve", "auto")
			setSetting(t, projDir, "gates.gauntlet", "off")
			id := agentBug(t, projDir, "Save crashes")
			seedCard(t, repoDir, store.Feature{ID: "E-0001", State: domain.StateCandidate}, realDoc("E-0001", "Épico."))
			run(t, "feature", "reparent", id, "E-0001", "--dir", projDir)
			t.Setenv("CERNE_ACTOR", actor)
			out := run(t, "feature", "approve", "E-0001", "--force", "--dir", projDir)
			if f := loadCard(t, repoDir, id); f.State != want {
				t.Errorf("%s = %s, want %s\n%s", id, f.State, want, out)
			}
			if actor == "agent" {
				wantAll(t, "output", out, id+" stays in candidate", "independent check")
			}
		})
	}
}

// queueOutputs is the two places the chat gets the next step from: approve
// --check is denied to it.
func queueOutputs(t *testing.T, projDir, id string) map[string]string {
	t.Helper()
	return map[string]string{
		"next <id>": run(t, "next", id, "--dir", projDir),
		"next":      run(t, "next", "--dir", projDir),
	}
}

// F-0789 crit. 11: the Backlog chat is denied the check and asks a person.
func TestBugCheckDeniedToTheChat(t *testing.T) {
	projDir, repoDir := routeProject(t)
	t.Setenv(llm.DenyLifecycleEnv, "1")
	out := newAgentBugOutput(t, projDir)
	wantAll(t, "bug new", out, "human approve: ask a human to run 'cerne feature approve B-0001'")
	wantNone(t, "bug new", out, "bug verify")
	for _, gate := range []string{"human", "auto"} {
		setSetting(t, projDir, "gates.approve", gate)
		for what, step := range queueOutputs(t, projDir, "B-0001") {
			wantAll(t, gate+" "+what, step, "the spec is ready", "a human runs 'cerne feature approve B-0001'")
			wantNone(t, gate+" "+what, step, "bug verify")
		}
	}
	_, err := verifyBug(t, projDir, "B-0001", "confirmed", fromSpec...)
	if err == nil || loadCard(t, repoDir, "B-0001").State != domain.StateCandidate {
		t.Fatalf("the chat ran bug verify: %v", err)
	}
}

// F-0789 crit. 11: with the key off and gates.approve auto, the approve the
// terminal gives the agent is a person's in the chat, which is denied it.
func TestChatAsksAPersonWithTheKeyOff(t *testing.T) {
	projDir, _ := routeProject(t)
	setSetting(t, projDir, "gates.bug_check", "off")
	setSetting(t, projDir, "gates.approve", "auto")
	id := agentBug(t, projDir, "Save crashes")
	wantAll(t, "terminal", run(t, "next", id, "--dir", projDir), "run: cerne feature approve "+id)
	t.Setenv(llm.DenyLifecycleEnv, "1")
	out := run(t, "next", id, "--dir", projDir)
	wantAll(t, "chat", out, "the spec is ready: a human runs 'cerne feature approve "+id+"'")
	wantNone(t, "chat", out, "run:")
}

// F-0789 crit. 7, 11: in the chat too, only the check's step changes hands, and
// it says why.
func TestChatKeepsTheReason(t *testing.T) {
	projDir, _ := routeProject(t)
	id := agentBug(t, projDir, "Save crashes")
	mustVerify(t, projDir, id, "unsure")
	t.Setenv(llm.DenyLifecycleEnv, "1")
	for what, out := range queueOutputs(t, projDir, id) {
		wantAll(t, what, out, "has not changed", "a human runs 'cerne feature approve "+id+"'")
		wantNone(t, what, out, "check it again", "bug verify")
	}
}

// F-0789 crit. 7, 11: an open clarification is a person's step already, and
// with the key off the chat says what everyone else is told.
func TestChatOpenClarification(t *testing.T) {
	for _, value := range []string{"on", "off"} {
		for _, gate := range []string{"human", "auto"} {
			t.Run(value+"/"+gate, func(t *testing.T) {
				projDir, _ := routeProject(t)
				setSetting(t, projDir, "gates.bug_check", value)
				setSetting(t, projDir, "gates.approve", gate)
				id := agentBug(t, projDir, "Save crashes", "--context", "breaks at save [ESCLARECER: which exporter?]")
				terminal := queueOutputs(t, projDir, id)
				t.Setenv(llm.DenyLifecycleEnv, "1")
				for what, out := range queueOutputs(t, projDir, id) {
					if value == "off" && gate == "human" && out != terminal[what] {
						t.Errorf("%s in the chat:\n%s\nwant:\n%s", what, out, terminal[what])
					}
					if value == "on" || what == "next <id>" {
						wantAll(t, what, out, "which exporter?")
					}
				}
			})
		}
	}
}
