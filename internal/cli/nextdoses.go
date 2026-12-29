package cli

import (
	"cmp"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// The DEBTS block of cerne next (F-0726): a few of the agent's findings, the
// rest in one line. With the header and that line it stays under 1,200
// characters: nextDoses lines of at most nextDoseLine each.
const (
	nextDoses       = 3
	nextDoseLine    = 330
	nextDoseCommand = 160
	nextDosePos     = 100
)

// printNextDoses prints up to nextDoses of the agent's findings, blocking
// first, then the entity changed last, and one line with both totals. person
// is how many findings wait for the person; changed and states are the
// entities' records.
func printNextDoses(out io.Writer, findings []lint.Finding, person int, changed map[string]time.Time, states map[string]domain.FeatureState) {
	var mine []lint.Finding
	for _, f := range findings {
		if lint.Owner(f.Rule) == lint.OwnerAgent && !f.Downgraded {
			mine = append(mine, f)
		}
	}
	// Stable: findings without a date stay at the end, in report order.
	slices.SortStableFunc(mine, func(a, b lint.Finding) int {
		if ab, bb := lint.Blocking(a), lint.Blocking(b); ab != bb {
			if ab {
				return -1
			}
			return 1
		}
		return cmp.Compare(changed[doseID(b)].Unix(), changed[doseID(a)].Unix())
	})
	for _, f := range mine[:min(len(mine), nextDoses)] {
		fmt.Fprintln(out, doseLine(f, states[f.Entity]))
	}
	if len(mine) > nextDoses || person > 0 {
		fmt.Fprintf(out, "  %d yours, %d for the person to decide (the Lint screen of cerne ui) — all: cerne lint\n", len(mine), person)
	}
	fmt.Fprintln(out)
}

// doseLine is one finding on one line: the Detail is cut to fit, the command
// never is.
func doseLine(f lint.Finding, state domain.FeatureState) string {
	pos := []rune(findingPos(f))
	if len(pos) > nextDosePos {
		pos = append([]rune{'…'}, pos[len(pos)-nextDosePos+1:]...)
	}
	head := "  " + strings.ToUpper(f.Rule) + " " + string(pos)
	tail := " → " + doseCommand(f, state)
	detail := []rune(strings.Join(strings.Fields(f.Detail), " "))
	room := nextDoseLine - utf8.RuneCountInString(head+tail) - len(" — ")
	switch {
	case room < 20:
		return head + tail
	case len(detail) > room:
		detail = append(detail[:room-1], '…')
	}
	return head + " — " + string(detail) + tail
}

var (
	entityID    = regexp.MustCompile(`^[A-Z]{1,2}-\d+$`)
	dosedDoc    = regexp.MustCompile(`^content/(notes|decisions|runbooks|references|errata)/([A-Z]{1,2}-\d+)\.md$`)
	featureDoc  = regexp.MustCompile(`^content/features/([A-Z]-\d+)/(spec|plan|result)\.md$`)
	supersedeOk = regexp.MustCompile(`<!-- lint:ok-superseded ([A-Z]{1,2}-\d+) -->`)
)

// noteReachDose is the command of note-unreachable: the pass when the Fix is
// that one, else the link of one note.
func noteReachDose(fix string) string {
	if fix == lint.NoteReachPass {
		return lint.NoteReachPass
	}
	return "cerne note link <id> --informs <F-…>"
}

// kindOf names the command group of an entity; "" when the id is of another one.
func kindOf(id string) string {
	if domain.IsFeatureID(id) {
		return "feature"
	}
	prefix, _, _ := strings.Cut(id, "-")
	return map[string]string{"N": "note", "D": "decision", "R": "reference", "RB": "runbook"}[prefix]
}

// editDoc is the edit of a live note, decision, runbook or reference.
func editDoc(id string) string {
	return fmt.Sprintf("edit .docs/current/%ss/%s-*.md, then cerne push", kindOf(id), id)
}

// errataCommand appends text to id's errata; "" for a kind that has none. A
// runbook erratum declares its step, so one that changes none says so.
func errataCommand(id, text string) string {
	switch kind := kindOf(id); kind {
	case "reference", "":
		return ""
	case "runbook":
		return "cerne runbook errata " + id + " " + text + " --no-step"
	default:
		return "cerne " + kind + " errata " + id + " " + text
	}
}

// doseID is the entity f is about: its own, or the one the path names when the
// finding is about the file itself; "" when neither is an id.
func doseID(f lint.Finding) string {
	id := f.Entity
	if m := dosedDoc.FindStringSubmatch(f.File); id == "" && m != nil {
		id = m[2]
	}
	if !entityID.MatchString(id) {
		return ""
	}
	return id
}

// doseCommand is what solves f, built from the rule, the ids, the file path and
// the state only. A title or a document's text never reaches it, and it is
// never a person's act (approve, accept, retire, deciding): Detail is not read,
// and a Fix is only compared, or used when it holds ids alone.
func doseCommand(f lint.Finding, state domain.FeatureState) string {
	id := doseID(f)
	var docDir, docID string
	if m := dosedDoc.FindStringSubmatch(f.File); m != nil {
		docDir, docID = m[1], m[2]
	}
	switch f.Rule {
	case lint.RuleStaleWork:
		if id != "" {
			return "cerne work done " + id
		}
	case lint.RuleWorkOutlivedFeature:
		if strings.HasPrefix(f.Fix, "cerne work done "+id+" ") && utf8.RuneCountInString(f.Fix) <= nextDoseCommand {
			return f.Fix
		}
	case lint.RuleErrataPending:
		// Deciding is a person's act: the agent merges, or asks and records.
		if f.Fix == "cerne runbook merge "+id {
			return f.Fix
		}
		return fmt.Sprintf(`cerne show %s, ask the person, then cerne runbook decide %s <item> --by <alias> --quote "<their words>"`, id, id)
	case lint.RuleInstructionBrokenPath, lint.RuleInstructionFileLagging, lint.RuleOrphanCriterionTest, lint.RuleEpicMarkOtherChild:
		// An instruction file or a test mark is edited where it is.
		if c := "edit " + f.File; f.File != "" && utf8.RuneCountInString(c) <= nextDoseCommand {
			return c
		}
	case lint.RuleUntaggedLive:
		if kindOf(id) != "" {
			return fmt.Sprintf("cerne %s retag %s --facet <f> --component <c>", kindOf(id), id)
		}
	// These three rules have one Fix each, whatever they found.
	case lint.RuleComponentSingleUse, lint.RuleComponentSameRoot, lint.RuleComponentNoteOnly:
		return "cerne tags"
	case lint.RuleNoteUnreachable:
		if f.Fix != "" {
			return noteReachDose(f.Fix)
		}
	case lint.RuleNoteUndelivered:
		if f.Fix != "" {
			return `cerne note gist <id> "<one line>"`
		}
	case lint.RuleCitedCodeChanged:
		// Only notes and decisions cite code (app.CitedCodeFindings).
		if kind := kindOf(id); kind == "note" || kind == "decision" {
			return fmt.Sprintf(`cerne show %s, then cerne %s keep %s (still right) or %s`, id, kind, id, errataCommand(id, `"<what changed>"`))
		}
	case lint.RuleCriterionWithoutTest:
		if strings.HasPrefix(id, "B-") {
			return "mark the test that proves it: // " + id
		}
		if id != "" {
			mark := "mark the test that proves it: // " + id + " crit. <n>"
			if kind, _ := lint.Correction(state, id, "spec"); kind == lint.CorrectByPush {
				mark += fmt.Sprintf(", or edit .docs/current/features/%s-*/spec.md, then cerne push", id)
			}
			return mark
		}
	case lint.RuleMissingGateDoc:
		docs := ".docs/current/features/" + id + "-*/"
		switch state { // the documents each state requires (gateDocFindings)
		case domain.StateApproved:
			return "write " + docs + "spec.md, then cerne push"
		case domain.StateInDevelopment:
			return "write the spec.md or plan.md missing in " + docs + ", then cerne push"
		case domain.StateImplemented, domain.StateDone:
			if _, command := lint.Correction(state, id, "result"); command != "" {
				return command
			}
		}
	case lint.RuleEpicUnplanned:
		return "write .docs/current/features/" + id + "-*/plan.md, then cerne push"
	case lint.RuleEpicBehindChildren, lint.RuleEpicOpenChildren:
		return "cerne next " + id // says who acts and with which command
	case lint.RuleStaleCandidate:
		return fmt.Sprintf(`cerne next %s, or cerne feature reject %s --reason "<why>"`, id, id)
	case lint.RuleParentNotFound, lint.RuleParentTerminal:
		return fmt.Sprintf("cerne feature reparent %s <E-…>, or cerne feature reparent %s --clear", id, id)
	case lint.RuleCapabilityOrphan:
		return "cerne feature capability " + id + " <C-…>"
	case lint.RuleDriftSuspect:
		if c := errataCommand(id, `"<what changed>"`); c != "" {
			return c
		}
	case lint.RuleReferenceGone:
		return "cerne reference check " + id
	case lint.RuleRunStalled:
		return fmt.Sprintf("cerne runbook report %s, then cerne work done %s", id, id)
	case lint.RuleDeadTrigger:
		// 'note when' replaces them all; the Fix repeats the note's own text.
		if kindOf(id) == "note" {
			return fmt.Sprintf("cerne show %s, then cerne note when %s <every trigger, corrected>", id, id)
		}
	}
	if id == "" {
		return "cerne lint"
	}
	// A card's documents are corrected as its state allows (lint.Correction).
	if m := featureDoc.FindStringSubmatch(f.File); m != nil && m[1] == id && state != "" {
		switch kind, command := lint.Correction(state, id, m[2]); kind {
		case lint.CorrectByPush:
			return fmt.Sprintf("edit .docs/current/features/%s-*/%s.md, then cerne push", id, m[2])
		case lint.CorrectByAmend, lint.CorrectByErrata:
			return command
		}
	}
	switch {
	case docID != id:
	case docDir != "errata":
		return editDoc(id)
	case f.Rule == lint.RuleRefToSuperseded || f.Rule == lint.RuleBrokenLink:
		// The marker names what is acknowledged: an id from the rule's Fix, or
		// a placeholder, never the link's own text.
		marker := "ok-broken-link <target>"
		if f.Rule == lint.RuleRefToSuperseded {
			marker = "ok-superseded <id>"
			if m := supersedeOk.FindStringSubmatch(f.Fix); m != nil {
				marker = "ok-superseded " + m[1]
			}
		}
		if c := errataCommand(id, "'<!-- lint:"+marker+" --> <why it is history; what is current>'"); c != "" {
			return c
		}
	}
	return "cerne show " + id
}

// countPerson counts what waits for the person, before cerne next filters its
// queue, so the total matches the Lint screen.
func countPerson(findings []lint.Finding) int {
	n := 0
	for _, f := range findings {
		if lint.Owner(f.Rule) == lint.OwnerPerson && !f.Downgraded {
			n++
		}
	}
	return n
}

// entityTimes dates each finding's entity by its own record: the features
// cerne next already loaded, and one small file for each other entity. A
// record it cannot read leaves the finding undated, never a failed next.
func entityTimes(repoDir string, features []store.Feature, findings []lint.Finding) map[string]time.Time {
	times := map[string]time.Time{}
	for _, f := range features {
		if slices.ContainsFunc(findings, func(x lint.Finding) bool { return doseID(x) == f.ID }) {
			times[f.ID] = f.UpdatedAt
		}
	}
	for _, f := range findings {
		var at time.Time
		id := doseID(f)
		switch prefix, _, _ := strings.Cut(id, "-"); prefix {
		case "N":
			n, _ := store.LoadNote(repoDir, id)
			at = n.UpdatedAt
		case "D":
			d, _ := store.LoadDecision(repoDir, id)
			at = d.UpdatedAt
		case "R":
			r, _ := store.LoadReference(repoDir, id)
			at = r.UpdatedAt
		case "RB":
			rb, _ := store.LoadRunbook(repoDir, id)
			at = rb.UpdatedAt
		case "W":
			w, _ := store.LoadWork(repoDir, id)
			at = w.UpdatedAt
		}
		if !at.IsZero() {
			times[id] = at
		}
	}
	return times
}
