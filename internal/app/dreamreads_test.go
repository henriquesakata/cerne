package app

import (
	"os"
	"strings"
	"testing"
	"time"
)

// F-0820 crit. 7: one ingestion reads each document of a card once, however
// many proposals and words ask about it: the check runs inside the backend lock.
func TestIngestReadsEachCardDocumentOnce(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	seedNotes(t, repo, proj, queueNotes("N-0006", "N-0007")...)
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		seedDone(t, repo, 20, func(int) string { return "other" })
		return "cerne: delivered", nil
	}); err != nil {
		t.Fatal(err)
	}
	aboutCard := "F-9001"
	dreamCard(t, repo, proj, aboutCard, "Board", "jira and trello")
	h, n, s := answerSides([]string{"N-0006", "N-0007"}, nil, nil)
	ev, err := feedbackEvent(aboutCard, h, n, s, nil, "local", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dueSeed(t, repo, proj, ev)
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	reads := map[string]int{}
	readCardDoc = func(path string) ([]byte, error) {
		reads[path]++
		return os.ReadFile(path)
	}
	t.Cleanup(func() { readCardDoc = os.ReadFile })
	got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, `[
		{"kind":"trigger","target":"N-0006","when":["edit:internal/cli/a.go","about:jira,trello"],"reason":"r"},
		{"kind":"trigger","target":"N-0007","when":["edit:internal/cli/b.go","about:jira,trello"],"reason":"r"}]`), DreamRun{}, time.Now())
	if err != nil || len(got.Queued) != 2 || len(got.Refused) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	if len(reads) == 0 {
		t.Fatal("no card was read")
	}
	for path, times := range reads {
		if times > 1 {
			t.Errorf("%s read %d times", strings.TrimPrefix(path, repo), times)
		}
	}
}

// F-0820 crit. 7: two refused words of one about: are told on the note's line.
func TestRefusedWordsStayOnTheNotesLine(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	seedNotes(t, repo, proj, queueNotes("N-0006")...)
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		seedDone(t, repo, 20, func(int) string { return "release work" })
		return "cerne: delivered", nil
	}); err != nil {
		t.Fatal(err)
	}
	_, _, refused := aboutFilter(t, repo, proj, cache, "N-0006", `"when":["edit:internal/cli/a.go","about:release,work"],`)
	if !strings.HasPrefix(refused, "N-0006:") || strings.Contains(refused, "\n") || !strings.Contains(refused, `"release"`) || !strings.Contains(refused, `"work"`) {
		t.Errorf("refused = %q", refused)
	}
}
