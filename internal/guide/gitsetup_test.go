package guide_test

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0644 crit. 10: both questions land on the entry that gives the command, the
// attribute line and the two config keys.
func TestGuideAnswersAFolderThatBecameARepository(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"my folder became a git repository after cerne init", "a pasta virou repositório git depois do cerne init"} {
		got := guide.Search(corpus, q, 1)
		if len(got) != 1 || got[0].Source != "faq" {
			t.Fatalf("%q: rank 1 = %+v", q, got)
		}
		for _, w := range []string{"cerne pull", "docs.lock merge=cerne-lock", "merge.cerne-lock.name", "merge.cerne-lock.driver"} {
			if !strings.Contains(got[0].Text, w) {
				t.Errorf("%q: rank 1 %q lacks %q", q, got[0].Title, w)
			}
		}
	}
}

// F-0644 crit. 11: the init-commit entry no longer says "four files" flat out
// and the reference covers a folder that is not a repository yet.
func TestInitDocsCoverAFolderOutsideGit(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "Which files from cerne init do I commit?", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "Outside git") || strings.HasPrefix(got[0].Text, "Commit the four files") {
		t.Fatalf("rank 1 = %+v", got)
	}
	raw, err := os.ReadFile("../../docs/reference/what-init-writes.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	if !strings.Contains(doc, "## If the folder is not a git repository yet") || !strings.Contains(doc, "cerne pull") {
		t.Fatalf("what-init-writes.md lacks the section:\n%s", doc)
	}
}
