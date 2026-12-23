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
		return cmp.Compare(changed[b.Entity].Unix(), changed[a.Entity].Unix())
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
	head := "  " + strings.ToUpper(f.Rule) + " " + findingPos(f)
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
	entityID   = regexp.MustCompile(`^[A-Z]{1,2}-\d+$`)
	featureDoc = regexp.MustCompile(`^content/features/([A-Z]-\d+)/(spec|plan|result)\.md$`)
)

// doseCommand is what solves f, built from the rule and ids only. A title or a
// document's text never reaches it, and it is never a person's act (approve,
// accept, retire, deciding): Detail is not read, and a Fix is taken only from
// the rules whose Fix is an agent's command that runs as printed.
func doseCommand(f lint.Finding, state domain.FeatureState) string {
	id := f.Entity
	if !entityID.MatchString(id) {
		id = ""
	}
	switch {
	case f.Rule == lint.RuleStaleWork && id != "":
		return "cerne work done " + id
	case (f.Rule == lint.RuleWorkOutlivedFeature && strings.HasPrefix(f.Fix, "cerne work done "+id+" ") ||
		f.Rule == lint.RuleErrataPending && f.Fix == "cerne runbook merge "+id) &&
		utf8.RuneCountInString(f.Fix) <= nextDoseCommand:
		return f.Fix
	// An instruction file is edited where it is.
	case (f.Rule == lint.RuleInstructionBrokenPath || f.Rule == lint.RuleInstructionFileLagging) && f.File != "":
		return "edit " + f.File
	}
	// An open card's documents are edited in .docs/ and pushed; past that the
	// document does not come back there (lint.Correction).
	if m := featureDoc.FindStringSubmatch(f.File); m != nil && m[1] == id {
		if kind, _ := lint.Correction(state, id, m[2]); kind == lint.CorrectByPush {
			return fmt.Sprintf("edit .docs/current/features/%s-*/%s.md, then cerne push", id, m[2])
		}
	}
	if id != "" {
		return "cerne show " + id
	}
	return "cerne lint"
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
		if slices.ContainsFunc(findings, func(x lint.Finding) bool { return x.Entity == f.ID }) {
			times[f.ID] = f.UpdatedAt
		}
	}
	for _, f := range findings {
		var at time.Time
		switch prefix, _, _ := strings.Cut(f.Entity, "-"); prefix {
		case "N":
			n, _ := store.LoadNote(repoDir, f.Entity)
			at = n.UpdatedAt
		case "D":
			d, _ := store.LoadDecision(repoDir, f.Entity)
			at = d.UpdatedAt
		case "R":
			r, _ := store.LoadReference(repoDir, f.Entity)
			at = r.UpdatedAt
		case "RB":
			rb, _ := store.LoadRunbook(repoDir, f.Entity)
			at = rb.UpdatedAt
		case "W":
			w, _ := store.LoadWork(repoDir, f.Entity)
			at = w.UpdatedAt
		}
		if !at.IsZero() {
			times[f.Entity] = at
		}
	}
	return times
}
