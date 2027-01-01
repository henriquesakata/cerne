package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	waitText   = "wait for its answer instead of starting another"
	startBug   = "cerne bug verify B-0001 --start"
	startRead  = "cerne spec review F-0001 --start"
	answerBug  = "cerne bug verify B-0001 --verdict <confirmed|not-a-bug|unsure>"
	answerRead = "cerne spec review F-0001 --verdict approve|request-changes"
)

// announcedAgo writes a start event of age ago, as another run would have.
func announcedAgo(t *testing.T, projDir, repoDir, id, event string, ago time.Duration) {
	t.Helper()
	err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		ev := domain.NewEvent(id, event, map[string]string{}, "agent")
		ev.At = time.Now().UTC().Add(-ago)
		return "test: start", store.AppendEvent(repoDir, ev)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// ageStarts makes the announced starts of id ago old, the clock of the test.
func ageStarts(t *testing.T, projDir, repoDir, id string, ago time.Duration) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(repoDir, "events", "*.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		var kept []string
		for l := range strings.Lines(readString(t, name)) {
			if !strings.Contains(l, "bug_check_started") {
				kept = append(kept, l)
			}
		}
		if err := os.WriteFile(name, []byte(strings.Join(kept, "")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	announcedAgo(t, projDir, repoDir, id, "feature.bug_check_started", ago)
}

func nextPrinted(t *testing.T, projDir string, args ...string) string {
	t.Helper()
	out, err := execCerne(t, append(append([]string{"next"}, args...), "--dir", projDir)...)
	if err != nil {
		t.Fatalf("next %v: %v\n%s", args, err, out)
	}
	return out
}

// opens checks a text that tells to start an agent: it announces first.
func opens(t *testing.T, what, out, announce string) {
	t.Helper()
	wantAll(t, what, out, announce, "optional")
	wantNone(t, what, out, waitText)
}

// waits checks a text while one is in progress: no second agent.
func waits(t *testing.T, what, out string) {
	t.Helper()
	wantAll(t, what, out, waitText, " ago")
	wantNone(t, what, out, "--start", "start an agent", "start another agent", "run a fresh-context spec critic", "run the critic again")
}

// F-0821 crit. 9, 10: every text of the bug check's step announces first, and
// while one is in progress says to wait; after 1 h it opens again.
func TestBugStepWaitsForTheRunningCheck(t *testing.T) {
	projDir, repoDir := routeProject(t)
	born := newAgentBugOutput(t, projDir)
	opens(t, "bug new", born, startBug)
	places := map[string]func() string{
		"next id": func() string { return nextPrinted(t, projDir, "B-0001") },
		"next":    func() string { return nextPrinted(t, projDir) },
		"approve --check": func() string { // its "Spec review:" line is the spec critic's, another kind
			out, _ := approveCheck(t, projDir, "B-0001")
			_, step, _ := strings.Cut(out, "Next: ")
			return step
		},
	}
	for what, print := range places {
		opens(t, what, print(), startBug)
	}
	announcedAgo(t, projDir, repoDir, "B-0001", "feature.bug_check_started", 30*time.Minute)
	for what, print := range places {
		waits(t, what, print())
		wantAll(t, what, print(), "30 min ago", answerBug)
	}
	var st struct {
		Actor, Command string
		Running        *app.RunningCheck
	}
	if err := json.Unmarshal([]byte(nextPrinted(t, projDir, "B-0001", "--json")), &st); err != nil {
		t.Fatal(err)
	}
	if st.Actor != "agent" || !strings.HasPrefix(st.Command, answerBug) || st.Running == nil || st.Running.Kind != "bug_check" || time.Since(st.Running.At) < 30*time.Minute {
		t.Errorf("json = %+v", st)
	}
	announcedAgo(t, projDir, repoDir, "B-0001", "feature.bug_check_started", 0) // a repeat restarts the count
	wantAll(t, "restarted", nextPrinted(t, projDir, "B-0001"), "less than a minute ago")
}

// F-0821 crit. 10: after 1 h the step opens one again.
func TestBugStepOpensAgainAfterAnHour(t *testing.T) {
	projDir, repoDir := routeProject(t)
	newAgentBugOutput(t, projDir)
	announcedAgo(t, projDir, repoDir, "B-0001", "feature.bug_check_started", 2*time.Hour)
	opens(t, "next id", nextPrinted(t, projDir, "B-0001"), startBug)
}

// F-0821 crit. 9, 10, 11: the second vote announces and waits the same way,
// and nothing the second checker reads says there was a first.
func TestSecondVoteStaysBlindWhileRunning(t *testing.T) {
	projDir, _ := routeProject(t)
	newAgentBugOutput(t, projDir)
	answered := mustVerify(t, projDir, "B-0001", "not-a-bug")
	opens(t, "verify answer", answered, startBug)
	opens(t, "next id", nextPrinted(t, projDir, "B-0001"), startBug)

	said := mustStart(t, projDir, "bug verify", "B-0001")
	running := nextPrinted(t, projDir, "B-0001")
	waits(t, "next id", running)
	waits(t, "next", nextPrinted(t, projDir))
	shown, err := execCerne(t, "show", "B-0001", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	packed, err := execCerne(t, "context", "B-0001", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	for what, out := range map[string]string{"--start": said, "running step": running, "show": shown, "context": packed} {
		wantNone(t, what, out, "not-a-bug answered", "second vote", "another check", "first check", "one independent check")
	}
}

// F-0821 crit. 10: an impediment step announces the check that comes after it,
// and says to wait for one already running.
func TestImpedimentStepWaitsForTheRunningCheck(t *testing.T) {
	projDir, _, repoDir := checkProject(t)
	untaggedAgentBug(t, projDir, "Save crashes")
	opens(t, "next id", nextPrinted(t, projDir, "B-0001"), startBug)
	announcedAgo(t, projDir, repoDir, "B-0001", "feature.bug_check_started", 5*time.Minute)
	got := nextPrinted(t, projDir, "B-0001")
	waits(t, "next id", got)
	wantAll(t, "next id", got, "untagged", answerBug)
}

// F-0821 crit. 9, 10: the spec critic's step, under gates.approve = review.
func TestReviewStepWaitsForTheRunningRead(t *testing.T) {
	projDir, _, repoDir := checkProject(t)
	out, err := execCerne(t, "feature", "new", "Grava", "--file", writeBodyFile(t, reviewedSpecBody),
		"--facet", "code", "--component", "store", "--on-behalf", "grave a rodada", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	opens(t, "feature new", out, startRead)
	places := map[string]func() string{
		"next id": func() string { return nextPrinted(t, projDir, "F-0001") },
		"approve --check": func() string {
			out, _ := approveCheck(t, projDir, "F-0001")
			return out
		},
		"agent approve": func() string {
			_, err := execCerne(t, "feature", "approve", "F-0001", "--dir", projDir)
			if err == nil {
				t.Fatal("approved with no round")
			}
			return err.Error()
		},
	}
	for what, print := range places {
		opens(t, what, print(), startRead)
	}
	announcedAgo(t, projDir, repoDir, "F-0001", "feature.spec_review_started", 10*time.Minute)
	for what, print := range places {
		waits(t, what, print())
	}
	wantAll(t, "next id", places["next id"](), "10 min ago", answerRead)

	mustExec(t, projDir, "spec", "review", "F-0001", "--verdict", "request-changes", "--file", writeBodyFile(t, "no\n"))
	opens(t, "asked changes", nextPrinted(t, projDir, "F-0001"), startRead)
	mustStart(t, projDir, "spec review", "F-0001")
	waits(t, "asked changes, reading again", nextPrinted(t, projDir, "F-0001"))
}

// F-0821 crit. 9, 10: what an agent's approve and hold off print after a
// request-changes on the current text.
func TestAskedChangesAnnouncesTheNextRead(t *testing.T) {
	projDir, _, _ := checkProject(t)
	out, err := execCerne(t, "feature", "new", "Grava", "--file", writeBodyFile(t, reviewedSpecBody),
		"--facet", "code", "--component", "store", "--on-behalf", "grave a rodada", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	mustExec(t, projDir, "spec", "review", "F-0001", "--verdict", "request-changes", "--file", writeBodyFile(t, "no\n"))
	places := func() map[string]string {
		_, refused := execCerne(t, "feature", "approve", "F-0001", "--dir", projDir)
		if refused == nil {
			t.Fatal("approved against a request-changes")
		}
		mustExec(t, projDir, "feature", "set", "F-0001", "--hold", "on", "--reason", "wait")
		off, err := execCerne(t, "feature", "set", "F-0001", "--hold", "off", "--on-behalf", "release it", "--dir", projDir)
		if err != nil {
			t.Fatalf("hold off: %v\n%s", err, off)
		}
		return map[string]string{"agent approve": refused.Error(), "hold off": off}
	}
	for what, got := range places() {
		wantAll(t, what, got, "asks for changes: fix the spec, then run the critic again")
		opens(t, what, got, startRead)
	}
	mustStart(t, projDir, "spec review", "F-0001")
	for what, got := range places() {
		wantAll(t, what, got, "asks for changes: fix the spec; a spec critic started")
		waits(t, what, got)
	}
}

// F-0830 crit. 3: every text that sends someone to run the spec critic leads to
// the guide, which says how to open it.
func TestSpecCriticPhrasesLeadToTheGuide(t *testing.T) {
	const guide = `cerne guide "spec review"`
	lead := func(what, out string) {
		t.Helper()
		if !strings.Contains(out, guide) {
			t.Errorf("%s does not cite %s:\n%s", what, guide, out)
		}
	}
	projDir, _, _ := checkProject(t)
	out, err := execCerne(t, "feature", "new", "Grava", "--file", writeBodyFile(t, reviewedSpecBody),
		"--facet", "code", "--component", "store", "--on-behalf", "grave a rodada", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	refusal := func() string {
		_, err := execCerne(t, "feature", "approve", "F-0001", "--dir", projDir)
		if err == nil {
			t.Fatal("approved with no approving round")
		}
		return err.Error()
	}
	check, _ := approveCheck(t, projDir, "F-0001")
	_, step, _ := strings.Cut(check, "Next: ")
	lead("no round, next", nextPrinted(t, projDir, "F-0001"))
	lead("no round, check's next step", step)
	lead("no round, check's Spec review line", reviewLine(check))
	lead("no round, refusal", refusal())

	mustExec(t, projDir, "spec", "review", "F-0001", "--verdict", "request-changes", "--file", writeBodyFile(t, "no\n"))
	lead("asked changes, next", nextPrinted(t, projDir, "F-0001"))
	lead("asked changes, refusal", refusal())

	required, _ := requiredProject(t)
	out, err = execCerne(t, "feature", "new", "Grava", "--file", writeBodyFile(t, reviewedSpecBody),
		"--facet", "code", "--component", "store", "--on-behalf", "grave a rodada", "--dir", required)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	check, _ = approveCheck(t, required, "F-0001")
	for _, l := range strings.Split(check, "\n") {
		if strings.Contains(l, "no spec review recorded") {
			lead("required, the check's impediment", l)
			return
		}
	}
	t.Errorf("no spec-unreviewed impediment:\n%s", check)
}

// F-0821 crit. 9, 10: the Spec review line under gates.approve = human, and
// the spec-unreviewed impediment of spec_review = required.
func TestSpecReviewLineWaitsForTheRunningRead(t *testing.T) {
	projDir, _ := requiredProject(t)
	setSetting(t, projDir, "gates.approve", "human")
	id := reviewCard(t, projDir, "Sem rodada", reviewedSpecBody)
	check := func() (line, impediment string) {
		out, _ := approveCheck(t, projDir, id)
		for l := range strings.Lines(out) {
			if strings.Contains(l, "spec-unreviewed: ") {
				impediment = l
			}
		}
		return reviewLine(out), impediment
	}
	line, imp := check()
	opens(t, "Spec review line", line, startRead)
	opens(t, "impediment", imp, startRead)

	mustStart(t, projDir, "spec review", id)
	line, imp = check()
	for what, got := range map[string]string{"Spec review line": line, "impediment": imp} {
		wantAll(t, what, got, waitText, "less than a minute ago")
		wantNone(t, what, got, "--start", "run a fresh-context spec critic")
	}
}

// F-0821 crit. 10, B-0198: the end-of-turn reminder stays silent while the
// check announced less than 1 h ago runs, and speaks again after it.
func TestStopIsSilentWhileTheCheckRuns(t *testing.T) {
	projDir, cacheDir, id := openedBug(t, "sess-run")
	repoDir := filepath.Join(cacheDir, "repo")
	wantAll(t, "first", stopCheck(t, projDir, "sess-run"), startBug)

	announcedAgo(t, projDir, repoDir, id, "feature.bug_check_started", 30*time.Minute)
	if out := stopCheck(t, projDir, "sess-run"); strings.TrimSpace(out) != "" {
		t.Fatalf("running: want silence, got:\n%s", out)
	}
	announcedAgo(t, projDir, repoDir, id, "feature.bug_check_started", 0)
	if out := stopCheck(t, projDir, "sess-run"); strings.TrimSpace(out) != "" {
		t.Fatalf("restarted: want silence, got:\n%s", out)
	}
}

// The key of the debt comes from the log: no Stop has to see the check
// running. The usual order is a reminder, --start, and the continuation of
// that reminder (stop_hook_active), which returns before reading anything.
func TestStopSpeaksAgainAfterAnUnansweredCheck(t *testing.T) {
	for name, between := range map[string]bool{"no stop in between": false, "only our continuation": true} {
		t.Run(name, func(t *testing.T) {
			const sess = "sess-lost"
			projDir, cacheDir, id := openedBug(t, sess)
			repoDir := filepath.Join(cacheDir, "repo")
			wantAll(t, "first", stopCheck(t, projDir, sess), id, startBug)
			announcedAgo(t, projDir, repoDir, id, "feature.bug_check_started", 30*time.Minute)
			if between {
				active := fmt.Sprintf(`{"session_id":%q,"cwd":%q,"stop_hook_active":true}`, sess, projDir)
				if out, err := execCerneStdin(t, active, "hook", "stop-check"); err != nil || strings.TrimSpace(out) != "" {
					t.Fatalf("continuation: want silence, got %q, %v", out, err)
				}
			}
			// The hour passes; past 4 h the key must still name that start.
			ageStarts(t, projDir, repoDir, id, 5*time.Hour)
			wantAll(t, "lost", stopCheck(t, projDir, sess), id, startBug)
			if out := stopCheck(t, projDir, sess); strings.TrimSpace(out) != "" {
				t.Fatalf("same start: want one reminder, got:\n%s", out)
			}
		})
	}
}

// Starting the check of one bug does not repeat the reminder of the others.
func TestStopKeepsQuietAboutTheOthersWhenOneStarts(t *testing.T) {
	const sess = "sess-two"
	projDir, cacheDir, first := openedBug(t, sess)
	repoDir := filepath.Join(cacheDir, "repo")
	if out, err := execCerne(t, "bug", "new", "Search misses accents", "--context", "c", "--steps", "1. search", "--expected", "finds × misses",
		"--level", "standard", "--origin", "agent", "--facet", "code", "--component", "store", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	markOpened(t, cacheDir, sess, "", "B-0002")
	wantAll(t, "first", stopCheck(t, projDir, sess), first, "B-0002")
	announcedAgo(t, projDir, repoDir, first, "feature.bug_check_started", 0)
	if out := stopCheck(t, projDir, sess); strings.TrimSpace(out) != "" {
		t.Fatalf("one started: want silence about the other, got:\n%s", out)
	}
}

// An incomplete bug whose check runs still owes its completion, told once.
func TestStopTellsTheIncompleteBugOnceWhileItsCheckRuns(t *testing.T) {
	const sess = "sess-seed"
	projDir, _, repoDir := checkProject(t)
	id := untaggedAgentBug(t, projDir, "Save crashes")
	markOpened(t, filepath.Dir(repoDir), sess, "", id)
	wantAll(t, "first", stopCheck(t, projDir, sess), id, "not complete")
	announcedAgo(t, projDir, repoDir, id, "feature.bug_check_started", 0)
	if out := stopCheck(t, projDir, sess); strings.TrimSpace(out) != "" {
		t.Fatalf("already told: want silence, got:\n%s", out)
	}
}
