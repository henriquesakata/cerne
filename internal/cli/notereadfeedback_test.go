package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const readGroup = "read by you or a subagent, without cerne showing them; they count the same:\n"

// readingCard is the card F-0001 in development, bound to an agent's session an
// hour ago, with notes N-0001.. that are older than that and never delivered.
func readingCard(t *testing.T, notes int) (projDir, repoDir string) {
	t.Helper()
	noSession(t)
	projDir, _, repoDir = setupProject(t)
	ids := completeCard(t, repoDir, "F-0001", notes)
	for _, id := range ids {
		n, err := store.LoadNote(repoDir, id)
		if err != nil {
			t.Fatal(err)
		}
		n.CreatedAt = time.Now().Add(-48 * time.Hour)
		if err := store.SaveNote(repoDir, n); err != nil {
			t.Fatal(err)
		}
		writeNoteBody(t, repoDir, id, "# Title of "+id+"\n\nKeep the boleto "+id+" in order.")
	}
	commitBackend(t, repoDir)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s-read")
	t.Setenv("CERNE_ACTOR", "agent") // only an agent's read is logged
	shownOn(t, repoDir, "s-read", "F-0001")
	return projDir, repoDir
}

// asksAbout completes F-0001 and returns the question.
func asksAbout(t *testing.T, projDir string) string {
	t.Helper()
	return mustCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
}

// F-0824 crit. 5: a note found by search and opened, or opened by its id, is
// asked about apart, also when nothing was delivered; a help in it is recorded
// as found by search.
func TestANoteReadWithoutDeliveryTakesAnAnswer(t *testing.T) {
	for name, read := range map[string][][]string{
		"search then show": {{"search", "boleto"}, {"show", "N-0001"}},
		"opened by id":     {{"note", "show", "N-0001"}},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, repoDir := readingCard(t, 1)
			for _, args := range read {
				mustCerne(t, append(args, "--dir", projDir)...)
			}
			out := asksAbout(t, projDir)
			want := "Which of these notes helped on F-0001, and which were noise?\n" + readGroup + "  N-0001  Title of N-0001  (read)\nhelped: "
			if !strings.Contains(out, want) {
				t.Fatalf("complete lacks\n%s\ngot:\n%s", want, out)
			}
			mustCerne(t, "note", "feedback", "F-0001", "--star", "N-0001", "--wait", "--dir", projDir)
			got := lastFeedback(t, repoDir, "F-0001")
			if got["contexts"] != `{"N-0001":["search"]}` {
				t.Errorf("contexts = %s", got["contexts"])
			}
		})
	}
}

// F-0824 crit. 5: what cerne ask answered with, among the first three sources,
// counts as read, in the card's usage record too.
func TestANoteAnsweredByAskTakesAnAnswer(t *testing.T) {
	projDir, repoDir := readingCard(t, 1)
	mustCerne(t, "ask", "boleto N-0001", "--dir", projDir)
	if out := asksAbout(t, projDir); !strings.Contains(out, readGroup+"  N-0001  ") {
		t.Fatalf("complete:\n%s", out)
	}
	u, err := app.BuildCardUsage(filepath.Dir(repoDir), repoDir, projDir, "F-0001")
	if err != nil || u == nil || !slices.Contains(u.Opened, "N-0001") {
		t.Fatalf("usage = %+v, %v", u, err)
	}
}

// F-0824 crit. 5: a note born during the card is not asked about, and the group
// lists up to 10.
func TestTheReadGroupSkipsNewbornNotesAndStopsAtTen(t *testing.T) {
	projDir, repoDir := readingCard(t, 12)
	seedLearnNote(t, repoDir, "N-0100", "born here", nil, nil, domain.NoteActive, time.Now())
	commitBackend(t, repoDir)
	for i := range 12 {
		mustCerne(t, "note", "show", fmt.Sprintf("N-%04d", i+1), "--dir", projDir)
	}
	mustCerne(t, "note", "show", "N-0100", "--dir", projDir)
	out := asksAbout(t, projDir)
	if !strings.Contains(out, "  and 2 more\n") || strings.Contains(out, "N-0100") || strings.Count(out, "(read)") != 10 {
		t.Errorf("complete:\n%s", out)
	}
	if _, err := execCerne(t, "note", "feedback", "F-0001", "--helped", "N-0100", "--wait", "--dir", projDir); err == nil {
		t.Error("a note born during the card was taken")
	}
}

// F-0824 crit. 5: a note two cards had to find on their own is one they
// missed, and the pass over the due notes asks for its review.
func TestTwoCardsThatSearchedForANoteMakeItDue(t *testing.T) {
	projDir, repoDir := readingCard(t, 1)
	completeCard(t, repoDir, "F-0002", 0)
	shownOn(t, repoDir, "s-other", "F-0002")
	for card, sess := range map[string]string{"F-0001": "s-read", "F-0002": "s-other"} {
		t.Setenv("CLAUDE_CODE_SESSION_ID", sess)
		mustCerne(t, "note", "show", "N-0001", "--dir", projDir)
		mustCerne(t, "feature", "complete", card, "--dir", projDir)
		mustCerne(t, "note", "feedback", card, "--helped", "N-0001", "--wait", "--dir", projDir)
	}
	_, request, _, err := app.BuildDreamNotesDue(repoDir, projDir, filepath.Dir(repoDir), "", "due-1.json", time.Now())
	if err != nil || !strings.Contains(request, "missed on F-0001 (Card F-0001), F-0002 (Card F-0002)") {
		t.Fatalf("the request lacks the miss: %v\n%s", err, request)
	}
}

// F-0824 crit. 5: the MCP ask tool runs with --json and prints the notes whole,
// so what it answered counts as read too.
func TestANoteAnsweredByTheMCPAskTakesAnAnswer(t *testing.T) {
	projDir, _ := readingCard(t, 1)
	if out, err := jsonExec(projDir, false)([]string{"ask", "boleto N-0001", "--json"}, ""); err != nil || !strings.Contains(string(out), "N-0001") {
		t.Fatalf("ask: %v\n%s", err, out)
	}
	if out := asksAbout(t, projDir); !strings.Contains(out, readGroup+"  N-0001  ") {
		t.Fatalf("complete:\n%s", out)
	}
}

// F-0824 crit. 5: a note cerne brought to this session on an earlier card, and
// that the agent reopens on the next one, was not missing: it is asked about
// apart and keeps the context that brought it.
func TestAReopenedNoteKeepsTheContextOfItsDelivery(t *testing.T) {
	projDir, repoDir := readingCard(t, 1)
	completeCard(t, repoDir, "F-0002", 0)
	shownOn(t, repoDir, "s-read", "F-0001", "N-0001")
	if err := cost.AppendBind(filepath.Dir(repoDir), cost.Bind{Session: "s-read", Entity: "F-0002", Harness: cost.HarnessClaudeCode, TS: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	mustCerne(t, "note", "show", "N-0001", "--dir", projDir)
	if out := mustCerne(t, "feature", "complete", "F-0002", "--dir", projDir); !strings.Contains(out, readGroup+"  N-0001  ") {
		t.Fatalf("complete:\n%s", out)
	}
	mustCerne(t, "note", "feedback", "F-0002", "--helped", "N-0001", "--wait", "--dir", projDir)
	if got := lastFeedback(t, repoDir, "F-0002")["contexts"]; got != `{"N-0001":["link"]}` {
		t.Errorf("contexts = %s", got)
	}
}

// F-0824 crit. 5: only the first three sources of ask count as read.
func TestOnlyTheFirstThreeSourcesOfAskCount(t *testing.T) {
	projDir, _ := readingCard(t, 4)
	var got struct {
		Sources []struct {
			Source string `json:"source"`
		} `json:"sources"`
	}
	out := mustCerne(t, "ask", "boleto", "--json", "--dir", projDir)
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &got); err != nil || len(got.Sources) != 4 {
		t.Fatalf("sources: %v\n%s", err, out)
	}
	fourth := got.Sources[3].Source
	asked := asksAbout(t, projDir)
	if strings.Count(asked, "(read)") != 3 || strings.Contains(asked, "  "+fourth+"  ") {
		t.Errorf("complete:\n%s", asked)
	}
	if _, err := execCerne(t, "note", "feedback", "F-0001", "--helped", fourth, "--wait", "--dir", projDir); err == nil || !strings.Contains(err.Error(), "not shown") {
		t.Errorf("the fourth was taken: %v", err)
	}
}
