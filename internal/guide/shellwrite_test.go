package guide_test

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// The question about a note that stays away when the agent touches the file is
// answered first, in both languages, and the skill and the changelog say the
// shell counts.
//
// F-0823 crit. 15
func TestGuideExplainsTheShellWrite(t *testing.T) {
	for _, q := range []string{
		"por que a minha nota não aparece quando o agente mexe no arquivo?",
		"why does my note not show up when the agent touches the file?",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "shell command") || !strings.Contains(got[0].Text, "its own") {
			t.Errorf("%q: first result is %+v", q, got)
		}
	}
	for file, want := range map[string]string{
		"../../skills/cerne-authoring/reference/notes-and-knowledge.md": "a file note once per agent",
		"../../skills/cerne-authoring/reference/work-and-handoffs.md":   "a shell write included",
		"../../CHANGELOG.md": "sees what an agent writes through the shell",
	} {
		if raw, err := os.ReadFile(file); err != nil || !strings.Contains(string(raw), want) {
			t.Errorf("%s does not say %q (%v)", file, want, err)
		}
	}
}
