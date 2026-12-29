package skills

import (
	"strings"
	"testing"
)

// TestCerneAuthoringDocumentsGauntlet pins F-0274 (crit. 1): the canonical
// authoring skill teaches the Gauntlet protocol across its three phases — the
// bar in the spec (F-0270), the adversarial loop during implementation, and
// the per-criterion evidence the result owes (what F-0272's lint charges).
// Only contractual terms and the literal Verificação forms are pinned; the
// surrounding prose is free to be rewritten.
func TestCerneAuthoringDocumentsGauntlet(t *testing.T) {
	c := fullAuthoring(t)

	contains := func(crit, sub string) {
		t.Helper()
		if !strings.Contains(c, sub) {
			t.Errorf("%s: skill missing %q", crit, sub)
		}
	}

	// The section exists and is findable by name.
	contains("crit1", "Gauntlet")

	// (a) Spec phase: a named + reachable bar of the same class, and the three
	// literal forms F-0270 writes into the Verificação section — verbatim
	// pt-BR, since they are the text an agent writes inside a pt-BR spec.
	contains("crit1a", "Método: comparação cega")
	contains("crit1a", "Saída: vencer ou empatar")
	contains("crit1a", "Barra: não aplicável")
	contains("crit1a", "Barra: dispensada por decisão humana")
	contains("crit1a", "named")
	contains("crit1a", "same class")

	// (b) Implementation phase: TDD builders, a fresh-context critic over the
	// diff, a blind judge against the bar, and the exit condition — win or
	// tie, or a recorded human decision to stop; never a round counter.
	contains("crit1b", "builders")
	contains("crit1b", "fresh-context critic")
	contains("crit1b", "blind judge")
	contains("crit1b", "win or tie")
	contains("crit1b", "never a fixed number of rounds")

	// (c) Closing phase: result.md cites the criterion number by name, which
	// is exactly what the result-missing-evidence lint rule charges.
	contains("crit1c", "critério N")
	contains("crit1c", "result-missing-evidence")

	// F-0276: bar and artifact are extracted in the form the consumer sees
	// (rendered runtime value, served page, command output), never cut from
	// the source — the assembly layer resolves away in the product — and a
	// form finding is verified against the runtime before it becomes a
	// correction, a debt or a feature.
	contains("F-0276/1", "the rendered runtime value")
	contains("F-0276/1", "never as a cut from the source")
	contains("F-0276/1", "resolves away in the product")
	contains("F-0276/2", "by the same consumer path")
	contains("F-0276/2", "assembly residue")
	contains("F-0276/2", "verify it against the runtime")
}

// TestCerneAuthoringDocumentsGauntletFieldRules pins F-0274 (crit. 2): the
// rules that real rounds validated in F-0270/F-0271/F-0272 — a critic is
// never the builder, the judged artifact is explicitly delimited in the
// critic's prompt (the W-0181 lesson: instructions leaking into the artifact),
// a new judge each round, and a defeat produces corrections and another round.
func TestCerneAuthoringDocumentsGauntletFieldRules(t *testing.T) {
	c := fullAuthoring(t)

	contains := func(crit, sub string) {
		t.Helper()
		if !strings.Contains(c, sub) {
			t.Errorf("%s: skill missing %q", crit, sub)
		}
	}

	contains("crit2", "never the builder")
	contains("crit2", "delimit")
	contains("crit2", "a new judge every round")
	contains("crit2", "defeat produces corrections")
}

// TestCerneAuthoringDocumentsPlanOlderThanSpec pins F-0377: the skill tells
// the author that a rewritten spec wants the plan updated and pushed — an
// unchanged plan's push sends nothing — and names the lint rule that warns.
func TestCerneAuthoringDocumentsPlanOlderThanSpec(t *testing.T) {
	c := fullAuthoring(t)
	for _, sub := range []string{"plan-older-than-spec", "update the plan (a line recording the re-check is enough) and push it", "an unchanged plan sends nothing"} {
		if !strings.Contains(c, sub) {
			t.Errorf("skill missing %q", sub)
		}
	}
}

// F-0380: the skill tells the agent to record rounds with the verb, not by hand.
func TestCerneAuthoringDocumentsGauntletRecord(t *testing.T) {
	c := fullAuthoring(t)
	for _, sub := range []string{"cerne gauntlet record F-NNNN --verdict", "--ours A|B", "--critic"} {
		if !strings.Contains(c, sub) {
			t.Errorf("skill missing %q", sub)
		}
	}
}

// F-0593: the skill has the tech lead record each critic pass with the verb,
// which sums the passes and writes the critic line.
func TestCerneAuthoringDocumentsGauntletCritic(t *testing.T) {
	c := fullAuthoring(t)
	for _, sub := range []string{"cerne gauntlet critic F-NNNN --pass N --majors M", "--fixed", "--refuted", "--limit", "replaces it", "`cerne gauntlet critic F-NNNN` alone"} {
		if !strings.Contains(c, sub) {
			t.Errorf("skill missing %q", sub)
		}
	}
}

// The new tests run as the CI runs them before the critic reads, and a
// finding about the shape of the code is a finding like any other.
func TestCerneAuthoringDocumentsGauntletShape(t *testing.T) {
	c := fullAuthoring(t)
	for crit, sub := range map[string]string{
		// F-0773 crit. 5
		"crit5": "run the new tests with the CI's timezone and locale and add their output to the bundle with `--evidence <file>`",
		// F-0773 crit. 6
		"crit6/disposition": "A finding about the shape of the code gets a disposition like any other",
		"crit6/worse":       "a fix the critic asked for that leaves the shape worse is written down in that pass's notes",
	} {
		if !strings.Contains(c, sub) {
			t.Errorf("%s: skill missing %q", crit, sub)
		}
	}
	// It is a step, not one of the three roles: its own paragraph, ahead of them.
	// F-0773 crit. 5
	step, roles := strings.Index(c, "\n\n**Before the critic**"), strings.Index(c, "Three roles, three separate agents")
	if step < 0 || step > roles {
		t.Errorf("crit5: the step before the critic is inside the list of the three roles")
	}
}

// Every finding gets an answer, the minors too, and a fix is proved whole.
func TestCerneAuthoringDocumentsEveryFinding(t *testing.T) { // F-0788 crit. 6
	c := fullAuthoring(t)
	for rule, sub := range map[string]string{
		"whole scenario": "The proof of a fix reproduces the whole scenario the critic described, not only its main case.",
		"partial fix":    "A partial fix is not **corrected**: record it as a limit, with what was fixed and what still happens.",
		"minor limit":    "A minor may be accepted as a limit in one line, with the reason, without having to fix it.",
		"severities":     "When the critic grades `blocker`, `important` and `low`, the first two are majors and the last is a minor.",
		"command":        "cerne gauntlet critic F-NNNN --pass N --majors M --minors K",
		"proof form":     `"<the finding's whole scenario>; <the fix> | proof: <proof>"`,
	} {
		if !strings.Contains(c, sub) {
			t.Errorf("%s: skill missing %q", rule, sub)
		}
	}
	if strings.Contains(c, "minor findings stay out of the count") {
		t.Error("skill still leaves the minors out of the count")
	}
}

// The proof is one place, a case that remains has a rule, and the hand-written
// template shows the line as cerne writes it now.
func TestCerneAuthoringDocumentsOneProof(t *testing.T) { // F-0788 crit. 6
	c := fullAuthoring(t)
	for rule, sub := range map[string]string{
		"one place":      "The proof is one place: one `file:line` with nothing after it, or one `ran:`; name a second place or a caveat before `| proof:`.",
		"any member":     "A scenario about any member of a set (a metric, a service, an input) is fixed only when no member is left out: before you record it as fixed, look in the code for an exception, and record it as a limit if one is left out.",
		"remaining case": "If the case that remains is in the scenario the critic described, the finding is a limit, not fixed; if it is not, the finding is fixed and what remains is said in the fix text, before the proof.",
		"template en":    "accepted as a limit <…>; minors: <m> in <k> passes (r1 <m>, …) — fixed <…>; refuted <…>; accepted as a limit <…>",
		"template pt-BR": "aceitos como limite <…>; menores: <m> em <k> passadas (r1 <m>, …) — corrigidos <…>; refutados <…>; aceitos como limite <…>",
	} {
		if !strings.Contains(c, sub) {
			t.Errorf("%s: skill missing %q", rule, sub)
		}
	}
}
