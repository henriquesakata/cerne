package guide_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/skills"
)

// faqText is the embedded FAQ, read from its source file.
func faqText(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("faq.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// explainedText is the hand-written part of the guide's corpus: the FAQ, the
// authoring skill's SKILL.md and its reference files. A command's own --help
// is not in it: the help says what a flag does, not when or why to run it.
func explainedText(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	b.WriteString(faqText(t))
	for _, sk := range skills.All() {
		if sk.Name != "cerne-authoring" {
			continue
		}
		b.WriteString(sk.Content)
		for _, r := range sk.References {
			b.WriteString("\n" + r.Content)
		}
	}
	return b.String()
}

var fenceLine = regexp.MustCompile("(?m)^\\s*(?:```|~~~)")

// codeFragments returns every inline code span and every line inside a fenced
// block: the places where a command is written as a command.
func codeFragments(text string) []string {
	var out []string
	inFence := false
	for _, line := range strings.Split(text, "\n") {
		if fenceLine.MatchString(line) {
			inFence = !inFence
			continue
		}
		if inFence {
			out = append(out, strings.TrimSpace(line))
			continue
		}
		for _, m := range codeSpan.FindAllStringSubmatch(line, -1) {
			out = append(out, m[1])
		}
	}
	return out
}

// runnableCommands is every command an agent can run: runnable, visible, not
// deprecated, and not cobra's own help.
func runnableCommands(root *cobra.Command) []string {
	var out []string
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Deprecated != "" || sub.Name() == "help" {
				continue
			}
			if sub.Runnable() {
				out = append(out, sub.CommandPath())
			}
			walk(sub)
		}
	}
	walk(root)
	return out
}

// F-0583 crit. 1, 2: every command an agent can run is written out, as a
// command, in the FAQ or the authoring skill, where its when and why live. No
// exception list: a new command lands with its explanation.
func TestEveryCommandIsExplained(t *testing.T) {
	frags := codeFragments(explainedText(t))
	cited := func(path string) bool {
		for _, f := range frags {
			if f == path || strings.HasPrefix(f, path+" ") {
				return true
			}
		}
		return false
	}
	cmds := runnableCommands(cli.Root())
	if len(cmds) < 100 {
		t.Fatalf("walked only %d commands: the tree walk is broken", len(cmds))
	}
	for _, path := range cmds {
		if !cited(path) {
			t.Errorf("`%s` has only its --help: explain how, when and why to run it in internal/guide/faq.md or in a reference file of internal/skills/cerne-authoring/", path)
		}
	}
}

// F-0583 crit. 4: an agent that does not know a recent delivery by name asks
// the question below, and the guide's first section carries the exact command
// or key, within the text the guide prints (cut at 1200 characters).
func TestGuideAnswersRecentDeliveries(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, tc := range []struct {
		delivery, question string
		want               []string
	}{
		{"F-0575", "a colleague wrote a note on another machine: do I need cerne pull at session start?", []string{"fetches the backend on its own"}},
		{"F-0577", "through which channel did a note reach the agent?", []string{"by_channel", "recent_deliveries"}},
		{"F-0578", "how do I record that a note is still valid after I checked it?", []string{"cerne note keep", "review-due"}},
		// F-0619 crit. 8
		{"F-0619", "a note warns that the code it cites changed, what do I do", []string{"cited-code-changed", "cerne note supersede"}},
		// F-0620 crit. 11
		{"F-0620", "how do I fix the text of an idea I already captured", []string{"cerne idea edit"}},
		{"F-0620", "bring back an idea I dropped by mistake", []string{"cerne idea restore"}},
		{"F-0576", "how do I move my local agent memory into project notes?", []string{"cerne note harvest"}},
		{"F-0574", "how do I combine several notes that say the same thing?", []string{"cerne note merge", "errata"}},
		{"F-0580", "what do I ask the agent first after cerne init?", []string{`cerne guide "interview"`}},
		{"F-0563", "how do I check that the Codex sandbox lets cerne write?", []string{"cerne harness", "codex: sandbox profile"}},
		{"F-0562", "does session start change my Codex sandbox permissions?", []string{"never creates or widens", "cerne hook install --provider codex"}},
		{"F-0564", "how do I see the other documents of a feature from cerne context?", []string{"other documents", "--doc"}},
		{"F-0552", "a note about a finished feature is flagged stale: how do I stop it?", []string{"stale-note", "result cites"}},
		{"F-0548", "when should I record a research instead of a note or a reference?", []string{"cerne research new", "cerne note new", "cerne reference new"}},
		{"F-0544, F-0542", "what are the superpowers skills for and when should I turn them on?", []string{"skills.superpowers", "cerne skill install --superpowers"}},
		{"F-0537", "my MCP write was refused as a near duplicate: what do I do?", []string{"supersede"}},
		{"F-0531", "when should I let cerne download the page of a reference?", []string{"--fetch", "cerne ask"}},
		{"F-0532", "how do I get the passage that answers my question from a long source?", []string{"--max-snippet"}},
	} {
		found := guide.Search(corpus, tc.question, 1)
		if len(found) == 0 {
			t.Errorf("%s: %q finds nothing", tc.delivery, tc.question)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(found[0].Text, w) {
				t.Errorf("%s: %q — rank 1 is %q (%s), which lacks %q", tc.delivery, tc.question, found[0].Title, found[0].Source, w)
			}
		}
	}
}
