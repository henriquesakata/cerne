package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// A push refused for unsigned commits, or for pushing to main, lands on the
// FAQ entry of the two [git] keys; moving an unsigned history lands on the
// one-time re-sign recipe the spec left to the documentation. Each answer fits
// the guide's cut, so an agent reads all of it.
// The query the push-rule hint names, and the refusals of GitLab and Gitea,
// land on the same entry, which names the three hosts.
// F-0557 crit. 10
// F-0558 crit. 9
func TestGuideAnswersSignedBackends(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	keys := []string{"`git.commit_as`", "`git.backend_branch`", "`cerne init --commit-as user --backend-branch feature/cerne`", "`includeIf`"}
	hosts := append([]string{"GitHub", "GitLab", "Gitea"}, keys...)
	recipe := []string{"git rebase --root", "`cerne lock pin`", "for every clone of it"}
	for q, wants := range map[string][]string{
		"signed commits": hosts,
		"you are not allowed to push code to protected branches": hosts,
		"branch main is protected from unverified commit":        hosts,
		"commits must have verified signatures":                  keys,
		"host that requires signed commits":                      keys,
		"pushing to main is not allowed":                         keys,
		"re-sign the unsigned history of an existing backend":    recipe,
		"move a backend with unsigned commits":                   recipe,
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		first := got[0]
		if first.Source != "faq" {
			t.Fatalf("%q: first result is %q (%s), want an FAQ entry", q, first.Title, first.Source)
		}
		for _, want := range wants {
			if !strings.Contains(first.Text, want) {
				t.Errorf("%q: first entry %q lacks %q", q, first.Title, want)
			}
		}
		if strings.HasSuffix(first.Text, "…") {
			t.Errorf("%q: entry %q is cut by the guide", q, first.Title)
		}
	}
}
