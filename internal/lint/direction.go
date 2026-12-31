package lint

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/store"
)

// RuleDirectionBehind: a decision came into force after a person last
// confirmed the direction of the project, or two directions are in force at
// once, which only two machines at the same time can write (F-0749).
const RuleDirectionBehind = "direction-behind"

// RuleDirectionTooLong: the direction is longer than directionRunes. The
// session start never cuts it, so past that the whole text may pass the limit
// and reach the agent as its first 2 KB (B-0190).
const RuleDirectionTooLong = "direction-too-long"

// directionRunes is what the guide asks the direction to stay under, and the
// longest one a test proves to fit beside the fixed rules of a plain project's
// session start.
const directionRunes = 2000

// DirectionTooLong asks to shorten a direction that may not fit this project's
// session start (B-0190). linked is the name of its linked base, "" without
// one: what that line and the module list add to the rules comes out of the
// 2,000 characters.
func DirectionTooLong(repoDir, linked string) []Finding {
	decisions, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return nil
	}
	p, _ := store.LoadProject(repoDir) // unreadable: no module to count
	plain := hooks.SessionRules(true, "", false)
	room := directionRunes - utf8.RuneCountInString(hooks.WithModules(plain, p.Modules)) + utf8.RuneCountInString(plain)
	if linked != "" {
		room -= utf8.RuneCountInString(hooks.LinkedBaseRule(linked))
	}
	var out []Finding
	for _, d := range decisions {
		if d.State != domain.DecisionActive || !d.IsDirection() {
			continue
		}
		if n := utf8.RuneCountInString(strings.TrimSuffix(DirectionText(repoDir, d.ID), "\n")); n > room {
			out = append(out, Finding{Rule: RuleDirectionTooLong, Entity: d.ID, Detail: fmt.Sprintf(
				"%s, the direction of the project, has %d characters and every session start carries it whole: past %d in this project (2,000 less what its module list and linked base add to the rules) the start may pass the size the agent reads — shorten it: register the shorter text without the %q component and run 'cerne decision supersede %s --by <new id> --reason \"…\"'", d.ID, n, room, store.DirectionComponent, d.ID)})
		}
	}
	return out
}

// DirectionText is the direction as a session start prints it: the Decision
// section of decision id and its errata, which may correct it, without comments
// and blank lines, each line ended. "" when it cannot be read or says nothing.
func DirectionText(repoDir, id string) string {
	doc, err := os.ReadFile(filepath.Join(repoDir, "content", "decisions", id+".md"))
	if err != nil {
		return ""
	}
	text, _ := DecisionSection(string(doc))
	if errata, _ := store.LoadErrata(repoDir, id); text != "" && errata != "" {
		lines := strings.Split(strings.ReplaceAll(errata, "\r\n", "\n"), "\n")
		if _, rest, opens, closed := doccheck.LeadingBlock(lines); opens && closed {
			lines = rest
		}
		text += "\n" + strings.Join(lines, "\n")
	}
	var out strings.Builder
	for l := range strings.Lines(strings.TrimSpace(htmlComment.ReplaceAllString(text, ""))) {
		if strings.TrimSpace(l) != "" {
			out.WriteString(strings.TrimRight(l, " \r\n") + "\n")
		}
	}
	return out.String()
}

// DecisionSection is what doc says under its Decision heading, in either
// language and outside code blocks; found is false when it has none.
func DecisionSection(doc string) (text string, found bool) {
	var out []string
	in := false
	var fence doccheck.Fence
	for _, l := range strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n") {
		fenced := fence.Line(l) // a "# " in a code block is not a heading
		if h, ok := strings.CutPrefix(l, "## "); !fenced && (ok || strings.HasPrefix(l, "# ")) {
			in = slices.ContainsFunc([]doclang.Lang{doclang.PT, doclang.EN}, func(lang doclang.Lang) bool {
				return strings.TrimSpace(h) == doclang.Section(doclang.Decision, "Decision", lang)
			})
			found = found || in
			continue
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n")), found
}

func directionFindings(decisions []store.Decision) []Finding {
	var current []store.Decision
	for _, d := range decisions {
		if d.State == domain.DecisionActive && d.IsDirection() {
			current = append(current, d)
		}
	}
	var out []Finding
	for i, d := range current {
		if i > 0 {
			out = append(out, Finding{Rule: RuleDirectionBehind, Entity: d.ID, Detail: fmt.Sprintf(
				"%s and %s are both the direction of the project, and there is only one — supersede the one that no longer holds: 'cerne decision supersede <old id> --by <the other> --reason \"…\"'", current[0].ID, d.ID)})
		}
		at := d.ConfirmedAt()
		if at.IsZero() { // a draft: the session start says so
			continue
		}
		var newer []string
		for _, o := range decisions {
			if o.State == domain.DecisionActive && !o.IsDirection() && o.CreatedAt.After(at) {
				newer = append(newer, o.ID)
			}
		}
		if len(newer) > 0 {
			keep := "cerne decision keep " + d.ID
			out = append(out, Finding{Rule: RuleDirectionBehind, Entity: d.ID, Fix: keep, Detail: fmt.Sprintf(
				"%s, the direction of the project, was last confirmed on %s, before %s — read it again: if it still holds, a person confirms it with '%s'; if not, write a new one and supersede it", d.ID, at.Format(time.DateOnly), strings.Join(newer, ", "), keep)})
		}
	}
	return out
}
