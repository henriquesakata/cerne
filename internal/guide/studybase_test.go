package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0531 crit. 9: asking how to build a study base, register a video or put
// questions to the sources lands on one FAQ entry that names the two optional
// skills, their install commands and their risks.
func TestGuideAnswersStudyBase(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"study base", "how do I add a video", "ask questions about my sources"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		first := got[0]
		if first.Source != "faq" || !strings.Contains(first.Title, "study base") {
			t.Fatalf("%q: first result is %q", q, first.Title)
		}
		for _, want := range []string{
			"cerne reference new --url <url> --fetch",
			"watch",
			"npx skills add bradautomates/claude-video -g --skill watch",
			"notebooklm-py",
			`uv tool install "notebooklm-py[browser]"`,
			"master token",
			"`gemini` engine sends the video to Google",
			"unofficial API",
		} {
			if !strings.Contains(first.Text, want) {
				t.Errorf("%q: entry lacks %q", q, want)
			}
		}
	}
}
