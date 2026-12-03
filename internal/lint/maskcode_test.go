package lint

import (
	"strings"
	"testing"
)

// F-0550 crit. 9: maskCode blanks fenced blocks and inline spans, keeps the
// line count, and leaves an unpaired backtick as text.
func TestMaskCode(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"single backtick span", "use `boleto` here", "use " + strings.Repeat(" ", 8) + " here"},
		{"double backtick span", "use ``bo`leto`` here", "use " + strings.Repeat(" ", 11) + " here"},
		{"fence with backticks", "a\n```\nboleto\n```\nb", "a\n   \n      \n   \nb"},
		{"fence with tildes", "a\n~~~go\nboleto\n~~~\nb", "a\n     \n      \n   \nb"},
		{"unclosed fence runs to the end", "a\n```\nboleto\nmais", "a\n   \n      \n    "},
		{"unpaired backtick stays text", "um ` solto boleto", "um ` solto boleto"},
		{"span does not cross lines", "x ` y\nboleto ` z", "x ` y\nboleto ` z"},
		{"mismatched run stays text", "x ``boleto` y", "x ``boleto` y"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := maskCode(c.in)
			if got != c.want {
				t.Fatalf("maskCode(%q) = %q, want %q", c.in, got, c.want)
			}
			if strings.Count(got, "\n") != strings.Count(c.in, "\n") {
				t.Fatalf("line count changed: %q", got)
			}
		})
	}
}
