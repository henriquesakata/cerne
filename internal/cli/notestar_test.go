package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/store"
)

// lastFeedback is the payload of the newest answer on card.
func lastFeedback(t *testing.T, repoDir, card string) map[string]string {
	t.Helper()
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]string
	for _, ev := range events {
		if ev.Type == "feature.note_feedback" && ev.EntityID == card {
			out = ev.Payload
		}
	}
	return out
}

func wantSides(t *testing.T, repoDir, helped, star, noise string) {
	t.Helper()
	got := lastFeedback(t, repoDir, "F-0001")
	if got["helped"] != helped || got["star"] != star || got["noise"] != noise {
		t.Errorf("helped %q star %q noise %q, want %q %q %q", got["helped"], got["star"], got["noise"], helped, star, noise)
	}
}

// F-0824 crit. 1: --star is accepted, a star is a help already, and an answer
// with a star alone is enough.
func TestAStarIsAHelp(t *testing.T) {
	projDir, repoDir := answerCard(t, domain.StateImplemented)
	out := mustCerne(t, "note", "feedback", "F-0001", "--star", "N-0001", "--wait", "--dir", projDir)
	if !strings.Contains(out, "F-0001: 1 helped (1 with a star), 0 noise\n") {
		t.Errorf("out = %q", out)
	}
	wantSides(t, repoDir, "N-0001", "N-0001", "")
	mustCerne(t, "note", "feedback", "F-0001", "--helped", "N-0001,N-0002", "--star", "n-0001", "--wait", "--dir", projDir)
	wantSides(t, repoDir, "N-0001,N-0002", "N-0001", "")
}

// F-0824 crit. 2: a note with a star and noise is refused and nothing is
// written; a new answer replaces the earlier one with its stars; a repeated
// option adds up.
func TestStarRefusalsReplacementAndRepeatedOptions(t *testing.T) {
	projDir, repoDir := answerCard(t, domain.StateImplemented)
	for _, extra := range [][]string{{"--wait"}, nil} {
		out, err := execCerne(t, append([]string{"note", "feedback", "F-0001", "--star", "N-0001", "--noise", "N-0001", "--dir", projDir}, extra...)...)
		if err == nil || !strings.Contains(err.Error(), "both sides") || !strings.Contains(err.Error(), "N-0001") {
			t.Fatalf("%v: %v\n%s", extra, err, out)
		}
	}
	if f, _ := answers(t, repoDir); f != 0 || len(waitingIn(t, repoDir)) != 0 {
		t.Fatalf("something was stored: %d events, %+v", f, waitingIn(t, repoDir))
	}
	mustCerne(t, "note", "feedback", "F-0001", "--star", "N-0001", "--star", "N-0002", "--wait", "--dir", projDir)
	wantSides(t, repoDir, "N-0001,N-0002", "N-0001,N-0002", "")
	mustCerne(t, "note", "feedback", "F-0001", "--helped", "N-0001", "--helped", "N-0002", "--wait", "--dir", projDir)
	wantSides(t, repoDir, "N-0001,N-0002", "", "")
	mustCerne(t, "note", "feedback", "F-0001", "--noise", "N-0001", "--noise", "N-0002", "--wait", "--dir", projDir)
	wantSides(t, repoDir, "", "", "N-0001,N-0002")
}

// F-0824 crit. 6, 7: the star reaches the event by the queue, with and without
// --skip-learnings, and the request still brings the note in helped.
func TestAStarGoesThroughTheQueue(t *testing.T) {
	for name, extra := range map[string][]string{"alone": nil, "with skip": {"--skip-learnings", "only provenance"}} {
		t.Run(name, func(t *testing.T) {
			projDir, repoDir := answerCard(t, domain.StateImplemented)
			holdQueueProcess(t, nil)
			send := func(args ...string) string {
				return mustCerne(t, append(append([]string{"note", "feedback", "F-0001", "--dir", projDir}, args...), extra...)...)
			}
			if extra == nil { // a second skip of a queued one is refused
				send("--helped", "N-0001")
			}
			send("--star", "N-0001") // one star more is no repeat
			q := waitingIn(t, repoDir)
			if extra == nil && len(q) != 2 {
				t.Fatalf("queue = %+v", q)
			}
			last := q[len(q)-1]
			if strings.Join(last.Helped, ",") != "N-0001" || !strings.Contains(last.Text, "helped N-0001; star N-0001") {
				t.Fatalf("request = %+v", last)
			}
			for _, r := range q {
				if err := app.ApplyNow(repoDir, r.Code); err != nil {
					t.Fatal(err)
				}
			}
			wantSides(t, repoDir, "N-0001", "N-0001", "")
		})
	}
}

// F-0824 crit. 6, 7: on the spot, with --wait and with --about.
func TestAStarIsWrittenOnTheSpot(t *testing.T) {
	for name, extra := range map[string][]string{"wait": {"--wait"}, "about": {"--noise", "N-0002", "--about", "N-0002=zebra"}} {
		t.Run(name, func(t *testing.T) {
			projDir, repoDir := answerCard(t, domain.StateImplemented)
			mustCerne(t, append([]string{"note", "feedback", "F-0001", "--star", "N-0001", "--dir", projDir}, extra...)...)
			noise := ""
			if name == "about" {
				noise = "N-0002"
			}
			wantSides(t, repoDir, "N-0001", "N-0001", noise)
		})
	}
}

// F-0824 crit. 6: a linked base's note takes a star, and the answer stays here.
func TestAStarOnALinkedBaseNote(t *testing.T) {
	reader, _ := linkedCards(t)
	reader.ok(t, "context", "F-0001")
	reader.ok(t, "feature", "complete", "F-0001")
	out := reader.ok(t, "note", "feedback", "F-0001", "--star", "plat:n-9001", "--wait")
	if !strings.Contains(out, "1 helped (1 with a star)") {
		t.Fatalf("feedback:\n%s", out)
	}
	got := lastFeedback(t, reader.repo, "F-0001")
	if got["helped"] != "plat:N-9001" || got["star"] != "plat:N-9001" {
		t.Errorf("answer = %v", got)
	}
}

const starLine = "add --star N-x,N-y for a note without which you would have made a mistake or redone work: it counts more than a help. " +
	"Leave it out when there is none. A note only a subagent used: answer by its report.\n"

// F-0824 crit. 3, 4: the question explains the star after the command, which
// stays as it was; only the note nobody of the card saw is left out, in the
// help too.
func TestTheQuestionExplainsTheStar(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	ids := completeCard(t, repoDir, "F-0001", 1)
	shownOn(t, repoDir, "s1", "F-0001", ids...)
	out := mustCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	want := "leave out one that is neither, or that neither you nor a subagent of yours saw.\n" +
		"cerne note feedback F-0001 --helped N-x,N-y --noise N-z\n" + starLine + "add --about "
	if !strings.Contains(out, want) {
		t.Errorf("complete lacks\n%s\ngot:\n%s", want, out)
	}
	help := mustCerne(t, "note", "feedback", "--help")
	// F-0824 crit. 11: the command help explains the star and the read note.
	for _, part := range []string{"--star N-1,N-2", "read without cerne showing it"} {
		if !strings.Contains(help, part) {
			t.Errorf("help lacks %q:\n%s", part, help)
		}
	}
	if !strings.Contains(help, "neither you nor a subagent of yours saw") || strings.Contains(help, "or that you did not see") {
		t.Errorf("help:\n%s", help)
	}
}

// F-0824 crit. 4: a subagent is asked, in one sentence, to report the notes;
// the judge born with the judging package open is not.
func TestSubagentRulesAskForTheNotesInTheReport(t *testing.T) {
	ask := "- In your final report, say which cerne notes helped you, which deserve a star (without one you would have made a mistake or redone work) and which were noise, before any last line your task fixes."
	for _, rules := range []string{hooks.SubagentRules(), hooks.SubagentRulesCodex()} {
		if strings.Count(rules, ask) != 1 {
			t.Errorf("rules ask %d times:\n%s", strings.Count(rules, ask), rules)
		}
	}
	if cut := withoutWorkList(hooks.SubagentRules()); strings.Contains(cut, "In your final report") {
		t.Errorf("the judge is asked:\n%s", cut)
	}
}

// F-0824 crit. 9: past 3 notes of a reminder, the one a card starred there
// comes before the one that only helped.
func TestAStarredNoteComesFirstInAReminder(t *testing.T) {
	_, _, repoDir := setupProject(t)
	answer := func(card, helped, star, context string) {
		payload := map[string]string{"helped": helped, "star": star, "contexts": fmt.Sprintf(`{%q:[%q]}`, helped, context)}
		if err := store.AppendEvent(repoDir, domain.NewEvent(card, "feature.note_feedback", payload, "agent")); err != nil {
			t.Fatal(err)
		}
	}
	answer("F-0001", "N-0002", "", "path:a.go")
	answer("F-0002", "N-0004", "N-0004", "path:a.go")
	answer("F-0003", "N-0003", "N-0003", "path:elsewhere.go")
	got := firstThree(repoDir, []string{"N-0001", "N-0002", "N-0003", "N-0004"}, func(n string) string { return n }, helpedOn("a.go"))
	if want := []string{"N-0004", "N-0002", "N-0001"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// F-0824 crit. 10: note show, its JSON and the card report's JSON carry the
// star; a note with none keeps the text of before.
func TestTheStarShowsBesideTheHelps(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	ids := completeCard(t, repoDir, "F-0001", 2)
	shownOn(t, repoDir, "s1", "F-0001", ids...)
	mustCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	mustCerne(t, "note", "feedback", "F-0001", "--star", "N-0001", "--helped", "N-0002", "--wait", "--dir", projDir)
	for args, want := range map[string]string{
		"note show N-0001":         "feedback on link: helped on 1 card(s), 1 with a star, noise on 0\n",
		"note show N-0002":         "feedback on link: helped on 1 card(s), noise on 0\n",
		"note show N-0001 --json":  `"starred": 1`,
		"stats --knowledge --json": `"star": [`,
	} {
		if out := mustCerne(t, append(strings.Fields(args), "--dir", projDir)...); !strings.Contains(out, want) {
			t.Errorf("%s lacks %q:\n%s", args, want, out)
		}
	}
	if out := mustCerne(t, "note", "show", "N-0002", "--json", "--dir", projDir); strings.Contains(out, "starred") {
		t.Errorf("a note with no star carries one:\n%s", out)
	}
}
