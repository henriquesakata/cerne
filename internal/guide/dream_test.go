package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0618 crit. 12: an agent asking how to make cerne learn from what repeats
// across sessions, without naming the feature, gets the entry that teaches
// cerne dream first.
func TestGuideTeachesDreamFirst(t *testing.T) {
	for _, q := range []string{
		"how do I make cerne learn from what repeats across sessions",
		"a command keeps failing the same way in every session and nobody wrote a note",
		"how do I find an instruction file that is out of date",
		"where in the Settings screen of cerne ui do I turn on the session pass", // B-0155
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.Contains(got[0].Text, "cerne dream accept") || !strings.Contains(got[0].Text, "dream.enabled") {
			t.Errorf("%q: rank 1 = %+v, want the dream entry", q, got)
		}
	}
}

// F-0723 crit. 10
func TestGuideSaysWhereTheWaitingDreamProposalsShow(t *testing.T) {
	const q = "how do I know there are proposals waiting for my decision after a pass over the sessions"
	got := guide.Search(guide.Corpus(cli.Root()), q, 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "Knowledge") || !strings.Contains(got[0].Text, "Dreaming") {
		t.Errorf("rank 1 = %+v, want the entry that says where the sign shows and where to decide", got)
	}
}

// F-0738 crit. 15
func TestGuideSaysWhereTheDecidedDreamProposalsAre(t *testing.T) {
	for _, q := range []string{
		"where do I see the dreaming proposals I already accepted or rejected",
		"how many dream proposals are still pending and how many did I accept",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.Contains(got[0].Text, "#/notes/dreaming/accepted") {
			t.Errorf("%q: rank 1 = %+v, want the entry of the decided proposals", q, got)
		}
	}
}

// F-0724 crit. 13: whoever asks how to tidy the notes that are already there
// gets the pass over the notes first, command first.
func TestGuideTeachesTheReviewOfTheNotes(t *testing.T) {
	for _, q := range []string{
		"how do I clean up or reorganize the project's notes",
		"how do I find the notes that no longer help",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.Contains(got[0].Text, "cerne dream --notes --ingest") || !strings.Contains(got[0].Text, "cerne dream accept") {
			t.Errorf("%q: rank 1 = %+v, want the entry of the pass over the notes", q, got)
		}
	}
}
