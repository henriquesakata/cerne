package restmpl

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
)

// F-0779 crit. 5
func TestShortStubKeepsOnlyItsSectionsInBothLanguages(t *testing.T) {
	for _, l := range []doclang.Lang{doclang.PT, doclang.EN} {
		names := doclang.Sections(doclang.Result, l)
		for gauntlet, want := range map[bool][]string{false: names[:2], true: {names[0], names[1], names[5]}} {
			stub := ShortStubIn(l, "t", gauntlet)
			var got []string
			for _, line := range strings.Split(string(doccheck.StripHTMLComments([]byte(stub))), "\n") {
				if h, ok := strings.CutPrefix(line, "## "); ok {
					got = append(got, h)
				}
			}
			if strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("%s gauntlet=%v: sections %v, want %v", l, gauntlet, got, want)
			}
			if doccheck.HasRealContent([]byte(stub)) {
				t.Errorf("%s: the short stub reads as a written result", l)
			}
		}
	}
}
