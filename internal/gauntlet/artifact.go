// Package gauntlet builds the inputs of the Gauntlet protocol's roles. It is
// pure text assembly plus a read-only git diff: it never writes to a backend.
package gauntlet

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// ErrNoCriteria means the spec has no acceptance criteria section.
var ErrNoCriteria = errors.New("spec has no acceptance criteria section")

// constraintsIdx is the position of the constraints section in the old plan
// template (pinned by TestConstraintsIndexPinned).
const constraintsIdx = 4

// Input is everything the critic's bundle is made of.
type Input struct {
	Lang  doclang.Lang
	Spec  string // spec.md, or "" when absent
	Plan  string // plan.md, or "" when absent
	Notes string // the builder's declared deviations, optional
	Diff  string
	// Rules is the project rules block, always written, before the diff.
	Rules Rules
	// Files is what the diff created or enlarged, the largest growth first:
	// the table that says where it concentrated.
	Files []FileLines
	// TestPatterns names the project's test files; empty is the default ones.
	TestPatterns []string
	// Evidence is runtime output, each file in its own fence before the diff.
	Evidence []Evidence
	// History is the notes of each recorded pass (F-0594): when not empty it
	// takes the place of Notes in the criteria fence.
	History []Pass
	// Passes are the recorded passes of the critic: the bundle asks to confirm
	// each fix in them (F-0788).
	Passes []CriticPass
	// Delta is the diff since DeltaFrom (a short sha or ref), in its own fence
	// before the diff's; empty for none.
	Delta, DeltaFrom string
	// DeltaTo is where the delta ends: "" is HEAD, else the short sha of --ref.
	DeltaTo string
}

// Pass is one recorded pass of the critic: its number, the short sha it was
// recorded at and the notes of that pass alone.
type Pass struct {
	N           int
	Head, Notes string
}

// Evidence is one file of runtime proof: its display name and whole body.
type Evidence struct{ Name, Body string }

type fences struct {
	critStart, critEnd, diffStart, diffEnd, notes, evPre, evStart, evEnd string
	history, rule, pass, deltaPre, deltaStart, deltaEnd                  string
}

var fenceText = map[doclang.Lang]fences{
	doclang.PT: {"=== CRITÉRIOS (início) ===", "=== CRITÉRIOS (fim) ===", "=== DIFF (início) ===", "=== DIFF (fim) ===", "Desvios declarados pelo builder", "=== EVIDÊNCIA: ", " (início) ===", " (fim) ===",
		"Histórico das passadas", "Só não reporte de novo um achado refutado ou aceito como limite, salvo se o DELTA o reabrir.", "Passada", "=== DELTA: ", " (início) ===", " (fim) ==="},
	doclang.EN: {"=== CRITERIA (start) ===", "=== CRITERIA (end) ===", "=== DIFF (start) ===", "=== DIFF (end) ===", "Builder's declared deviations", "=== EVIDENCE: ", " (start) ===", " (end) ===",
		"Pass history", "Only a finding that was refuted or accepted as a limit is not to be reported again, unless the DELTA reopens it.", "Pass", "=== DELTA: ", " (start) ===", " (end) ==="},
}

type section struct{ heading, text string }

// splitSections cuts md at its level-2 headings, ignoring "## " inside code fences.
func splitSections(md string) []section {
	var out []section
	inCode := false
	for _, line := range strings.Split(md, "\n") {
		if doclang.Fence(line) {
			inCode = !inCode
		}
		if h, ok := strings.CutPrefix(line, "## "); ok && !inCode {
			out = append(out, section{heading: strings.TrimSpace(h)})
		}
		if len(out) > 0 {
			out[len(out)-1].text += line + "\n"
		}
	}
	return out
}

// planContracts picks the plan's sections the critic reads: the rules, the
// traps and the author's own, never the order (F-0803). A plan with any heading
// of the old template is read as it was: the constraints section and every
// section outside that template.
func planContracts(plan string) []string {
	template, constraints := map[string]bool{}, map[string]bool{}
	for _, l := range doclang.Langs() {
		old := doclang.LegacyPlanSections(l)
		for _, h := range old {
			template[strings.ToLower(h)] = true
		}
		constraints[strings.ToLower(old[constraintsIdx])] = true
	}
	secs := splitSections(plan)
	legacy := slices.ContainsFunc(secs, func(s section) bool { return template[strings.ToLower(s.heading)] })
	var out []string
	for _, s := range secs {
		h := strings.ToLower(s.heading)
		keep := !doclang.IsOrderSection(s.heading)
		if legacy {
			keep = constraints[h] || !template[h]
		}
		if keep {
			out = append(out, strings.TrimSpace(s.text))
		}
	}
	return out
}

// Assemble renders the critic's single-file bundle: the criteria fence (spec
// criteria, plan contracts, builder notes), the fixes to confirm, then the diff
// fence.
func Assemble(in Input) (string, error) {
	f, ok := fenceText[in.Lang]
	if !ok {
		f = fenceText[doclang.PT]
	}
	var parts []string
	secs := splitSections(in.Spec)
	// "Contexto" is a heading of other cards too: the bug sections count only
	// in a spec that has the bug's own expected × actual section.
	isBug := false
	for _, s := range secs {
		isBug = isBug || doclang.IsBugReportSection(s.heading)
	}
	for _, s := range secs {
		// A bug card has no criteria section: its report is the bar (B-0037).
		if doclang.IsCriteriaSection(s.heading) || isBug && doclang.IsBugSection(s.heading) {
			parts = append(parts, strings.TrimSpace(s.text))
		}
	}
	if len(parts) == 0 {
		return "", ErrNoCriteria
	}
	contracts := planContracts(in.Plan)
	if len(contracts) == 0 {
		contracts = []string{"(no plan contracts)"}
	}
	parts = append(parts, contracts...)
	if len(in.History) > 0 {
		h := "## " + f.history + "\n\n" + f.rule
		for _, p := range in.History {
			h += fmt.Sprintf("\n\n### %s %d (%s)\n\n%s", f.pass, p.N, p.Head, strings.TrimSpace(p.Notes))
		}
		parts = append(parts, h)
	} else if n := strings.TrimSpace(in.Notes); n != "" {
		parts = append(parts, "## "+f.notes+"\n\n"+n)
	}
	var b strings.Builder
	b.WriteString(f.critStart + "\n" + strings.Join(parts, "\n\n") + "\n" + f.critEnd + "\n\n")
	writeFixes(&b, in.Lang, in.Passes)
	writeWhatElse(&b, in.Lang)
	writeFileTable(&b, in.Lang, in.Files)
	writeLoosened(&b, in.Lang, in.Diff, in.TestPatterns)
	for _, e := range in.Evidence {
		body := e.Body
		if !strings.HasSuffix(body, "\n") {
			body += "\n"
		}
		b.WriteString(f.evPre + e.Name + f.evStart + "\n" + body + f.evPre + e.Name + f.evEnd + "\n\n")
	}
	writeRules(&b, in.Lang, in.Rules)
	if d := strings.TrimRight(in.Delta, "\n"); d != "" {
		span := in.DeltaFrom + ".." + cmp.Or(in.DeltaTo, "HEAD")
		b.WriteString(f.deltaPre + span + f.deltaStart + "\n" + d + "\n" + f.deltaPre + span + f.deltaEnd + "\n\n")
	}
	b.WriteString(f.diffStart + "\n" + strings.TrimRight(in.Diff, "\n") + "\n" + f.diffEnd + "\n")
	return b.String(), nil
}
