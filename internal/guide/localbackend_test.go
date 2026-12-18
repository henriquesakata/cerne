package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

const moveEntry = "How do I move the local backend to a remote?"

// F-0643 crit. 19: both questions of the spec land on the new entry first.
func TestMoveBackendQuestionsRankTheEntryFirst(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"trocar o backend de um projeto existente de um caminho local para uma URL remota",
		"move a local backend to a remote git host",
		"move a local backend to a remote",
	} {
		got := guide.Search(corpus, q, 1)
		if len(got) != 1 || !strings.HasPrefix(got[0].Title, moveEntry) {
			t.Errorf("%q: rank 1 = %+v", q, got)
			continue
		}
		for _, want := range []string{"`cerne backend move <url>`", "`cerne push`", "git.local_backend_ok", "EMPTY", "`.cernerc` and `docs.lock`"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: the entry lost %q", q, want)
			}
		}
	}
}

// F-0643 crit. 20: the foreign-clone entry names the moved-backend case.
func TestForeignCloneEntryNamesAMovedBackend(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), `A command fails with "cache clone belongs to another backend". What now?`, 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "A command fails with \"cache clone belongs to another backend\"") {
		t.Fatalf("rank 1 = %+v", got)
	}
	for _, want := range []string{"cerne backend move", "still names the old backend", "`.cernerc` and `docs.lock`"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("the entry lacks %q:\n%s", want, got[0].Text)
		}
	}
}
