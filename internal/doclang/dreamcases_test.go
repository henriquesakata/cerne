package doclang

import (
	"reflect"
	"testing"
)

// F-0736: a comment line heads the cases below it; it is not a case.
func TestDreamExampleGroups(t *testing.T) {
	for name, c := range map[string]struct {
		in   string
		want []DreamCaseGroup
	}{
		"plain lines":        {"a\n\n  b  ", []DreamCaseGroup{{Cases: []string{"a", "  b  "}}}},
		"a heading":          {"// internal/x/a.go\nvar ask = canAsk\nother", []DreamCaseGroup{{Head: "// internal/x/a.go", Cases: []string{"var ask = canAsk", "other"}}}},
		"two headings":       {"# one\na\n-- two\nb", []DreamCaseGroup{{Head: "# one", Cases: []string{"a"}}, {Head: "-- two", Cases: []string{"b"}}}},
		"cases then heading": {"a\n/* x */\nb", []DreamCaseGroup{{Cases: []string{"a"}}, {Head: "/* x */", Cases: []string{"b"}}}},
		"a run of comments":  {"// a\n<!-- b -->\nc", []DreamCaseGroup{{Head: "// a\n<!-- b -->", Cases: []string{"c"}}}},
		"only comments":      {"// a\n// b", nil},
		"flags are cases":    {"--flag value\n#include <x.h>\n#!shebang", []DreamCaseGroup{{Cases: []string{"--flag value", "#include <x.h>", "#!shebang"}}}},
		"empty":              {" \n", nil},
	} {
		got := DreamExampleGroups(c.in)
		if len(got)+len(c.want) > 0 && !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
