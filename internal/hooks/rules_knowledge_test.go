package hooks

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// F-0547 crit. 1-4: the ruleset without the feature flow drops the feature
// script and keeps the session floor.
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
	prefixes := []string{"cerne project rules", "- START", "- KNOWLEDGE", "- Picking up a NON-feature", "- HANDOFF", "- DOCS LANGUAGE", "- DUPLICATE GUARD"}
	for _, l := range []doclang.Lang{"", doclang.EN, doclang.PT} {
		want := prefixes
		if l == "" {
			want = append(append([]string{}, prefixes[:5]...), prefixes[6])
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

// F-0809 crit. 5: a project whose feature flow is off, with no knowledge mark,
// keeps the text it had, byte for byte. The goldens are the text of 0.24.1.
func TestSessionRulesFlowOffUnchanged(t *testing.T) {
	for l, n := range map[doclang.Lang]string{"": "none", doclang.EN: "en", doclang.PT: "pt-BR"} {
		want, err := os.ReadFile("testdata/session-rules-flow-off-lang-" + n + ".golden")
		if err != nil {
			t.Fatal(err)
		}
		if got := SessionRules(true, l, true); got != string(want) {
			t.Errorf("lang=%q: flow-off rules changed\n got: %q", l, got)
		}
	}
}

// F-0809 crit. 1, 2, 3: the rules of a knowledge project are these items, in
// this order, and each says what the owner asked for.
func TestKnowledgeRules(t *testing.T) {
	items := []struct {
		prefix string
		wants  []string
	}{
		{"cerne project rules", nil},
		{"- START", nil},
		{"- FIRST", []string{"for any request", "cerne search", "kind of thing", "runbook", "cerne show <id>", "follow it"}},
		{"- A QUESTION?", []string{"before you answer", "cerne ask", "Cite the ids", "the web or general knowledge", "does not cover it, say so", "offer to record it"}},
		{"- IDEAS", []string{"neither `cerne search` nor `cerne ask`", "cerne idea list"}},
		{"- WHERE IT GOES", []string{"cerne idea new", "cerne reference new", "summary", "cerne research new", "cerne note new", "cerne decision new", "cerne runbook new", "standard input"}},
		{"- RUNBOOK TITLE", []string{"the words the person would use", "prompt hook"}},
		{"- WHO DECIDES", []string{"what the person tells you to keep", "A conclusion of yours, only after their yes"}},
		{"- INSTRUCTION FILE", []string{"CLAUDE.md", "one subject, source or tool", "every request"}},
		{"- Picking up a NON-feature", []string{"Answering a question, comparing options the person asked about or recording what they sent needs no work", "alone, as the whole Bash call"}},
		{"- HANDOFF", nil},
		{"- DOCS LANGUAGE", nil},
		{"- DUPLICATE GUARD", nil},
		{"- THESE RULES WIN", []string{"cerne-authoring", "AGENTS.md", "opening work"}},
	}
	for _, l := range []doclang.Lang{doclang.EN, doclang.PT} {
		lines := strings.Split(KnowledgeRules(l), "\n")
		if len(lines) != len(items) {
			t.Fatalf("l=%q: %d lines, want %d:\n%s", l, len(lines), len(items), strings.Join(lines, "\n"))
		}
		for i, it := range items {
			if !strings.HasPrefix(lines[i], it.prefix) {
				t.Errorf("l=%q line %d = %.40q, want prefix %q", l, i, lines[i], it.prefix)
			}
			for _, w := range it.wants {
				if !strings.Contains(lines[i], w) {
					t.Errorf("l=%q %s lacks %q:\n%s", l, it.prefix, w, lines[i])
				}
			}
		}
	}
	// F-0809 crit. 2, 3: nothing of the old item, nor of its call to open work.
	for _, gone := range []string{"- KNOWLEDGE", "learned something another person", "(research,", "a question that needs more than a quick lookup", "Picking up a FEATURE", "HUMAN GATES", "GAUNTLET"} {
		if strings.Contains(KnowledgeRules(doclang.EN), gone) {
			t.Errorf("the knowledge rules still carry %q", gone)
		}
	}
	if strings.Contains(KnowledgeRules(""), "DOCS LANGUAGE") {
		t.Error("an unresolved language still prints a DOCS LANGUAGE line")
	}
}
