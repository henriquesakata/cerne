package hooks

import (
	"os"
	"strings"
	"testing"
)

// TestRegisterRulesIncludesPickupInstruction (F-0208 crit. 3): the session
// reminder every agent reads at boot instructs opening the pickup work before
// writing the plan, not just at `feature start`.
func TestRegisterRulesIncludesPickupInstruction(t *testing.T) {
	for _, want := range []string{
		"cerne work start",
		"<planning, in the docs language>",
		"--ref F-NNNN",
		"F-0208",
	} {
		if !strings.Contains(RegisterRules, want) {
			t.Fatalf("RegisterRules missing %q:\n%s", want, RegisterRules)
		}
	}
}

// TestRegisterReminderScriptMatchesGoRules: the shell asset installed into
// projects (cerne-register-reminder.sh) carries the same pickup instruction
// as the Go copy — both are read at session start, one per provider surface.
func TestRegisterReminderScriptMatchesGoRules(t *testing.T) {
	body, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	for _, want := range []string{
		"cerne work start",
		"<planning, in the docs language>",
		"--ref F-NNNN",
		"F-0208",
		// B-0086: the origin choice, in the Go copy and the shell copy alike.
		"--origin agent",
	} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("cerne-register-reminder.sh missing %q", want)
		}
	}
}

// TestRegisterRulesBarIsAProposal (F-0308 crit. 10): the GAUNTLET rule says the
// agent's Barra: line is a proposal, the human approve is its acceptance, and
// the check comes before the approve request — in both session-start copies.
func TestRegisterRulesBarIsAProposal(t *testing.T) {
	body, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	for name, text := range map[string]string{"RegisterRules": RegisterRules, "cerne-register-reminder.sh": string(body)} {
		for _, want := range []string{"is a proposal", "the human approve is its acceptance", "cerne feature approve <id> --check"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", name, want)
			}
		}
	}
}

// TestRegisterRulesPlanningClosesOnStart (F-0341): the pickup rule tells the
// agent the planning work closes by itself at `feature start`, in both
// session-start copies.
func TestRegisterRulesPlanningClosesOnStart(t *testing.T) {
	body, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	const want = "It closes by itself at `cerne feature start` (F-0341)."
	for name, text := range map[string]string{"RegisterRules": RegisterRules, "cerne-register-reminder.sh": string(body)} {
		if !strings.Contains(text, want) {
			t.Errorf("%s missing %q", name, want)
		}
	}
}

// TestRegisterRulesCompleteCard (F-0336 crit. 8): the session rule asks for
// the whole card in the registration act — spec, tags and capability — in
// both session-start copies, not the spec alone.
func TestRegisterRulesCompleteCard(t *testing.T) {
	body, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	for name, text := range map[string]string{"RegisterRules": RegisterRules, "cerne-register-reminder.sh": string(body)} {
		for _, want := range []string{"Register it complete in that same act", "--facet", "--component", "--capability C-"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", name, want)
			}
		}
	}
}

// TestRegisterRulesReadCodeFirst (B-0059): the FEATURE rule tells the agent to
// read the code the request touches before writing the spec, in the static
// copy, the asset fallback and the dynamic SessionRules.
func TestRegisterRulesReadCodeFirst(t *testing.T) {
	body, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	const want = "read the code the request touches"
	for name, text := range map[string]string{"RegisterRules": RegisterRules, "SessionRules(true)": SessionRules(true, "", false), "cerne-register-reminder.sh": string(body)} {
		rule := text[strings.Index(text, "Picking up a FEATURE?"):]
		if j := strings.Index(rule, "\n- "); j > 0 {
			rule = rule[:j]
		}
		if !strings.Contains(rule, want) {
			t.Errorf("%s: the FEATURE rule lacks %q", name, want)
		}
	}
}

// TestSessionRules_LightMode (F-0364, Ajustes 2 e 3): the dynamic session
// text drops the GAUNTLET item in light mode and keeps it otherwise; the
// static Cursor rule keeps it with the light-mode escape; no copy cites the
// stray F-0545 id any more.
func TestSessionRules_LightMode(t *testing.T) {
	if s := SessionRules(false, "", false); strings.Contains(s, "GAUNTLET") || strings.Contains(s, "Barra:") || !strings.Contains(s, "HUMAN GATES") || !strings.Contains(s, "DUPLICATE GUARD") {
		t.Fatalf("light mode session rules:\n%s", s)
	}
	if s := SessionRules(true, "", false); !strings.Contains(s, "GAUNTLET (F-0270)") || strings.Contains(s, "skip it when") {
		t.Fatalf("gauntlet-on session rules:\n%s", s)
	}
	body, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatal(err)
	}
	// The Cursor rule is static and carries the escape; the Claude Code script
	// asks cerne for the item instead (TestReminder_LightMode).
	if !strings.Contains(RegisterRules, `(skip it when .cernerc sets [gates] gauntlet = "off")`) {
		t.Error("RegisterRules: static GAUNTLET item lacks the light-mode escape")
	}
	for name, text := range map[string]string{"RegisterRules": RegisterRules, "cerne-register-reminder.sh": string(body)} {
		if strings.Contains(text, "F-0545") {
			t.Errorf("%s cites F-0545", name)
		}
	}
}

// handoffRuleLines are the two F-0368 crit. 14 lines every session reads.
var handoffRuleLines = []string{
	"Passing the baton? `cerne work handoff W-… --next …` and pass only the HO- code.",
	"Received an HO-? First action: `cerne handoff take HO-…`.",
	// B-0070: a session that continues a card without an HO- binds itself.
	"with no HO- (a fork, an app handoff)? First action: `cerne work start \"F-NNNN: <what>\" --ref F-NNNN` — it binds your session to the card's cost.",
}

// TestRegisterRulesHandoff (F-0368 crit. 14): both session-start copies, with
// the Gauntlet on and off, tell how to pass and how to take the baton.
func TestRegisterRulesHandoff(t *testing.T) {
	body, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"RegisterRules": RegisterRules, "SessionRules(false)": SessionRules(false, "", false), "cerne-register-reminder.sh": string(body)} {
		for _, want := range handoffRuleLines {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", name, want)
			}
		}
	}
}

// B-0100: the agent read "every card creation" as every registration and
// passed --on-behalf to `work start`; "neither is refused" read backwards.
func TestRegisterRulesOnBehalfScope(t *testing.T) {
	if strings.Contains(RegisterRules, "yours; neither is refused") {
		t.Fatalf("RegisterRules still says \"yours; neither is refused\"")
	}
	want := "take neither; a creation with neither is refused"
	if !strings.Contains(RegisterRules, want) {
		t.Fatalf("RegisterRules missing %q", want)
	}
}

// B-0113: a defect the human reports in the chat became `cerne work start`
// ("error investigation") or `cerne feature new` in every session, because the
// session rules named no bug route. Every session-start copy names it, before
// the NON-feature item, and that item no longer claims a reported bug.
func TestRegisterRulesBugRoute(t *testing.T) {
	body, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatal(err)
	}
	copies := map[string]string{
		"RegisterRules":              RegisterRules,
		"SessionRules(true)":         SessionRules(true, "", false),
		"SessionRules(false)":        SessionRules(false, "", false),
		"cerne-register-reminder.sh": string(body),
	}
	for name, text := range copies {
		bug := lineWithPrefix(text, "- A human REPORTS A BUG")
		if bug == "" {
			t.Errorf("%s has no bug item", name)
			continue
		}
		for _, want := range []string{"cerne bug new", "--on-behalf", "cerne feature start B-NNNN", "not a feature and not a work entry"} {
			if !strings.Contains(bug, want) {
				t.Errorf("%s bug item missing %q:\n%s", name, want, bug)
			}
		}
		if strings.Index(text, bug) > strings.Index(text, "- Picking up a NON-feature") {
			t.Errorf("%s: the bug item comes after the NON-feature item", name)
		}
		if nf := lineWithPrefix(text, "- Picking up a NON-feature"); !strings.Contains(nf, "no bug reported") {
			t.Errorf("%s: the NON-feature item still takes a reported bug:\n%s", name, nf)
		}
	}
}

func lineWithPrefix(text, prefix string) string {
	for _, ln := range strings.Split(text, "\n") {
		if strings.HasPrefix(ln, prefix) {
			return ln
		}
	}
	return ""
}

// F-0605 crit. 1: the session rules carry no DISCOVER item — the command names
// line replaced it — in the static rules, the three SessionRules modes and the
// installed script.
func TestNoDiscoverItemInAnyRuleText(t *testing.T) {
	script, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{
		"RegisterRules": RegisterRules,
		"full":          SessionRules(true, "", false),
		"light":         SessionRules(false, "", false),
		"knowledge":     SessionRules(true, "", true),
		"script":        string(script),
	}
	for name, text := range texts {
		if strings.Contains(text, "DISCOVER") {
			t.Errorf("%s still has a DISCOVER item", name)
		}
	}
}

// F-0614 crit. 7: the NON-feature item names research, troubleshooting and a
// question that needs more than a quick lookup, asks for a verb + object title and says that
// tokens and time are recorded only by `cerne work done` — in the static
// rules, the three session modes (knowledge included) and the installed script.
// F-0646 crit. 6: a quick lookup is not a task; script and Go carry the same text.
func TestNonFeatureItemTeachesTheCostRecording(t *testing.T) {
	body, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatal(err)
	}
	copies := map[string]string{
		"RegisterRules":              RegisterRules,
		"full":                       SessionRules(true, "", false),
		"light":                      SessionRules(false, "", false),
		"knowledge":                  SessionRules(true, "", true),
		"cerne-register-reminder.sh": string(body),
	}
	for name, text := range copies {
		nf := lineWithPrefix(text, "- Picking up a NON-feature")
		if strings.Contains(nf, "answered with tools") {
			t.Errorf("%s: the NON-feature item still calls a question answered with tools a task", name)
		}
		for _, want := range []string{"research", "troubleshooting", "a question that needs more than a quick lookup", "A quick lookup (up to two tool calls, no edit) needs no work.", "verb + object", "only by `cerne work done`", "Tokens and active time"} {
			if !strings.Contains(nf, want) {
				t.Errorf("%s: the NON-feature item is missing %q:\n%s", name, want, nf)
			}
		}
	}
}

// F-0634 crit. 8: the first `cerne feature new` a session rule or the
// authoring skill shows carries --file (the complete card), and each says a
// batch registers one complete card at a time; --context is a quick capture.
func TestSessionRulesLeadWithFile(t *testing.T) {
	script, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{"RegisterRules": RegisterRules, "SessionRules(true)": SessionRules(true, "", false), "cerne-register-reminder.sh": string(script)}
	for _, f := range []string{"SKILL.md", "reference/lifecycle.md", "reference/epics.md"} {
		b, err := os.ReadFile("../../skills/cerne-authoring/" + f)
		if err != nil {
			t.Fatal(err)
		}
		texts[f] = string(b)
	}
	for name, text := range texts {
		const open = "`cerne feature new "
		i := strings.Index(text, open)
		if i < 0 {
			t.Fatalf("%s: no `cerne feature new example", name)
		}
		first := text[i+1:]
		first = first[:strings.Index(first, "`")]
		if !strings.Contains(first, "--file") || strings.Contains(first, "--context") {
			t.Errorf("%s: the first feature new example must lead with --file, got `%s`", name, first)
		}
		if !strings.Contains(text, "one complete card at a time") {
			t.Errorf("%s: must say a batch registers one complete card at a time", name)
		}
	}
}

// F-0635: the session-start rule every agent reads — not only the skill's
// reference files, which an agent seldom opens — tells an investigation to
// log each finding and to close with the conclusion and what was left
// unverified, in both session-start copies.
func TestRegisterRulesInvestigationLeavesATrail(t *testing.T) {
	body, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	const want = "In an investigation, log each finding as it appears — `cerne work log W-… \"<finding>\"`, ruled-out hypotheses too — and close with the conclusion and what was left unverified, in the note or a research with `--informs W-…`."
	for name, text := range map[string]string{"RegisterRules": RegisterRules, "cerne-register-reminder.sh": string(body), "knowledge rules": SessionRules(true, "", true)} {
		if !strings.Contains(text, want) {
			t.Errorf("%s lacks the investigation rule", name)
		}
	}
}

// F-0642 crit. 13: the session rules (default and knowledge variants) and the
// subagent rules tell the agent to run the verbs that bind alone, as the whole
// Bash call, and say why in a clause.
func TestRules_StartVerbsRunAlone(t *testing.T) {
	for name, text := range map[string]string{
		"SessionRules":           SessionRules(false, "", false),
		"SessionRules knowledge": SessionRules(false, "", true),
		"SubagentRules":          SubagentRules(),
	} {
		for _, want := range []string{"alone, as the whole Bash call", "the hook binds your session from that call", "feature start", "handoff take"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
}

// F-0796 crit. 10: the FEATURE rule of the session teaches what the spec
// template asks for, in the static copy, the dynamic rules and the script.
func TestRegisterRulesSayWhatTheSpecHolds(t *testing.T) {
	body, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	for name, text := range map[string]string{"RegisterRules": RegisterRules, "SessionRules(true)": SessionRules(true, "", false), "cerne-register-reminder.sh": string(body)} {
		for _, want := range []string{
			"the demand and the criteria, and elsewhere only what an agent would not find in the code or would not look for",
			"the other places the change reaches",
			"one or two real file:line",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: the FEATURE rule lacks %q", name, want)
			}
		}
		if strings.Contains(text, "the Problem cites real file:line") {
			t.Errorf("%s: still asks the Problem to cite file:line without a bound", name)
		}
	}
}

// F-0805 crit. 12: the session rules teach the fewer calls.
func TestSessionRulesTeachFewerCalls(t *testing.T) {
	for _, want := range []string{"Read several in one call: `cerne show A B --doc spec,plan`."} {
		if !strings.Contains(registerHead, want) {
			t.Errorf("the session rules lack %q", want)
		}
	}
}
