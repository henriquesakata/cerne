package cli

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/project"
)

// promptCommand finds a quoted command: after a backtick, at the start of a
// line (fenced blocks) or in a comma list ("Allowed commands: cerne x, cerne y").
// Prose such as "register it in cerne" has none of those before it.
var promptCommand = regexp.MustCompile("(?m)(?:^|`|[:,] )cerne ([^`,\n]+)")

// commandTree is the CLI tree, built once for the checks that only read it.
var commandTree = sync.OnceValue(Root)

// quotedWord is the shape of a command or flag name, or of the MCP spelling
// (note_new) a text may take for one.
var quotedWord = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// commandExists walks the CLI tree along the words of a quoted command and
// stops at the first argument, flag or placeholder.
func commandExists(line string) bool {
	cmd := commandTree()
	for _, word := range strings.Fields(line) {
		i := slices.IndexFunc(cmd.Commands(), func(c *cobra.Command) bool { return c.Name() == word })
		if i < 0 {
			// a word where a subcommand belongs is a command that is gone
			return !quotedWord.MatchString(word) || !cmd.HasSubCommands()
		}
		cmd = cmd.Commands()[i]
	}
	return true
}

// B-0156: every `cerne …` command the Backlog chat prompt quotes exists in the
// CLI, so a removed command cannot stay (or come back) in the prompt.
func TestEveryChatPromptCommandExists(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seen := map[string]bool{}
	for _, mode := range []struct {
		llm     string
		channel bool
	}{{"claude-cli", true}, {"delegation", true}, {"delegation", false}} {
		var cfg project.Config
		cfg.LLM.Mode = mode.llm
		prompt, err := app.BuildChatSystemPrompt(repoDir, projDir, cfg, mode.channel)
		if err != nil {
			t.Fatal(err)
		}
		prompt += app.ChatCodexLiveQuery(doclang.EN)
		for _, m := range promptCommand.FindAllStringSubmatch(prompt, -1) {
			if !seen[m[1]] && !commandExists(m[1]) {
				t.Errorf("the chat prompt quotes `cerne %s`, which is not a CLI command", m[1])
			}
			seen[m[1]] = true
		}
	}
	// guards the extraction itself: one command of each quoting form
	for _, want := range []string{"feature start <id>", "brief", `reference new "<title>" --url <url> --informs F-NNNN`} {
		if !seen[want] {
			t.Errorf("extraction missed %q: %v", want, seen)
		}
	}
}
