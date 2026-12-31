package guide

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// TestGuideTeachesFewerCalls: asked about several ids, the renewed copy and
// the one answer of a complete, the guide's first entry says how.
func TestGuideTeachesFewerCalls(t *testing.T) {
	// F-0805 crit. 12
	for q, want := range map[string][]string{
		"how do I read several cards or documents in one call?":              {"cerne show F-0001 F-0002", "--doc spec,plan", "cerne note show N-0001 N-0002"},
		"do I need to run cerne pull after I write, to renew .docs?":         {"renews the copy under `.docs/`", "not there", "cerne show"},
		"which notes helped on this card and which were noise?":              {"--skip-learnings", "cerne note feedback"},
		"how do I answer the notes and the learnings with a single command?": {"--skip-learnings", "cerne note feedback"},
	} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 {
			t.Fatalf("%q: no entry", q)
		}
		if n := utf8.RuneCountInString(got[0].Text); n > 1200 {
			t.Errorf("%q: entry has %d characters, the guide prints 1200", q, n)
		}
		for _, w := range want {
			if !strings.Contains(got[0].Text, w) {
				t.Errorf("%q: %q lacks %q", q, got[0].Title, w)
			}
		}
	}
}

// TestNoTextSendsToPullWithoutAnEdit: what agents read teaches the new forms
// and does not ask for a pull to look at what was just written.
func TestNoTextSendsToPullWithoutAnEdit(t *testing.T) {
	// F-0805 crit. 12
	read := func(path string) string {
		b, err := os.ReadFile("../../" + path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for path, want := range map[string]string{
		".claude/agents/dev.md":                                   "cerne show F-NNNN --doc spec,plan",
		"skills/cerne-authoring/SKILL.md":                         "--skip-learnings",
		"skills/cerne-authoring/reference/lifecycle.md":           "renews the copy under `.docs/`",
		"skills/cerne-authoring/reference/notes-and-knowledge.md": "cerne note show N-0001 N-0002",
	} {
		if !strings.Contains(read(path), want) {
			t.Errorf("%s lacks %q", path, want)
		}
	}
	for _, path := range []string{
		"skills/cerne-authoring/reference/decisions-runbooks.md",
		"skills/cerne-authoring/reference/notes-and-knowledge.md",
		"skills/cerne-authoring/reference/lifecycle.md",
		".claude/agents/dev.md",
	} {
		for _, stale := range []string{"Just `cerne pull` to materialize", "Afterwards `cerne pull` refreshes", "after `cerne pull` in your worktree"} {
			if strings.Contains(read(path), stale) {
				t.Errorf("%s still says %q", path, stale)
			}
		}
	}
}
