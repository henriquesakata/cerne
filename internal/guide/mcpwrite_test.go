package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0530 (N-0060): asking whether an MCP client writes, how to make the server
// read-only, or how to correct a note lands on the entry that answers with the
// tools, the flag and the one-step correction.
func TestGuideAnswersMCPWrites(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, c := range []struct {
		q    string
		want []string
	}{
		{"can my MCP client save a note?", []string{"note_new", "note_supersede", "reference_new", "runbook_new", "cerne mcp --read-only"}},
		{"how do I make cerne mcp read-only?", []string{"cerne mcp --read-only", "note_new"}},
		{"how do I correct a note?", []string{"cerne note supersede", "--reason", "stdin", "note_supersede"}},
		{"my new note was refused as a similar registration", []string{"cerne note supersede", "stdin"}},
	} {
		got := guide.Search(corpus, c.q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", c.q)
		}
		first := got[0]
		if first.Source != "faq" {
			t.Fatalf("%q: first result is %s %q, want a FAQ entry", c.q, first.Source, first.Title)
		}
		for _, w := range c.want {
			if !strings.Contains(first.Text, w) {
				t.Errorf("%q: first section %q lacks %q", c.q, first.Title, w)
			}
		}
	}
}
