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
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
)

// The DEBTS block of cerne next (F-0726): a few of the agent's findings, the
// rest in one line. With the header and that line it stays under 1,200
// characters: nextDoses lines of at most nextDoseLine each.
const (
	nextDoses       = 3
	nextDoseLine    = 330
	nextDoseCommand = 160
)

// quotedCommand is the command a Detail names, when the rule has no Fix.
var quotedCommand = regexp.MustCompile(`'(cerne [^']+)'`)

// printNextDoses prints up to nextDoses of the agent's findings, blocking
// first, then the file changed last, and one line with both totals. person is
// how many findings wait for the person; changed dates the findings' files.
func printNextDoses(out io.Writer, findings []lint.Finding, person int, changed map[string]time.Time) {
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
		return cmp.Compare(changed[b.File].Unix(), changed[a.File].Unix())
	})
	for _, f := range mine[:min(len(mine), nextDoses)] {
		fmt.Fprintln(out, doseLine(f))
	}
	if len(mine) > nextDoses || person > 0 {
		fmt.Fprintf(out, "  %d yours, %d for the person to decide (the Lint screen of cerne ui) — all: cerne lint\n", len(mine), person)
	}
	fmt.Fprintln(out)
}

// doseLine is one finding on one line: the Detail is cut to fit, the command
// never is.
func doseLine(f lint.Finding) string {
	command := f.Fix
	if command == "" {
		if m := quotedCommand.FindStringSubmatch(f.Detail); m != nil {
			command = m[1]
		}
	}
	if command == "" || utf8.RuneCountInString(command) > nextDoseCommand {
		command = "cerne lint"
		if domain.IsFeatureID(f.Entity) {
			command += " --feature " + f.Entity
		}
	}
	head := "  " + strings.ToUpper(f.Rule) + " " + findingPos(f)
	tail := " → " + command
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

// recentCommits bounds the history read to date the findings' files.
const recentCommits = 2000

// findingTimes dates the files of the findings from the backend's recent
// history. ponytail: a file unchanged for longer, or a failed read, means no
// order by date, never a failed next.
func findingTimes(repoDir string, findings []lint.Finding) map[string]time.Time {
	paths := make([]string, 0, len(findings))
	for _, f := range findings {
		if f.File != "" {
			paths = append(paths, f.File)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	times, _ := gitback.RecentCommitTimes(repoDir, paths, recentCommits)
	return times
}
