package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// answerCard seeds a concluded card with learnings and two notes shown to it,
// and one with no learnings at all.
func answerCard(t *testing.T, state domain.FeatureState) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	seedResultFeatures(t, repoDir, state)
	writeDoc(t, repoDir, "F-0001", "result.md", realDoc("F-0001", learnBody))
	completeCard(t, repoDir, "F-0009", 2) // two notes, and a card with no learnings
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0009", Title: "Card F-0009", State: domain.StateDone}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	shownOn(t, repoDir, "s1", "F-0001", "N-0001", "N-0002")
	shownOn(t, repoDir, "s2", "F-0009", "N-0001")
	return projDir, repoDir
}

func commits(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-list", "--count", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// answers counts the events of the two answers.
func answers(t *testing.T, repoDir string) (feedback, skips int) {
	t.Helper()
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		switch ev.Type {
		case "feature.note_feedback":
			feedback++
		case "feature.learnings_triaged":
			skips++
		}
	}
	return feedback, skips
}

// F-0805 crit. 11: both answers are one commit, on the spot, under CI and with
// the subject of a noise note.
func TestFeedbackWithSkipIsOneCommit(t *testing.T) {
	for name, extra := range map[string][]string{"wait": {"--wait"}, "CI": nil, "about": {"--about", "N-0002=zebra"}} {
		t.Run(name, func(t *testing.T) {
			projDir, repoDir := answerCard(t, domain.StateImplemented)
			if name == "CI" {
				t.Setenv("CI", "true")
			}
			before, err := strconv.Atoi(commits(t, repoDir))
			if err != nil {
				t.Fatal(err)
			}
			out := mustCerne(t, append([]string{"note", "feedback", "F-0001", "--helped", "N-0001", "--noise", "N-0002", "--skip-learnings", "only provenance", "--dir", projDir}, extra...)...)
			if !strings.Contains(out, "1 helped, 1 noise; learnings marked as triaged") {
				t.Errorf("out = %q", out)
			}
			if name == "about" && !strings.Contains(out, "N-0002 when: about:zebra") {
				t.Errorf("no subject on the note: %q", out)
			}
			if after := commits(t, repoDir); after != strconv.Itoa(before+1) {
				t.Fatalf("commits %d -> %s", before, after)
			}
			if f, s := answers(t, repoDir); f != 1 || s != 1 {
				t.Errorf("feedback %d, skips %d", f, s)
			}
		})
	}
}

// F-0805 crit. 11: when either answer is refused neither is written, queued or not.
func TestFeedbackWithSkipRefusedWritesNeither(t *testing.T) {
	cases := map[string]struct {
		args []string
		want string
	}{
		"a note not shown":       {[]string{"F-0001", "--helped", "N-0001,N-0007", "--skip-learnings", "r"}, "not shown"},
		"no learnings to skip":   {[]string{"F-0009", "--helped", "N-0001", "--skip-learnings", "r"}, "no learnings items"},
		"a subject refused":      {[]string{"F-0001", "--helped", "N-0001", "--about", "N-0001=zebra", "--skip-learnings", "r"}, "in --noise"},
		"no reason":              {[]string{"F-0001", "--helped", "N-0001", "--skip-learnings", " "}, "wants the reason"},
		"no note on either side": {[]string{"F-0001", "--skip-learnings", "r"}, "at least one note with --helped, --star or --noise; with no note to name, run cerne feature learnings --skip F-0001 --reason \"<why>\""},
	}
	for name, c := range cases {
		for _, wait := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/wait=%v", name, wait), func(t *testing.T) {
				projDir, repoDir := answerCard(t, domain.StateImplemented)
				holdQueueProcess(t, nil)
				before := commits(t, repoDir)
				args := append([]string{"note", "feedback"}, c.args...)
				if wait {
					args = append(args, "--wait")
				}
				_, err := execCerne(t, append(args, "--dir", projDir)...)
				if err == nil || !strings.Contains(err.Error(), c.want) {
					t.Fatalf("err = %v, want %q", err, c.want)
				}
				if name != "no reason" && strings.Count(err.Error(), "(nothing of this command was stored)") != 1 {
					t.Errorf("does not say that nothing was stored: %v", err)
				}
				if f, s := answers(t, repoDir); f+s != 0 || commits(t, repoDir) != before || len(waitingIn(t, repoDir)) != 0 {
					t.Errorf("feedback %d, skips %d, queue %+v", f, s, waitingIn(t, repoDir))
				}
			})
		}
	}
}

// F-0805 crit. 11: queued, the two answers are one request, counted as
// triaged while it waits and written in one commit. Its kind is one an older
// cerne does not know, so it refuses the whole instead of writing half.
func TestFeedbackWithSkipIsOneRequest(t *testing.T) {
	projDir, repoDir := answerCard(t, domain.StateImplemented)
	holdQueueProcess(t, nil)
	before := commits(t, repoDir)
	out := mustCerne(t, "note", "feedback", "F-0001", "--helped", "N-0001", "--skip-learnings", "only provenance", "--dir", projDir)
	q := waitingIn(t, repoDir)
	if len(q) != 1 || !strings.Contains(out, "queued "+q[0].Code+": note feedback and learnings skip on F-0001") ||
		q[0].Text != "helped N-0001; noise -; only provenance" {
		t.Fatalf("out = %q, queue = %+v", out, q)
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(repoDir), "queue", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if raw, err := os.ReadFile(files[0]); err != nil || !strings.Contains(string(raw), `"kind":"feedback+skip"`) {
		t.Fatalf("request = %s, %v", raw, err)
	}
	if listed := mustCerne(t, "feature", "learnings", "--dir", projDir); strings.Contains(listed, "F-0001  ") {
		t.Errorf("asked again for a waiting skip:\n%s", listed)
	}
	mustCerne(t, "queue", "apply", "--dir", projDir)
	if f, s := answers(t, repoDir); f != 1 || s != 1 || len(waitingIn(t, repoDir)) != 0 {
		t.Fatalf("feedback %d, skips %d, queue %+v", f, s, waitingIn(t, repoDir))
	}
	if n, err := strconv.Atoi(before); err != nil || commits(t, repoDir) != strconv.Itoa(n+1) {
		t.Fatalf("commits %s -> %s", before, commits(t, repoDir))
	}
}

// F-0805 crit. 11: complete asks both answers with one command, which runs.
func TestCompleteAsksBothAnswersWithOneCommand(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	ids := completeCard(t, repoDir, "F-0001", 2)
	writeDoc(t, repoDir, "F-0001", "result.md", realDoc("F-0001", learnBody))
	commitBackend(t, repoDir)
	shownOn(t, repoDir, "s1", "F-0001", ids...)

	out := mustCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	line := `cerne note feedback F-0001 --helped N-x,N-y --noise N-z --skip-learnings "<why nothing is durable>"` + "\n"
	if !strings.Contains(out, "one command answers both; leave --skip-learnings out if you recorded a learning:\n"+line) ||
		!strings.Contains(out, "nothing durable: say so in the answer about the notes below (--skip-learnings), or, with no note to name there, run cerne feature learnings --skip F-0001 --reason \"<why>\"\n") {
		t.Fatalf("complete asks:\n%s", out)
	}
	mustCerne(t, "note", "feedback", "F-0001", "--helped", "N-0001", "--noise", "N-0002", "--skip-learnings", "only provenance", "--wait", "--dir", projDir)
	if f, s := answers(t, repoDir); f != 1 || s != 1 {
		t.Errorf("feedback %d, skips %d", f, s)
	}
}

// F-0805 crit. 11: one skip of a card waits at a time, the combined request
// included. Refused at birth, it says to send the feedback alone, and nothing
// of it is stored.
func TestOneSkipOfACardWaitsAtATime(t *testing.T) {
	t.Setenv("CERNE_SESSION", "11111111-aaaa")
	both := []string{"note", "feedback", "F-0001", "--helped", "N-0001", "--skip-learnings", "only provenance"}
	alone := []string{"feature", "learnings", "--skip", "F-0001", "--reason", "only provenance"}
	const advice = "the skip is already in: send the feedback alone, without --skip-learnings (nothing of this command was stored)"
	cases := map[string]struct {
		first, second []string
		advised       bool
	}{
		"skip then both":         {alone, both, true},
		"both then skip":         {both, alone, false},
		"both then another both": {both, []string{"note", "feedback", "F-0001", "--noise", "N-0002", "--skip-learnings", "other"}, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			projDir, repoDir := answerCard(t, domain.StateImplemented)
			holdQueueProcess(t, nil)
			mustCerne(t, append(slices.Clone(c.first), "--dir", projDir)...)
			code := waitingIn(t, repoDir)[0].Code
			_, err := execCerne(t, append(slices.Clone(c.second), "--dir", projDir)...)
			if !errors.Is(err, app.ErrSkipQueued) || !strings.Contains(err.Error(), "F-0001 ("+code+", 'cerne queue' shows it)") {
				t.Fatalf("second = %v", err)
			}
			if strings.Contains(err.Error(), advice) != c.advised {
				t.Errorf("advised = %v, want %v:\n%v", !c.advised, c.advised, err)
			}
			if f, s := answers(t, repoDir); f+s != 0 || len(waitingIn(t, repoDir)) != 1 {
				t.Errorf("feedback %d, skips %d, queue %+v", f, s, waitingIn(t, repoDir))
			}
			// The same request again is still the first.
			if out := mustCerne(t, append(slices.Clone(c.first), "--dir", projDir)...); !strings.Contains(out, "queued "+code+":") {
				t.Errorf("repeat = %q", out)
			}
			// On the spot the queue goes first: another reason is refused with the
			// same advice.
			_, err = execCerne(t, "note", "feedback", "F-0001", "--helped", "N-0001", "--skip-learnings", "a third", "--wait", "--dir", projDir)
			if err == nil || !strings.Contains(err.Error(), advice) {
				t.Errorf("--wait = %v", err)
			}
			mustCerne(t, "note", "feedback", "F-0001", "--helped", "N-0001", "--wait", "--dir", projDir)
		})
	}
}

// F-0805 crit. 11: the queue's view of a combined request names its card, its
// notes and the reason of its skip.
func TestQueuedAnswerNamesBothAnswers(t *testing.T) {
	projDir, repoDir := answerCard(t, domain.StateImplemented)
	holdQueueProcess(t, nil)
	mustCerne(t, "note", "feedback", "F-0001", "--helped", "N-0001", "--skip-learnings", "only provenance", "--dir", projDir)
	q := waitingIn(t, repoDir)[0]
	if q.Kind != "feedback+skip" || !slices.Equal(q.Targets, []string{"F-0001"}) || !slices.Equal(q.Helped, []string{"N-0001"}) || q.Reason != "only provenance" {
		t.Errorf("view = %+v", q)
	}
}

// F-0805 crit. 11: with --wait or under CI, a repeat of a waiting combined
// answer applies that one instead of writing it twice.
func TestARepeatedAnswerWithWaitAppliesTheWaitingRequest(t *testing.T) {
	for _, name := range []string{"wait", "CI"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CERNE_SESSION", "11111111-aaaa")
			projDir, repoDir := answerCard(t, domain.StateImplemented)
			holdQueueProcess(t, nil)
			args := []string{"note", "feedback", "F-0001", "--helped", "N-0001", "--skip-learnings", "only provenance", "--dir", projDir}
			mustCerne(t, args...)
			code := waitingIn(t, repoDir)[0].Code
			if name == "CI" {
				t.Setenv("CI", "true")
			} else {
				args = append(args, "--wait")
			}
			out := mustCerne(t, args...)
			if !strings.Contains(out, "written: note feedback and learnings skip on F-0001 ("+code+")") {
				t.Errorf("out = %q", out)
			}
			if f, s := answers(t, repoDir); f != 1 || s != 1 || len(waitingIn(t, repoDir)) != 0 {
				t.Errorf("feedback %d, skips %d, queue %+v", f, s, waitingIn(t, repoDir))
			}
		})
	}
}
