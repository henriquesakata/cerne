package app

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doccheck"
)

// The review rounds of a card's documents (F-0277, F-0785): what the screen
// critics persisted and what an agent recorded of its own critic.

const reviewPrefix = "spec-review-"

// Verdicts of an agent's spec review round.
const (
	ReviewApprove        = "approve"
	ReviewRequestChanges = "request-changes"
)

// Round is one persisted round: At comes from the report's own stamp (nil for
// a stampless legacy file) and SpecChanged flags a round whose stamped sha is
// no longer the current document's, computed here so the UI never hashes.
type Round struct {
	Name        string     `json:"name"`
	At          *time.Time `json:"at"`
	SpecChanged bool       `json:"spec_changed"`
	// PlanChanged: a plan round judges the plan against the spec, so either
	// document moving invalidates it (F-0275). False on a spec round.
	PlanChanged bool `json:"plan_changed"`
	// Verdict is an agent round's (F-0785); a screen round has none.
	Verdict string `json:"verdict,omitempty"`
	stamped bool   // a spec sha was read, so SpecChanged means something
}

var (
	roundAtRe      = regexp.MustCompile(`^Rodada: (\S+)`)
	roundVerdictRe = regexp.MustCompile(` · verdict:(` + ReviewApprove + `|` + ReviewRequestChanges + `)( |$)`)
)

// IsRoundFile tells a persisted round apart from any other artifact sharing
// the dir. Markdown only: a user diagram slugged "roast-…" is not a report.
func IsRoundFile(name string) bool {
	if !strings.HasSuffix(name, ".md") {
		return false
	}
	return name == "roast.md" || strings.HasPrefix(name, "roast-") ||
		strings.HasPrefix(name, "plan-roast-") || strings.HasPrefix(name, reviewPrefix)
}

// SpecRounds lists the spec's rounds, the screen's and the agent's, newest
// first (stampless rounds last).
func SpecRounds(repoDir, id, spec string) ([]Round, error) {
	return collectRounds(repoDir, id, spec, "", "roast-*.md", "roast.md", reviewPrefix+"*.md")
}

// PlanRounds is the plan roast's history, judged against both documents.
func PlanRounds(repoDir, id, spec, plan string) ([]Round, error) {
	return collectRounds(repoDir, id, spec, plan, "plan-roast-*.md")
}

// collectRounds reads the rounds matching the globs. An empty plan means the
// caller judges the spec only.
func collectRounds(repoDir, id, spec, plan string, globs ...string) ([]Round, error) {
	dir := filepath.Join(repoDir, "content", "artifacts", id)
	var names []string
	for _, g := range globs {
		m, err := filepath.Glob(filepath.Join(dir, g))
		if err != nil {
			return nil, err
		}
		names = append(names, m...)
	}
	rounds := []Round{}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			// A single unreadable round (swept by a concurrent pull, a stray
			// directory, permissions) must not break the whole feature page.
			continue
		}
		rounds = append(rounds, readRound(filepath.Base(name), string(data), spec, plan))
	}
	slices.SortStableFunc(rounds, newestRound)
	return rounds, nil
}

// readRound reads the stamp off the header only: a stamp quoted by a finding
// does not count (F-0785). The header ends at the first "## " or "---" line.
func readRound(name, body, spec, plan string) Round {
	r := Round{Name: name}
	stamp := ""
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "## ") || line == "---" {
			break
		}
		if strings.HasPrefix(line, "Rodada: ") {
			stamp = line
			break
		}
	}
	if m := roundAtRe.FindStringSubmatch(stamp); m != nil {
		if at, err := time.Parse(time.RFC3339, m[1]); err == nil {
			r.At = &at
		}
	}
	// An absent fingerprint proves nothing: a legacy or stampless round reads
	// as unchanged rather than permanently stale.
	if got := ParseRoastSHA(stamp, "spec"); got != "" {
		r.stamped, r.SpecChanged = true, got != shortSHA(spec)
	}
	if got := ParseRoastSHA(stamp, "plano"); got != "" && plan != "" {
		r.PlanChanged = got != shortSHA(plan)
	}
	if m := roundVerdictRe.FindStringSubmatch(stamp); m != nil && strings.HasPrefix(name, reviewPrefix) {
		r.Verdict = m[1]
	}
	if strings.Contains(stamp, " · text:earlier") {
		r.stamped, r.SpecChanged = true, true
	}
	return r
}

// newestRound orders by time, newest first, a stampless round last.
func newestRound(a, b Round) int {
	switch {
	case a.At == nil && b.At == nil:
	case a.At == nil:
		return 1
	case b.At == nil:
		return -1
	case !a.At.Equal(*b.At):
		return b.At.Compare(*a.At)
	}
	return strings.Compare(b.Name, a.Name)
}

func shortSHA(doc string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(doc)))[:8] }

// The states of a spec's review.
const (
	ReviewNone    = "none"
	ReviewSame    = "same"
	ReviewChanged = "changed"
	ReviewUnknown = "unknown"
)

// SpecReview is what the approval shows about the review of a spec (F-0785):
// the state, and the latest round's date, verdict and whether it was the
// screen critics'.
type SpecReview struct {
	State   string     `json:"state"`
	At      *time.Time `json:"at,omitempty"`
	Verdict string     `json:"verdict,omitempty"`
	Screen  bool       `json:"screen,omitempty"`
}

// reviewedLevel reports a spec whose level owes a review: standard or advanced.
func reviewedLevel(spec []byte) bool {
	level, _ := doccheck.SpecLevel(spec)
	return level == "padrão" || level == "avançado"
}

// SpecReviewOf is the review state of feature id, or nil when the line does
// not show: the key off, a light spec or one with no level, or an unreadable
// spec.
func SpecReviewOf(repoDir, projDir, id string) *SpecReview {
	if projectGates(projDir).SpecReviewMode() == "off" {
		return nil
	}
	spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil || !reviewedLevel(spec) {
		return nil
	}
	rounds, err := SpecRounds(repoDir, id, string(spec))
	if err != nil {
		return nil
	}
	if len(rounds) == 0 {
		return &SpecReview{State: ReviewNone}
	}
	last := rounds[0]
	s := &SpecReview{State: ReviewSame, At: last.At, Verdict: last.Verdict, Screen: !strings.HasPrefix(last.Name, reviewPrefix)}
	switch {
	case last.SpecChanged:
		s.State = ReviewChanged
	case !last.stamped:
		s.State = ReviewUnknown
	}
	return s
}
