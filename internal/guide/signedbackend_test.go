package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// The two FAQ entries a refused backend push leads to, told apart by title:
// a signature or committer-email refusal needs only git.commit_as; a refusal
// to push or create the branch also needs git.backend_branch (F-0559).
const (
	signedEntry = "host that requires signed commits"
	branchEntry = "another backend branch"
	resignEntry = "re-sign the unsigned history"
)

// The refusal phrases of each class, as the three hosts write them (the
// push-rule markers of F-0558); an entry carries its own class and never the
// other's.
var (
	signedPhrases = []string{"`Commits must have verified signatures`", "`Commit must be signed`", "`Committer email`", "`protected from unverified commit`"}
	branchPhrases = []string{"`Cannot create ref due to creations being restricted`", "`Changes must be made through a pull request`",
		"`not allowed to push code to protected branches`", "`not allowed to create protected branches`", "`Not allowed to push to protected branch`"}
)

// What each entry must carry besides its phrases: its fix, the step after it,
// and its last sentence (the guide cuts from the end).
var entryWants = map[string][]string{
	signedEntry: append([]string{"GitHub", "GitLab", "Gitea",
		"`cerne settings set git.commit_as user --scope project`", "`cerne init --commit-as user`",
		"a refused push leaves nothing behind", "`includeIf`", "is in the entry on moving cerne to another backend branch."}, signedPhrases...),
	branchEntry: append([]string{"GitHub", "GitLab", "Gitea",
		"`cerne settings set git.backend_branch feature/cerne --scope project`", "names the cache clone",
		"`cerne init --backend-branch feature/cerne`", "as the entry on a host that requires signed commits says."}, branchPhrases...),
	resignEntry: {"git rebase --root", "`cerne lock pin`", "for every clone of it"},
}

// otherClass is what an entry must never carry: the other class's phrases and,
// for the signature entry, the branch setting.
var otherClass = map[string][]string{
	signedEntry: append([]string{"git.backend_branch", "--backend-branch"}, branchPhrases...),
	branchEntry: signedPhrases,
}

// A refused push lands first on the entry of its class, whole: the text of
// each host's refusal, the query the push-rule hint names, and the questions
// of F-0557. The signature entry does not send anyone to git.backend_branch.
// F-0557 crit. 10
// F-0558 crit. 9
// F-0559 crit. 1, 2, 3
func TestGuideAnswersSignedBackends(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for q, want := range map[string]string{
		"signed commits":                                         signedEntry,
		"commits must have verified signatures":                  signedEntry,
		"commit must be signed":                                  signedEntry,
		"committer email is not verified":                        signedEntry,
		"branch main is protected from unverified commit":        signedEntry,
		"host that requires signed commits":                      signedEntry,
		"cannot create ref due to creations being restricted":    branchEntry,
		"changes must be made through a pull request":            branchEntry,
		"you are not allowed to push code to protected branches": branchEntry,
		"you are not allowed to create protected branches":       branchEntry,
		"not allowed to push to protected branch main":           branchEntry,
		"pushing to main is not allowed":                         branchEntry,
		"re-sign the unsigned history of an existing backend":    resignEntry,
		"move a backend with unsigned commits":                   resignEntry,
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		first := got[0]
		if first.Source != "faq" || !strings.Contains(first.Title, want) {
			t.Errorf("%q: first result is %q (%s), want the FAQ entry on %q", q, first.Title, first.Source, want)
			continue
		}
		for _, w := range entryWants[want] {
			if !strings.Contains(first.Text, w) {
				t.Errorf("%q: entry %q lacks %s", q, first.Title, w)
			}
		}
		for _, w := range otherClass[want] {
			if strings.Contains(first.Text, w) {
				t.Errorf("%q: entry %q carries %s, of the other kind of refusal", q, first.Title, w)
			}
		}
		if strings.HasSuffix(first.Text, "…") {
			t.Errorf("%q: entry %q is cut by the guide", q, first.Title)
		}
	}
	// The hint names "signed commits"; a GH013 refusal often carries both
	// classes, so the branch entry comes with it.
	var titles []string
	for _, s := range guide.Search(corpus, "signed commits", 3) {
		titles = append(titles, s.Title)
	}
	if !strings.Contains(strings.Join(titles, "\n"), branchEntry) {
		t.Errorf("signed commits: the branch entry is not among the first three:\n%s", strings.Join(titles, "\n"))
	}
}
