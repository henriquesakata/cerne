package hooks

import (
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

// F-0547 crit. 5: without the mark the output is what it was.
func TestSessionRulesCodeUnchanged(t *testing.T) {
	for _, l := range []doclang.Lang{"", doclang.EN, doclang.PT} {
		on, off := SessionRules(true, l, false), SessionRules(false, l, false)
		for _, want := range []string{"Picking up a FEATURE", "ALREADY-APPROVED", "HUMAN GATES"} {
			if !strings.Contains(on, want) || !strings.Contains(off, want) {
				t.Errorf("l=%q: code rules lost %q", l, want)
			}
		}
		if !strings.Contains(on, "GAUNTLET (F-0270)") || strings.Contains(off, "GAUNTLET") || strings.Contains(on, "KNOWLEDGE") {
			t.Errorf("l=%q: gauntlet gating changed", l)
		}
	}
}
