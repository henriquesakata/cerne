package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// The size of the project block (F-0749): the session-start text of an agent
// has a limit of its own, and the rules and the live work share it.
const (
	projectBlockLines = 40
	projectBlockRunes = 4000
	// directionTitleRunes caps the one part of the direction's head that has no
	// limit of its own (B-0190).
	directionTitleRunes = 100
)

// refuseSecondDirection keeps one direction in force (F-0749): d may carry the
// component only while no other active decision does.
func refuseSecondDirection(repoDir string, d store.Decision) error {
	if d.State != domain.DecisionActive || !d.IsDirection() {
		return nil
	}
	all, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return err
	}
	for _, o := range all {
		if o.ID != d.ID && o.IsDirection() && o.State == domain.DecisionActive {
			return fmt.Errorf("%s (%s) is already the direction of the project, and there is only one: register the new text without the %q component, then run 'cerne decision supersede %s --by <new id> --reason \"…\"', which makes it the direction", o.ID, o.Title, store.DirectionComponent, o.ID)
		}
	}
	return nil
}

// refuseDirectionRename keeps a rename of a component from making a second
// direction, or from leaving the project without the one it has.
func refuseDirectionRename(decisions []store.Decision, from, to string) error {
	var after []string
	for _, d := range decisions {
		if d.State != domain.DecisionActive {
			continue
		}
		if d.IsDirection() && from == store.DirectionComponent {
			return fmt.Errorf("the component %q marks %s as the direction of the project: renaming it would leave the project without one — to change the direction, 'cerne decision supersede %s --by <new id> --reason \"…\"'", from, d.ID, d.ID)
		}
		if d.IsDirection() || to == store.DirectionComponent && slices.Contains(d.Components, from) {
			after = append(after, d.ID)
		}
	}
	if to == store.DirectionComponent && len(after) > 1 {
		return fmt.Errorf("the component %q marks the direction of the project, and there is only one: this rename would make it %s", to, strings.Join(after, ", "))
	}
	return nil
}

// setDecisionComponents tags d; one that becomes the direction starts as a
// draft, since whoever confirmed it before did not confirm it as that.
func setDecisionComponents(d *store.Decision, components []string) {
	was := d.IsDirection()
	d.Components = components
	if d.IsDirection() && !was {
		d.ReviewedAt, d.Review = nil, nil
	}
}

// ProjectBlock is what every session starts knowing of the project (F-0749):
// its direction, the decisions in force, the rules that hold in every card and
// how much was abandoned, each with the command that lists it. It reads the
// local clone only, once, and renders "" when there is nothing to say or
// anything fails. room is how many characters the text around it leaves: the
// lists give way to it, the direction does not, so the render of no room is the
// least the block takes (B-0190). save lets it keep the marks of the code it
// read (CoveredNotes).
func ProjectBlock(cacheDir, repoDir, projDir string, save bool) func(room int) string {
	none := func(int) string { return "" }
	decisions, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return none
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return none
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return none
	}
	slices.SortStableFunc(decisions, func(a, b store.Decision) int { // newest first
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), strings.Compare(b.ID, a.ID))
	})

	var direction string
	var inForce, rules, gone []string
	past := 0
	for _, d := range decisions {
		switch {
		case d.State != domain.DecisionActive:
			past++
		case d.IsDirection() && direction == "":
			direction = directionText(repoDir, d)
		default:
			inForce = append(inForce, "- "+d.ID+" "+oneLine(d.Title))
		}
	}
	var always []string
	for _, n := range notes {
		if holdsAlways(n) {
			always = append(always, n.ID)
		}
	}
	covered := map[string]bool{}
	if len(always) > 0 {
		covered = CoveredNotes(cacheDir, repoDir, projDir, always, save)
	}
	for _, n := range notes {
		if holdsAlways(n) && (noteTable{covered: covered}).decide(n, wayBlock, false).arrives {
			rules = append(rules, "- "+n.ID+" "+oneLine(cmp.Or(n.Gist, n.Title)))
		}
	}
	rejected := 0
	for _, f := range features {
		if f.State == domain.StateRejected {
			rejected++
		}
	}
	if rejected > 0 {
		gone = append(gone, countOf(rejected, "rejected feature", "rejected features")+" (cerne feature list --state rejected)")
	}
	if past > 0 {
		gone = append(gone, countOf(past, "decision", "decisions")+" no longer in force (cerne decision list --all)")
	}
	if direction == "" && len(inForce)+len(rules)+len(gone) == 0 {
		return none
	}

	head := "THE PROJECT — follow it; when a request goes against it, say so before you act. Details: cerne show <id>\n" + direction
	tail := ""
	if len(gone) > 0 {
		tail = "ABANDONED — look before you propose it again: " + strings.Join(gone, " · ") + "\n"
	}
	return func(room int) string { return fitBlock(head, inForce, rules, tail, room) }
}

// fitBlock is the project block in room characters: head and tail whole, the two
// lists in what they leave.
func fitBlock(head string, inForce, rules []string, tail string, room int) string {
	left := func(s ...string) (lines, runes int) {
		all := head + strings.Join(s, "") + tail
		return projectBlockLines - strings.Count(all, "\n"), min(room, projectBlockRunes) - utf8.RuneCountInString(all)
	}
	// The rules hold up to half of the room, and what the decisions leave.
	fitRules := func(lines, runes int) string {
		return listed("GENERAL RULES", "general rules", "cerne note list --when always", rules, lines, runes)
	}
	lines, runes := left()
	lines, runes = left(fitRules(lines/2, runes/2))
	list := listed("DECISIONS IN FORCE", "decisions in force", "cerne decision list", inForce, lines, runes)
	return head + list + fitRules(left(list)) + tail
}

// listed is one list of the block within lines and runes: whole, cut with what
// was left out and the command, or, with no room for an item, its count alone.
func listed(title, noun, command string, items []string, lines, runes int) string {
	if len(items) == 0 {
		return ""
	}
	for n := len(items); n > 0; n-- {
		s := fmt.Sprintf("%s (%d)\n%s\n", title, len(items), strings.Join(items[:n], "\n"))
		if n < len(items) {
			s += fmt.Sprintf("… and %d more: %s\n", len(items)-n, command)
		}
		if strings.Count(s, "\n") <= lines && utf8.RuneCountInString(s) <= runes {
			return s
		}
	}
	return fmt.Sprintf("%d %s: %s\n", len(items), noun, command)
}

// directionText is what decision d decides, without its blank lines, under a
// line that says whether a person confirmed it.
func directionText(repoDir string, d store.Decision) string {
	checked := "DRAFT: no person has confirmed it yet"
	if at := d.ConfirmedAt(); !at.IsZero() {
		checked = "confirmed by a person on " + at.Format(time.DateOnly)
		if d.Review != nil {
			if h, err := store.ReviewContentHash(repoDir, "decision", d.ID); err == nil && h != d.Review.ContentHash {
				checked += "; the text changed after that"
			}
		}
	}
	title := []rune(oneLine(d.Title))
	if len(title) > directionTitleRunes {
		title = append(title[:directionTitleRunes-1], '…')
	}
	out := "DIRECTION — " + d.ID + " " + string(title) + " (" + checked + ")\n"
	text := lint.DirectionText(repoDir, d.ID)
	if text == "" {
		return out + "Its Decision section is empty: cerne show " + d.ID + "\n"
	}
	return out + text
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
