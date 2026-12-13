package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0605 crit. 3: the table starts with the two hints, every field filled,
// and each pattern matches its long form and not the short one.
func TestHintTableHasTheTwoHints(t *testing.T) {
	for _, h := range guide.Hints() {
		if h.ID == "" || h.Match == nil || h.Text == "" || h.Question == "" || strings.Contains(h.Text, "\n") {
			t.Errorf("hint %+v has an empty field or a multi-line text", h)
		}
	}
	for cmd, want := range map[string]string{
		"cerne feature deliver F-0001 --mr https://x/pr/1":    "deliver-mr",
		"cd x && cerne feature accept F-0001 --merged":        "accept-merged-id",
		"cerne feature accept --merged F-0001":                "accept-merged-id",
		"cerne feature complete F-0001 --mr https://x/pr/1":   "",
		"cerne feature accept --merged":                       "",
		"cerne feature deliver F-0001 --commit abc":           "",
		"cerne feature accept F-0001 && echo --merged F-0002": "",
	} {
		got := guide.HintsFor(cmd)
		switch {
		case want == "" && len(got) != 0:
			t.Errorf("%q: unexpected hint %s", cmd, got[0].ID)
		case want != "" && (len(got) != 1 || got[0].ID != want):
			t.Errorf("%q: hints %+v, want %s", cmd, got, want)
		}
	}
}

// F-0605 crit. 5: each hint's question brings the FAQ entry that explains the
// short form first, so a new hint without an answering entry fails here.
func TestEveryHintQuestionRanksItsFAQEntryFirst(t *testing.T) {
	want := map[string]string{
		"deliver-mr":       "complete <F-id> --mr",
		"accept-merged-id": "cerne feature wait <id> --for done",
	}
	corpus := guide.Corpus(cli.Root())
	for _, h := range guide.Hints() {
		needle, ok := want[h.ID]
		if !ok {
			t.Fatalf("hint %s has no expected FAQ text in this test", h.ID)
		}
		got := guide.Search(corpus, h.Question, 1)
		if len(got) != 1 || got[0].Source != "faq" || !strings.Contains(got[0].Text, needle) {
			t.Errorf("%s: rank 1 = %+v, want the FAQ entry holding %q", h.ID, got, needle)
		}
	}
}

// F-0605 crit. 6: the pt-BR question of the merge acceptance reaches the
// acceptance or the wait entry.
func TestPortugueseMergeQuestionRanksAcceptOrWait(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "como saber quando o humano mesclou o PR para registrar o aceite", 1)
	if len(got) != 1 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "accept --merged") {
		t.Fatalf("rank 1 = %+v", got)
	}
}

// F-0605 crit. 7: the entry on the session names line answers the open question of what to do
// before assembling a script.
func TestDiscoverQuestionRanksTheDiscoverEntry(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "is there a cerne command for what I am about to do", 1)
	if len(got) != 1 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "names only") || len(got[0].Text) > 1200 {
		t.Fatalf("rank 1 = %+v, want the names-line entry within 1200 characters", got)
	}
}
