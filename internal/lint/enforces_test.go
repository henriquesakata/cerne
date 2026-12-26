package lint

import (
	"reflect"
	"testing"
)

// mark is the text of a mark, split so that this file carries none itself.
const mark = "cerne:" + "enforces"

// F-0754 crit. 1, 2, 11
func TestParseEnforceMarks(t *testing.T) {
	for line, want := range map[string][]EnforceMark{
		"// " + mark + " N-0291":                          {{ID: "N-0291"}},
		"\t# " + mark + " N-0291, N-0021 and D-0010":      {{ID: "N-0291"}, {ID: "N-0021"}, {ID: "D-0010"}},
		"# " + mark + " N-0291 (ci)":                      {{ID: "N-0291", CI: true}},
		"# " + mark + " N-0291, N-0021 (CI)":              {{ID: "N-0291", CI: true}, {ID: "N-0021", CI: true}},
		"# " + mark + " N-0291 (ci), N-0021":              {{ID: "N-0291", CI: true}, {ID: "N-0021", CI: true}},
		"# " + mark + " N-0291 -- slow suite (ci)":        {{ID: "N-0291", CI: true}},
		"      {/* " + mark + " N-0291 */}":               {{ID: "N-0291"}},
		"//! " + mark + " N-0291":                         {{ID: "N-0291"}},
		"/* " + mark + " N-0291 */":                       {{ID: "N-0291"}},
		" * " + mark + " n-0291: the message, not N-0009": {{ID: "N-0291"}},
		"<!-- " + mark + " N-0291 -->":                    {{ID: "N-0291"}},
		"-- " + mark + " N-0291":                          {{ID: "N-0291"}},
		"; " + mark + " N-0291":                           {{ID: "N-0291"}},
		"// " + mark + " N-0291, N-0291":                  {{ID: "N-0291"}},
		`fmt.Println("// ` + mark + ` N-0291")`:           nil, // a string, not a comment
		"// see " + mark + " N-0291 in the guide":         nil, // prose about a mark
		"// " + mark + " F-0754":                          nil,
		"// " + mark + "":                                 nil,
		"// " + mark + "ment N-0291":                      nil,
	} {
		for i := range want {
			want[i].File, want[i].Line = "a.go", 2
		}
		if got := ParseEnforceMarks("a.go", "package a\n"+line+"\n"); !reflect.DeepEqual(got, want) {
			t.Errorf("%q = %+v, want %+v", line, got, want)
		}
	}
	for _, f := range []string{"README.md", "docs/a.MD", "site/x.mdx", "a.markdown", ".docs/current/x.sh"} {
		if got := ParseEnforceMarks(f, "# "+mark+" N-0291"); got != nil {
			t.Errorf("%s: %+v", f, got)
		}
	}
	if got := ParseEnforceMarks(".github/workflows/x.yml", "# "+mark+" N-0291 (ci)\r\n"); len(got) != 1 || !got[0].CI {
		t.Errorf("workflow: %+v", got)
	}
}
