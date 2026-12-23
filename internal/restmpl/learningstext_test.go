package restmpl

import "testing"

// F-0720 crit. 12: the whole learnings section, pt-BR or English, "" when it
// has no content.
func TestLearningsText(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"pt-BR": {"## Resultado\n\nOk.\n\n## Aprendizados e desvios\n<!-- o modelo -->\n\nAntes.\n\n- um\n  - sub\n\n## Gauntlet\n\nBarra: x\n", "Antes.\n\n- um\n  - sub"},
		"en":    {"## Learnings and deviations\n\n- one\n", "- one"},
		"none":  {"## Resultado\n\nOk.\n", ""},
		"empty": {"## Aprendizados e desvios\n<!-- só o modelo -->\n\n## Gauntlet\n", ""},
		"n/a":   {"## Aprendizados e desvios\n\nN/A\n", ""},
	}
	for name, c := range cases {
		if got := LearningsText(c.in); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
