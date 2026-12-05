package guide_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// quickstartBlockRe is a block the quickstart check runs with the latest
// release: a command that release lacks must stay out of it.
var quickstartBlockRe = regexp.MustCompile("(?s)<!-- quickstart -->\n```[a-z]*\n(.*?)```")

// E-0005 criterion 13 (T-0017): the README and the first-week guide describe
// the map and the task package as how an agent starts a task — and keep
// `cerne context` out of the quickstart blocks until a release ships it.
// F-0579: the README's three-layer summary moved to the explanation page
// (docs/explanation/how-it-works.md), and the daily routine to its how-to
// page, so the guard reads the pages that now hold those phrases.
func TestDocsDescribeTheMapAndThePackage(t *testing.T) {
	for _, tc := range []struct {
		file string
		want []string
	}{
		{"../../docs/explanation/how-it-works.md", []string{"`cerne context <id>`", "the map of what is live"}},
		{"../../docs/reference/layers-and-roles.md", []string{"`cerne next`"}}, // the "what reaches an agent" table
		{"../../docs/first-week.md", []string{"`cerne context <id>`", "the map of what is live"}},
		{"../../docs/how-to/work-the-backlog.md", []string{"`cerne show <id>`"}},
	} {
		raw, err := os.ReadFile(tc.file)
		if err != nil {
			t.Fatal(err)
		}
		doc := string(raw)
		for _, w := range tc.want {
			if !strings.Contains(doc, w) {
				t.Errorf("%s lacks %q", tc.file, w)
			}
		}
		for _, m := range quickstartBlockRe.FindAllStringSubmatch(doc, -1) {
			if strings.Contains(m[1], "cerne context") {
				t.Errorf("%s: a quickstart block runs cerne context, which the latest release lacks:\n%s", tc.file, m[1])
			}
		}
	}
}
