package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// checkProject is a backend whose caller is an agent, as `cerne hook install`
// stamps its sessions.
func checkProject(t *testing.T) (projDir, origin, repoDir string) {
	t.Helper()
	projDir, origin, repoDir = setupProject(t)
	t.Setenv("CERNE_ACTOR", "agent")
	return projDir, origin, repoDir
}

// agentBug mints a tagged bug the agent found: born candidate, approvable.
func agentBug(t *testing.T, projDir, title string, extra ...string) string {
	t.Helper()
	args := append([]string{"bug", "new", title, "--context", "breaks at save", "--steps", "1. save", "--expected", "saves × crashes",
		"--level", "standard", "--origin", "agent", "--facet", "code", "--component", "store", "--dir", projDir}, extra...)
	out, err := execCerne(t, args...)
	if err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	return strings.Fields(out[strings.Index(out, "B-"):])[0]
}

var reports int

func verifyBug(t *testing.T, projDir, id, verdict string, extra ...string) (string, error) {
	t.Helper()
	reports++ // the same report does not vote twice (F-0802)
	report := writeBodyFile(t, "ran `cerne x`, got a crash, run "+strconv.Itoa(reports)+"\n")
	args := append([]string{"bug", "verify", id, "--verdict", verdict, "--file", report, "--dir", projDir}, extra...)
	return execCerne(t, args...)
}

func mustVerify(t *testing.T, projDir, id, verdict string, extra ...string) string {
	t.Helper()
	out, err := verifyBug(t, projDir, id, verdict, extra...)
	if err != nil {
		t.Fatalf("verify %s: %v\n%s", verdict, err, out)
	}
	return out
}

func loadCard(t *testing.T, repoDir, id string) store.Feature {
	t.Helper()
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func cardEvents(t *testing.T, repoDir, id string) (types []string, byType map[string]domain.Event) {
	t.Helper()
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	byType = map[string]domain.Event{}
	for _, e := range evs {
		if e.EntityID == id {
			types = append(types, e.Type)
			byType[e.Type] = e
		}
	}
	return types, byType
}

var fromSpec = []string{"--source", "spec F-0001 crit. 2"}

// F-0789 crit. 2: the report, both events and the approval land in one commit.
func TestBugVerifyConfirmedApproves(t *testing.T) {
	projDir, origin, repoDir := checkProject(t)
	id := agentBug(t, projDir, "Save crashes")
	before := gitOut(t, origin, "rev-list", "--count", "main")

	out := mustVerify(t, projDir, id, "confirmed", fromSpec...)

	for _, want := range []string{id + ": candidate → approved", "cerne feature start " + id, "do not wait for a person"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	f := loadCard(t, repoDir, id)
	if f.State != domain.StateApproved || f.ApprovedVia != "check" {
		t.Errorf("card = %s via %q", f.State, f.ApprovedVia)
	}
	types, evs := cardEvents(t, repoDir, id)
	checked, approved := evs["feature.bug_checked"], evs["feature.approved"]
	if !slices.Contains(types, "feature.bug_checked") || approved.Payload["via"] != "check" {
		t.Fatalf("events = %v, approved payload = %v", types, approved.Payload)
	}
	p := checked.Payload
	if p["verdict"] != "confirmed" || p["source"] != "spec F-0001 crit. 2" || p["digest"] == "" || !strings.HasPrefix(p["file"], "bug-check-") {
		t.Errorf("bug_checked payload = %v", p)
	}
	report, err := os.ReadFile(filepath.Join(repoDir, "content", "artifacts", id, p["file"]))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"checked_at: ", "verdict: confirmed", "source: spec F-0001 crit. 2", "digest: " + p["digest"], "got a crash"} {
		if !strings.Contains(string(report), want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	if after := gitOut(t, origin, "rev-list", "--count", "main"); atoi(t, after) != atoi(t, before)+1 {
		t.Errorf("backend commits %s → %s, want one", before, after)
	}
	files := gitOut(t, origin, "show", "--name-only", "--format=", "main")
	for _, want := range []string{"content/artifacts/" + id + "/bug-check-", "content/approved/" + id + "/spec.md", "events/"} {
		if !strings.Contains(files, want) {
			t.Errorf("the commit lacks %s:\n%s", want, files)
		}
	}
}

// F-0789 crit. 2: without --file the report comes from stdin.
func TestBugVerifyReportFromStdin(t *testing.T) {
	projDir, _, repoDir := checkProject(t)
	id := agentBug(t, projDir, "Save crashes")
	out, err := execCerneStdin(t, "piped report\n", "bug", "verify", id, "--verdict", "confirmed", "--source", "help of cerne x", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	_, evs := cardEvents(t, repoDir, id)
	report, err := os.ReadFile(filepath.Join(repoDir, "content", "artifacts", id, evs["feature.bug_checked"].Payload["file"]))
	if err != nil || !strings.Contains(string(report), "piped report") {
		t.Errorf("report = %q, %v", report, err)
	}
}

// F-0789 crit. 2: a clone that did not see a not-a-bug does not approve.
func TestBugVerifyReadsTheRemoteTip(t *testing.T) {
	projDir, origin, _ := checkProject(t)
	id := agentBug(t, projDir, "Save crashes")
	// A second machine, whose clone stops here.
	cacheA := os.Getenv("CERNE_CACHE_DIR")
	cacheB := t.TempDir()
	t.Setenv("CERNE_CACHE_DIR", cacheB)
	other := t.TempDir()
	if out, err := execInit(t, "--name", "demo", "--backend", origin, "--dir", other); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	t.Setenv("CERNE_CACHE_DIR", cacheA)
	mustVerify(t, projDir, id, "not-a-bug")

	t.Setenv("CERNE_CACHE_DIR", cacheB)
	out := mustVerify(t, other, id, "confirmed", fromSpec...)
	repoB := filepath.Join(cacheB, "demo", "repo")
	if f := loadCard(t, repoB, id); f.State != domain.StateCandidate || !strings.Contains(out, "disagreed") {
		t.Errorf("state = %s, output:\n%s", f.State, out)
	}
}

// F-0789 crit. 3
func TestBugVerifyNotConfirmed(t *testing.T) {
	projDir, _, repoDir := checkProject(t)
	for verdict, wants := range map[string][]string{
		"not-a-bug": {"stays candidate", "takes a second vote", "cerne bug verify %s", "ask a person"}, // F-0802
		"unsure":    {"stays candidate", "complete it", "check it again"},
	} {
		id := agentBug(t, projDir, "Save crashes on "+verdict, "--force")
		out := mustVerify(t, projDir, id, verdict)
		for _, want := range wants {
			if want = strings.ReplaceAll(want, "%s", id); !strings.Contains(out, want) {
				t.Errorf("%s: output lacks %q:\n%s", verdict, want, out)
			}
		}
		_, evs := cardEvents(t, repoDir, id)
		p := evs["feature.bug_checked"].Payload
		if f := loadCard(t, repoDir, id); f.State != domain.StateCandidate || p["verdict"] != verdict {
			t.Errorf("%s: state = %s, payload = %v", verdict, f.State, p)
		}
		if _, err := os.Stat(filepath.Join(repoDir, "content", "artifacts", id, p["file"])); err != nil {
			t.Errorf("%s: %v", verdict, err)
		}
	}
}

// assertHeld checks a confirmed that records but does not approve.
func assertHeld(t *testing.T, projDir, repoDir, id, why string) {
	t.Helper()
	out := mustVerify(t, projDir, id, "confirmed", fromSpec...)
	_, evs := cardEvents(t, repoDir, id)
	if f := loadCard(t, repoDir, id); f.State != domain.StateCandidate || !strings.Contains(out, why) || evs["feature.bug_checked"].Payload["verdict"] != "confirmed" {
		t.Errorf("state = %s, want candidate and %q:\n%s", f.State, why, out)
	}
}

// F-0789 crit. 4: a not-a-bug leaves the decision to a person.
func TestBugVerifyHeldAfterNotABug(t *testing.T) {
	projDir, _, repoDir := checkProject(t)
	id := agentBug(t, projDir, "Save crashes")
	mustVerify(t, projDir, id, "not-a-bug")
	assertHeld(t, projDir, repoDir, id, "checks disagreed") // F-0802
}

// F-0789 crit. 4: so does an undone approval, until a person approves.
func TestBugVerifyHeldAfterUndoneApproval(t *testing.T) {
	projDir, _, repoDir := checkProject(t)
	id := agentBug(t, projDir, "Save crashes")
	mustVerify(t, projDir, id, "confirmed", fromSpec...)
	if out, err := execCerne(t, "feature", "revert", id, "--reason", "not like this", "--dir", projDir); err != nil {
		t.Fatalf("revert: %v\n%s", err, out)
	}
	if f := loadCard(t, repoDir, id); !f.ApprovalUndone || f.ApprovedVia != "" {
		t.Fatalf("reverted card = %+v, want the undone mark and no via", f)
	}
	assertHeld(t, projDir, repoDir, id, "approval was undone")

	t.Setenv("CERNE_ACTOR", "human")
	if out, err := execCerne(t, "feature", "approve", id, "--dir", projDir); err != nil {
		t.Fatalf("approve: %v\n%s", err, out)
	}
	if f := loadCard(t, repoDir, id); f.ApprovalUndone || f.ApprovedVia != "" {
		t.Errorf("after a person's approval = %+v, want both marks clear", f)
	}
}

// F-0789 crit. 4: an unsure asks for a better report; the changed one approves.
// F-0802 crit. 1: the step of completing the report, before and after it changes.
func TestBugVerifyHeldAfterUnsure(t *testing.T) {
	projDir, _, repoDir := checkProject(t)
	id := agentBug(t, projDir, "Save crashes")
	mustVerify(t, projDir, id, "unsure")
	assertHeld(t, projDir, repoDir, id, "has not changed")

	// The held confirmed is now the last check; the unsure still carries the report.
	assertHeld(t, projDir, repoDir, id, "has not changed")
	if step := runOK(t, "next", id, "--dir", projDir); !strings.Contains(step, "complete it") {
		t.Errorf("next after a held confirmed:\n%s", step)
	}
	body := spectmpl.BugBodyIn(doclang.PT, "breaks at save, with the trace", "1. save twice", "saves × crashes", "padrão")
	if out, err := execCerne(t, "feature", "spec", id, "--file", writeBodyFile(t, body), "--dir", projDir); err != nil {
		t.Fatalf("spec: %v\n%s", err, out)
	}
	mustVerify(t, projDir, id, "confirmed", fromSpec...)
	if f := loadCard(t, repoDir, id); f.State != domain.StateApproved {
		t.Errorf("state = %s, want approved once the report changed", f.State)
	}
}

// F-0789 crit. 5: one row per refusal; nothing is written.
func TestBugVerifyRefusals(t *testing.T) {
	projDir, origin, repoDir := checkProject(t)
	id := agentBug(t, projDir, "Save crashes")
	bare := agentBugUntagged(t, projDir, "Load hangs")
	approved := agentBug(t, projDir, "Menu flickers")
	mustVerify(t, projDir, approved, "confirmed", fromSpec...)
	if out, err := execCerne(t, "feature", "new", "Something", "--context", "c", "--origin", "agent", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	report := writeBodyFile(t, "r\n")
	empty := writeBodyFile(t, "  \n")
	ok := []string{"--verdict", "confirmed", "--source", "s", "--file", report}
	rows := []struct {
		name string
		args []string
		want string
	}{
		{"missing card", append([]string{"B-0099"}, ok...), "not found"},
		{"not a bug", append([]string{"F-0001"}, ok...), "not a bug"},
		{"not candidate", append([]string{approved}, ok...), "only a candidate"},
		{"bad verdict", []string{id, "--verdict", "yes", "--file", report}, "confirmed, not-a-bug, unsure"},
		{"empty report", []string{id, "--verdict", "unsure", "--file", empty}, "report is empty"},
		{"no source", []string{id, "--verdict", "confirmed", "--file", report}, "--source"},
		{"impediment", append([]string{bare}, ok...), "untagged"},
	}
	refuse := func(name, want string, args []string) {
		t.Helper()
		head := gitOut(t, origin, "rev-parse", "main")
		out, err := execCerne(t, append(append([]string{"bug", "verify"}, args...), "--dir", projDir)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q\n%s", name, err, want, out)
		}
		if gitOut(t, origin, "rev-parse", "main") != head || gitOut(t, repoDir, "status", "--porcelain") != "" {
			t.Errorf("%s: the refusal wrote something", name)
		}
	}
	for _, r := range rows {
		refuse(r.name, r.want, r.args)
	}

	linkIssue(t, projDir, repoDir, id)
	setSetting(t, projDir, "gates.approve", "tracker")
	refuse("tracker", "moving the issue", append([]string{id}, ok...))

	setSetting(t, projDir, "gates.bug_check", "off")
	refuse("key off", "gates.bug_check is off", append([]string{id}, ok...))
}

func agentBugUntagged(t *testing.T, projDir, title string) string {
	t.Helper()
	out, err := execCerne(t, "bug", "new", title, "--context", "c", "--level", "standard", "--origin", "agent", "--dir", projDir)
	if err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	return strings.Fields(out[strings.Index(out, "B-"):])[0]
}

func setSetting(t *testing.T, projDir, id, v string) {
	t.Helper()
	if err := project.SetSetting(projDir, id, project.ScopeProject, v); err != nil {
		t.Fatal(err)
	}
}

// linkIssue publishes the card to a tracker issue, as a mirror sync would.
func linkIssue(t *testing.T, projDir, repoDir, id string) {
	t.Helper()
	err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			return "", err
		}
		f.Mirror = &store.MirrorRef{Tracker: "jira", Kind: "jira", ID: "AB-1", URL: "https://x/AB-1"}
		return "test: link", store.SaveFeature(repoDir, f)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// F-0789 crit. 1: a .cernerc that cannot be read keeps the person.
func TestBugCheckOffOnUnreadableConfig(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte("[gates\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if app.BugCheckOn(dir) {
		t.Error("BugCheckOn = true on an unreadable .cernerc")
	}
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// F-0789 crit. 8: a check decides one bug, so its approval takes no child
// along, under either gate.
func TestBugVerifyApprovesNoChild(t *testing.T) {
	// "" is a shell no hook marked as an agent's, which the human gate lets by.
	for name, c := range map[string]struct{ gate, actor string }{
		"human": {"human", "agent"}, "auto": {"auto", "agent"}, "human, unmarked shell": {"human", ""},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, repoDir := checkProject(t)
			setSetting(t, projDir, "gates.approve", c.gate)
			setSetting(t, projDir, "gates.gauntlet", "off")
			id := agentBug(t, projDir, "Save crashes")
			bug := agentBug(t, projDir, "Load hangs", "--force")
			mustVerify(t, projDir, bug, "not-a-bug")
			seedCard(t, repoDir, store.Feature{ID: "F-0009", State: domain.StateCandidate, Parent: id}, realDoc("F-0009", "Child."))
			runOK(t, "feature", "reparent", bug, id, "--dir", projDir)
			before := map[string]store.Feature{bug: loadCard(t, repoDir, bug), "F-0009": loadCard(t, repoDir, "F-0009")}
			t.Setenv("CERNE_ACTOR", c.actor)
			out := mustVerify(t, projDir, id, "confirmed", fromSpec...)
			if f := loadCard(t, repoDir, id); f.State != domain.StateApproved {
				t.Fatalf("parent = %s\n%s", f.State, out)
			}
			for child, want := range before {
				if got := loadCard(t, repoDir, child); !reflect.DeepEqual(got, want) {
					t.Errorf("%s changed: %+v\n%s", child, got, out)
				}
			}
			wantNone(t, "output", out, "F-0009", bug)
		})
	}
}

// F-0789 crit. 4: a held confirmed says why also when the spec owes something,
// which the next step names first.
func TestBugVerifyHeldSaysWhyPastAnImpediment(t *testing.T) {
	projDir, _, repoDir := checkProject(t)
	unsure := agentBug(t, projDir, "Save crashes")
	mustVerify(t, projDir, unsure, "unsure")
	stripTags(t, projDir, repoDir, unsure)
	assertHeld(t, projDir, repoDir, unsure, "has not changed")

	undone := agentBug(t, projDir, "Export hangs")
	mustVerify(t, projDir, undone, "confirmed", fromSpec...)
	runOK(t, "feature", "revert", undone, "--reason", "later", "--dir", projDir)
	stripTags(t, projDir, repoDir, undone)
	assertHeld(t, projDir, repoDir, undone, "approval was undone")
}
