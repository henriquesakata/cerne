package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// F-0797 crit. 10: the guide answers first, in both languages.
func TestGuideAnswersWhetherAStandardFeatureNeedsAPlan(t *testing.T) {
	for _, q := range []string{"does a standard feature need a plan", "uma feature padrão precisa de plano"} {
		out, err := execCerne(t, "guide", q)
		if err != nil {
			t.Fatalf("guide %q: %v\n%s", q, err, out)
		}
		first := out
		if parts := strings.SplitN(out, "\n## ", 3); len(parts) == 3 {
			first = parts[0] + parts[1]
		}
		for _, want := range []string{"gates.plan", "`advanced`", "--check"} {
			if !strings.Contains(first, want) {
				t.Errorf("%q: first section lacks %q:\n%s", q, want, out)
			}
		}
	}
}

// F-0797 crit. 10: the help, the session rules and the skill say the rule with
// the key.
func TestEveryTeacherNamesThePlanKey(t *testing.T) {
	help, err := execCerne(t, "feature", "start", "--help")
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{"help of feature start": help, "session rules": hooks.SessionRules(true, "en", false)}
	for _, p := range []string{
		"../hooks/assets/cerne-register-reminder.sh",
		"../../skills/cerne-authoring/SKILL.md",
		"../../skills/cerne-authoring/reference/lifecycle.md",
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		texts[p] = string(b)
	}
	for name, text := range texts {
		if !strings.Contains(text, "gates.plan") || !strings.Contains(text, "advanced") {
			t.Errorf("%s does not say the rule with gates.plan", name)
		}
	}
}
