package hooks

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// F-0547 crit. 1-4: the knowledge ruleset drops the feature script and keeps
// the session floor.
func TestSessionRulesKnowledge(t *testing.T) {
	for _, l := range []doclang.Lang{"", doclang.EN, doclang.PT} {
		for _, gauntlet := range []bool{true, false} {
			s := SessionRules(gauntlet, l, true)
			// F-0547 crit. 1
			for _, gone := range []string{"Picking up a FEATURE", "ALREADY-APPROVED", "HUMAN GATES", "GAUNTLET"} {
				if strings.Contains(s, gone) {
					t.Errorf("l=%q gauntlet=%v: knowledge rules carry %q", l, gauntlet, gone)
				}
			}
			// F-0547 crit. 2
			for _, want := range []string{"KNOWLEDGE", "cerne note new", "cerne reference new"} {
				if !strings.Contains(s, want) {
					t.Errorf("l=%q gauntlet=%v: missing %q", l, gauntlet, want)
				}
			}
			// F-0547 crit. 4
			for _, want := range []string{"START a session", "NON-feature", "cerne work start", "cerne work done", "cerne work list", "HANDOFF", "DUPLICATE GUARD"} {
				if !strings.Contains(s, want) {
					t.Errorf("l=%q gauntlet=%v: missing %q", l, gauntlet, want)
				}
			}
			// F-0547 crit. 3
			if l == "" {
				if strings.Contains(s, "DOCS LANGUAGE") {
					t.Errorf("empty language still prints a DOCS LANGUAGE line")
				}
				continue
			}
			if !strings.Contains(s, "DOCS LANGUAGE: "+string(l)) || strings.Contains(s, "Spec sections") || strings.Contains(s, "Plan sections") || strings.Contains(s, "Result sections") || strings.Contains(s, doclang.Display(doclang.BarLabel, l)+":") {
				t.Errorf("l=%q: language line is not the short one:\n%s", l, s)
			}
		}
	}
}

// F-0547 crit. 5: without the mark the output is what it was, byte for byte.
// The goldens were generated from SessionRules as it stood before F-0547.
func TestSessionRulesCodeUnchanged(t *testing.T) {
	names := map[doclang.Lang]string{"": "none", doclang.EN: "en", doclang.PT: "pt-BR"}
	for _, g := range []bool{true, false} {
		for l, n := range names {
			file := "testdata/session-rules-code-gauntlet-" + strconv.FormatBool(g) + "-lang-" + n + ".golden"
			want, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if got := SessionRules(g, l, false); got != string(want) {
				t.Errorf("gauntlet=%v lang=%q: code-project rules differ from %s\n got: %q", g, l, file, got)
			}
		}
	}
}

// F-0547 crit. 1-4: the knowledge block is exactly these items, in this order.
func TestSessionRulesKnowledgeOrder(t *testing.T) {
	prefixes := []string{"cerne project rules", "- START", "- DISCOVER", "- KNOWLEDGE", "- Picking up a NON-feature", "- HANDOFF", "- DOCS LANGUAGE", "- DUPLICATE GUARD"}
	for _, l := range []doclang.Lang{"", doclang.EN, doclang.PT} {
		want := prefixes
		if l == "" {
			want = append(append([]string{}, prefixes[:6]...), prefixes[7])
		}
		lines := strings.Split(SessionRules(true, l, true), "\n")
		if len(lines) != len(want) {
			t.Fatalf("l=%q: %d lines, want %d:\n%s", l, len(lines), len(want), strings.Join(lines, "\n"))
		}
		for i, p := range want {
			if !strings.HasPrefix(lines[i], p) {
				t.Errorf("l=%q line %d = %.40q, want prefix %q", l, i, lines[i], p)
			}
		}
	}
}
