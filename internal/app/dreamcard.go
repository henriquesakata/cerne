package app

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/restmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// cardSource is the id prefix of a delivered card in a pass (F-0698).
const cardSource = "card:"

// isCard reports whether the source is a delivered card: it is in the backend
// already, so it is never shared as a digest.
func (s DreamSession) isCard() bool { return strings.HasPrefix(s.ID, cardSource) }

// AddDreamCards adds to the pass one source "card:<id>" for each feature,
// task or bug delivered (implemented or done, never an epic) whose completion
// or acceptance falls between since and the pass's end: its id, title and
// components, the items of its result's learnings and what the delivery went
// through (PrecedentOf). It reads the backend only (N-0191). A card with
// nothing to say counts in Cards and is left out of the sources (F-0698).
func AddDreamCards(pass *DreamPass, repoDir string, since time.Time) {
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return // fail open: the pass goes on without cards
	}
	events, _ := store.ReadEvents(repoDir)
	parents := map[string]bool{}
	for _, f := range feats {
		parents[f.Parent] = true
	}
	slices.SortFunc(feats, func(a, b store.Feature) int { return strings.Compare(a.ID, b.ID) })
	for _, f := range feats {
		if parents[f.ID] || f.State != domain.StateImplemented && f.State != domain.StateDone || !completedInWindow(events, f.ID, since, pass.Until) {
			continue
		}
		pass.Cards++
		if text := cardText(repoDir, f); text != "" {
			pass.CardsWithText++
			pass.Sessions = append(pass.Sessions, DreamSession{ID: cardSource + f.ID, Text: text})
		}
	}
}

// completedInWindow reports a completion or an acceptance of the card in [since, until].
func completedInWindow(events []domain.Event, id string, since, until time.Time) bool {
	return slices.ContainsFunc(events, func(e domain.Event) bool {
		return e.EntityID == id && !e.At.Before(since) && !e.At.After(until) &&
			(e.Type == "feature.completed" || e.Type == "feature.accepted")
	})
}

// cardText is the digest of a card, "" when it holds no learning item and no
// experience: lines cut at dreamPRMaxLine, at most dreamPRMaxLines, redacted.
func cardText(repoDir string, f store.Feature) string {
	var lines []string
	if raw, err := os.ReadFile(FeatureDocPath(repoDir, f.ID, "result.md")); err == nil {
		for _, it := range restmpl.LearningItems(string(raw)) {
			lines = append(lines, "learning: "+it)
		}
	}
	if p, err := PrecedentOf(repoDir, f.ID); err == nil {
		lines = append(lines, experienceLines(p)...)
	}
	if len(lines) == 0 {
		return ""
	}
	head := fmt.Sprintf("Delivered card %s: %s", f.ID, f.Title)
	if len(f.Components) > 0 {
		head += " [" + strings.Join(f.Components, ", ") + "]"
	}
	var b strings.Builder
	b.WriteString(cutRedacted(head, 0) + "\n")
	for i, l := range lines {
		if i == dreamPRMaxLines {
			fmt.Fprintf(&b, "(%d more line(s) left out)\n", len(lines)-i)
			break
		}
		b.WriteString("- " + cutRedacted(l, 2) + "\n")
	}
	return b.String()
}

// experienceLines is what the delivery went through, from the measures the
// backend holds: nothing is said about one that is not measured.
func experienceLines(p Precedent) []string {
	var out []string
	if p.Rework != nil && p.Rework.Total > 0 {
		out = append(out, "rework: "+p.reworkText())
	}
	for _, ps := range p.Passes {
		for _, d := range []struct {
			what  string
			texts []string
		}{{"critic fixed", ps.Fixed}, {"critic refuted", ps.Refuted}, {"critic limit", ps.Limits}} {
			for _, t := range d.texts {
				out = append(out, d.what+": "+t)
			}
		}
	}
	for _, r := range p.Rounds {
		if r.Outcome == "loss" && r.Judge != "" {
			out = append(out, fmt.Sprintf("gauntlet round %d lost: %s", r.N, r.Judge))
		}
	}
	for _, c := range slices.Sorted(maps.Keys(p.CerneFailures)) {
		out = append(out, fmt.Sprintf("cerne failures, class %s: %d", c, p.CerneFailures[c]))
	}
	return out
}

// cutRedacted is the line on one row, redacted first and cut after, so a secret
// that straddles the cut is masked whole; skip is what the caller prefixes.
func cutRedacted(l string, skip int) string {
	l = RedactSecrets(oneLine(l))
	if r := []rune(l); len(r) > dreamPRMaxLine-skip {
		return string(r[:dreamPRMaxLine-skip]) + "…"
	}
	return l
}
