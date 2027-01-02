package cli

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// unreadStdin fails the test when the command reads it.
type unreadStdin struct{ t *testing.T }

func (s unreadStdin) Read([]byte) (int, error) {
	s.t.Error("--start read the standard input")
	return 0, errors.New("read")
}

// start runs verb --start over a standard input that must stay unread.
func start(t *testing.T, projDir, verb, id string, extra ...string) (string, error) {
	t.Helper()
	group, sub, _ := strings.Cut(verb, " ")
	root := Root()
	var out strings.Builder
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(unreadStdin{t})
	root.SetArgs(append([]string{group, sub, id, "--start", "--dir", projDir}, extra...))
	err := root.Execute()
	return out.String(), err
}

func mustStart(t *testing.T, projDir, verb, id string) string {
	t.Helper()
	out, err := start(t, projDir, verb, id)
	if err != nil {
		t.Fatalf("%s --start: %v\n%s", verb, err, out)
	}
	return out
}

// F-0821 crit. 1: the announcement is one event with who and when; the card,
// its rounds and its checks stay as they were.
func TestStartAnnouncesWithoutChangingTheCard(t *testing.T) {
	for verb, c := range map[string]struct {
		card  func(t *testing.T, projDir string) string
		event string
		says  []string
	}{
		"bug verify": {
			card:  func(t *testing.T, projDir string) string { return agentBug(t, projDir, "Save crashes") },
			event: "feature.bug_check_started",
			says:  []string{"an agent is checking whether the bug exists", "cerne bug verify B-0001 --verdict <confirmed|not-a-bug|unsure>"},
		},
		"spec review": {
			card:  func(t *testing.T, projDir string) string { return reviewCard(t, projDir, "Grava", reviewedSpecBody) },
			event: "feature.spec_review_started",
			says:  []string{"a critic is reading the spec", "cerne spec review F-0001 --verdict approve|request-changes --reversible yes|no --structural yes|no [--why \"<reason>\"] --file <findings.md>"},
		},
	} {
		t.Run(verb, func(t *testing.T) {
			projDir, origin, repoDir := checkProject(t)
			id := c.card(t, projDir)
			before := loadCard(t, repoDir, id)
			was, _ := cardEvents(t, repoDir, id)
			commits := gitOut(t, origin, "rev-list", "--count", "main")

			out := mustStart(t, projDir, verb, strings.ToLower(id))

			wantAll(t, "output", out, append(c.says, id, "4 h")...)
			types, byType := cardEvents(t, repoDir, id)
			if !reflect.DeepEqual(types, append(was, c.event)) {
				t.Errorf("events = %v, want %v and %s", types, was, c.event)
			}
			if ev := byType[c.event]; !strings.HasPrefix(ev.Actor, "agent") || ev.At.IsZero() {
				t.Errorf("event = %+v, want who and when", ev)
			}
			if after := loadCard(t, repoDir, id); !reflect.DeepEqual(after, before) {
				t.Errorf("card changed:\n%+v\n%+v", before, after)
			}
			if files := reviewFiles(t, repoDir, id); len(files) != 0 {
				t.Errorf("a round was written: %v", files)
			}
			if now := gitOut(t, origin, "rev-list", "--count", "main"); now == commits {
				t.Error("nothing reached the backend")
			}
			mustStart(t, projDir, verb, id) // repeating restarts the count
			if types, _ := cardEvents(t, repoDir, id); len(types) != len(was)+2 {
				t.Errorf("events after a repeat = %v", types)
			}
		})
	}
}

// refusedStart checks that --start refuses with the reason the answer gets,
// says nothing was announced and writes nothing.
func refusedStart(t *testing.T, projDir, origin, verb, id string, sentinel, answer error) {
	t.Helper()
	if answer == nil {
		t.Fatalf("the answer of %s %s was not refused", verb, id)
	}
	commits := gitOut(t, origin, "rev-list", "--count", "main")
	_, err := start(t, projDir, verb, id)
	if !errors.Is(err, sentinel) || !strings.Contains(err.Error(), answer.Error()) {
		t.Errorf("--start = %v, want the answer's reason: %v", err, answer)
	}
	if err != nil {
		wantAll(t, "refusal", err.Error(), "nothing was announced", "may be started anyway")
	}
	if now := gitOut(t, origin, "rev-list", "--count", "main"); now != commits {
		t.Error("a refused --start wrote to the backend")
	}
}

// F-0821 crit. 2, 9
func TestStartRefusesAsTheAnswerDoes(t *testing.T) {
	projDir, origin, repoDir := checkProject(t)
	feature := reviewCard(t, projDir, "Grava", reviewedSpecBody)
	approved := agentBug(t, projDir, "Save crashes")
	mustVerify(t, projDir, approved, "confirmed", fromSpec...)
	linked := agentBug(t, projDir, "Load crashes")
	linkIssue(t, projDir, repoDir, linked)
	stub := reviewCard(t, projDir, "Sem spec", reviewedSpecBody)
	writeDocRaw(t, repoDir, stub, "spec.md", "---\ncerne_id: "+stub+"\n---\n\n"+spectmpl.StubIn(doclang.PT, "Sem spec"))
	commitBackend(t, repoDir)
	verify := func(t *testing.T, id string) error {
		_, err := verifyBug(t, projDir, id, "unsure")
		return err
	}
	for name, id := range map[string]string{"missing": "B-0099", "not a bug": feature, "not candidate": approved} {
		t.Run("bug verify "+name, func(t *testing.T) {
			refusedStart(t, projDir, origin, "bug verify", id, app.ErrBugCheck, verify(t, id))
		})
	}
	t.Run("bug verify tracker", func(t *testing.T) {
		setSetting(t, projDir, "gates.approve", "tracker")
		refusedStart(t, projDir, origin, "bug verify", linked, app.ErrBugCheck, verify(t, linked))
		setSetting(t, projDir, "gates.approve", "review")
	})
	t.Run("bug verify off", func(t *testing.T) {
		setSetting(t, projDir, "gates.bug_check", "off")
		refusedStart(t, projDir, origin, "bug verify", linked, app.ErrBugCheck, verify(t, linked))
		setSetting(t, projDir, "gates.bug_check", "on")
	})

	review := func(t *testing.T, id string) error {
		_, err := execCerne(t, "spec", "review", id, "--verdict", "request-changes", "--file", writeBodyFile(t, "- x\n"), "--dir", projDir)
		return err
	}
	for name, id := range map[string]string{"missing": "F-0099", "stub spec": stub} {
		t.Run("spec review "+name, func(t *testing.T) {
			refusedStart(t, projDir, origin, "spec review", id, app.ErrSpecReview, review(t, id))
		})
	}
	for _, state := range []domain.FeatureState{domain.StateDone, domain.StateRejected, domain.StateSuperseded} {
		t.Run("spec review "+string(state), func(t *testing.T) {
			setState(t, repoDir, feature, state)
			refusedStart(t, projDir, origin, "spec review", feature, app.ErrSpecReview, review(t, feature))
		})
	}
}

// F-0821 crit. 2: --start does not go with an option that describes the answer.
func TestStartRefusesTheAnswerOptions(t *testing.T) {
	projDir, origin, _ := checkProject(t)
	bug := agentBug(t, projDir, "Save crashes")
	feature := reviewCard(t, projDir, "Grava", reviewedSpecBody)
	commits := gitOut(t, origin, "rev-list", "--count", "main")
	for _, c := range []struct {
		verb, id string
		flag     []string
		sentinel error
	}{
		{"bug verify", bug, []string{"--verdict", "unsure"}, app.ErrBugCheck},
		{"bug verify", bug, []string{"--file", "r.md"}, app.ErrBugCheck},
		{"bug verify", bug, []string{"--source", "spec"}, app.ErrBugCheck},
		{"bug verify", bug, []string{"--handled-by", "F-0001"}, app.ErrBugCheck},
		{"spec review", feature, []string{"--verdict", "approve"}, app.ErrSpecReview},
		{"spec review", feature, []string{"--file", "r.md"}, app.ErrSpecReview},
		{"spec review", feature, []string{"--spec-changed"}, app.ErrSpecReview},
	} {
		_, err := start(t, projDir, c.verb, c.id, c.flag...)
		if !errors.Is(err, c.sentinel) || !strings.Contains(err.Error(), c.flag[0]) {
			t.Errorf("%s --start %v = %v", c.verb, c.flag, err)
		}
	}
	if now := gitOut(t, origin, "rev-list", "--count", "main"); now != commits {
		t.Error("a refused --start wrote to the backend")
	}
}

// F-0821 crit. 9: with the backend out of reach nothing is announced, and the
// command says the agent may be started anyway.
func TestStartOffline(t *testing.T) {
	for verb, sentinelCard := range map[string]func(t *testing.T, projDir string) string{
		"bug verify":  func(t *testing.T, projDir string) string { return agentBug(t, projDir, "Save crashes") },
		"spec review": func(t *testing.T, projDir string) string { return reviewCard(t, projDir, "Grava", reviewedSpecBody) },
	} {
		t.Run(verb, func(t *testing.T) {
			projDir, origin, repoDir := checkProject(t)
			id := sentinelCard(t, projDir)
			was, _ := cardEvents(t, repoDir, id)
			if err := os.Rename(origin, origin+".away"); err != nil {
				t.Fatal(err)
			}
			_, err := start(t, projDir, verb, id)
			if err == nil {
				t.Fatal("--start succeeded offline")
			}
			wantAll(t, "error", err.Error(), "nothing was announced", "may be started anyway")
			if types, _ := cardEvents(t, repoDir, id); !reflect.DeepEqual(types, was) {
				t.Errorf("events = %v", types)
			}
		})
	}
}

// F-0821 crit. 12: the Backlog chat runs neither command, with --start too.
func TestStartIsNotTheChats(t *testing.T) {
	projDir, _, _ := checkProject(t)
	t.Setenv(llm.DenyLifecycleEnv, "")
	for _, verb := range []string{"bug verify", "spec review"} {
		if _, err := start(t, projDir, verb, "B-0001"); !errors.Is(err, verbs.ErrLifecycleDenied) {
			t.Errorf("%s --start = %v, want the chat refusal", verb, err)
		}
	}
}
