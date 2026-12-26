package app

import (
	"fmt"
	"maps"
	"os"
	"regexp"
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
// nothing to say counts in Cards and is left out of the sources (F-0698). The
// cards go newest first, each dated by its last completion or acceptance in
// the window, and the pass keeps the components the project uses (crit. 10).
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
	var cards []DreamSession
	for _, f := range feats {
		at := completedInWindow(events, f.ID, since, pass.Until)
		if parents[f.ID] || f.State != domain.StateImplemented && f.State != domain.StateDone || at.IsZero() {
			continue
		}
		pass.Cards++
		if text := cardText(repoDir, f); text != "" {
			pass.CardsWithText++
			cards = append(cards, DreamSession{ID: cardSource + f.ID, Text: text, Date: at})
		}
	}
	slices.SortStableFunc(cards, func(a, b DreamSession) int {
		if c := b.Date.Compare(a.Date); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	pass.Sessions = append(pass.Sessions, cards...)
	if use, err := ComponentUsage(repoDir); err == nil {
		pass.Components = slices.Sorted(maps.Keys(use))
	}
}

// completedInWindow is the last completion or acceptance of the card in
// [since, until]; zero when there is none.
func completedInWindow(events []domain.Event, id string, since, until time.Time) time.Time {
	var at time.Time
	for _, e := range events {
		if e.EntityID == id && !e.At.Before(since) && !e.At.After(until) &&
			(e.Type == "feature.completed" || e.Type == "feature.accepted") && e.At.After(at) {
			at = e.At
		}
	}
	return at
}

// dreamCodeTerm is a term in backticks in a card's line; dreamBareWord is one
// lowercase word, a state or a branch name (`done`, `main`), never a lesson.
var (
	dreamCodeTerm = regexp.MustCompile("`([^`\n]{2,80})`")
	dreamBareWord = regexp.MustCompile(`^[a-z]+$`)
)

// dreamRecentDays and dreamMaxTerms shape the list of repeated terms (crit. 10).
const (
	dreamRecentDays = 30
	dreamMaxTerms   = 30
)

// recurringTerm is a term in backticks that several delivered cards cite: the
// cards newest first and how many of them fall in the last dreamRecentDays.
type recurringTerm struct {
	Term   string
	Cards  []string
	Recent int
}

// dreamRecurrence is what repeats across the delivered cards of a pass
// (F-0698 crit. 10): the terms in backticks that at least dreamMinSessions
// cards cite and no more than a tenth of the cards with text (never under
// dreamMinSessions), since a term in almost every card says nothing; a bare
// lowercase word is left out for the same reason. The terms
// with the most recent cards come first, then the most cards. sessions are in
// the pass's order (cards newest first); a session or a PR never counts.
func dreamRecurrence(sessions []DreamSession, until time.Time) []recurringTerm {
	byTerm := map[string]*recurringTerm{}
	n := 0
	for _, s := range sessions {
		if !s.isCard() {
			continue
		}
		n++
		id := strings.TrimPrefix(s.ID, cardSource)
		seen := map[string]bool{}
		_, body, _ := strings.Cut(s.Text, "\n") // the head line holds the title, not the lesson
		for _, m := range dreamCodeTerm.FindAllStringSubmatch(body, -1) {
			t := strings.TrimSpace(m[1])
			if t == "" || seen[t] || dreamBareWord.MatchString(t) {
				continue
			}
			seen[t] = true
			r := byTerm[t]
			if r == nil {
				r = &recurringTerm{Term: t}
				byTerm[t] = r
			}
			r.Cards = append(r.Cards, id)
			if !s.Date.IsZero() && until.Sub(s.Date) <= dreamRecentDays*24*time.Hour {
				r.Recent++
			}
		}
	}
	ceiling := max(dreamMinSessions, n/10)
	var out []recurringTerm
	for _, r := range byTerm {
		if len(r.Cards) >= dreamMinSessions && len(r.Cards) <= ceiling {
			out = append(out, *r)
		}
	}
	slices.SortFunc(out, func(a, b recurringTerm) int {
		if a.Recent != b.Recent {
			return b.Recent - a.Recent
		}
		if len(a.Cards) != len(b.Cards) {
			return len(b.Cards) - len(a.Cards)
		}
		return strings.Compare(a.Term, b.Term)
	})
	if len(out) > dreamMaxTerms {
		out = out[:dreamMaxTerms]
	}
	return out
}

// cardText is the digest of a card, "" when it holds no learning item and no
// experience: lines cut at dreamPRMaxLine, at most dreamPRMaxLines, redacted.
func cardText(repoDir string, f store.Feature) string {
	p, err := PrecedentOf(repoDir, f.ID)
	return cardDigest(repoDir, f, p, err)
}

// cardDigest is cardText from an experience already read, or what kept it from
// being.
func cardDigest(repoDir string, f store.Feature, p Precedent, unread error) string {
	var lines []string
	if raw, err := os.ReadFile(FeatureDocPath(repoDir, f.ID, "result.md")); err == nil {
		for _, it := range restmpl.LearningItems(string(raw)) {
			lines = append(lines, "learning: "+it)
		}
	}
	if unread == nil {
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
