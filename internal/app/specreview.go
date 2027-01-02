package app

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// The review rounds of a card's documents (F-0277, F-0785): what the screen
// critics persisted and what an agent recorded of its own critic.

const reviewPrefix = "spec-review-"

const eventSpecReviewed = "feature.spec_reviewed"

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
	// Verdict is an agent round's (F-0785); a screen round has none.
	Verdict string `json:"verdict,omitempty"`
	stamped bool   // a spec sha was read, so SpecChanged means something
	// The answers of an approving round (F-0831), empty when it gave none.
	reversible, structural, why string
}

var (
	roundHeadingRe = regexp.MustCompile(`^.*\([A-Z]-\d+\)$`)
	roundAtRe      = regexp.MustCompile(`^Rodada: (\S+)`)
	roundVerdictRe = regexp.MustCompile(` · verdict:(` + ReviewApprove + `|` + ReviewRequestChanges + `)( |$)`)
	roundImpactRe  = regexp.MustCompile(` · (reversible|structural):(` + impactYes + `|` + impactNo + `)`)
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
	return collectRounds(repoDir, id, spec, "roast-*.md", "roast.md", reviewPrefix+"*.md")
}

// collectRounds reads the rounds matching the globs.
func collectRounds(repoDir, id, spec string, globs ...string) ([]Round, error) {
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
		rounds = append(rounds, readRound(filepath.Base(name), string(data), spec))
	}
	slices.SortStableFunc(rounds, newestRound)
	return rounds, nil
}

// readRound reads the stamp off the header only: a stamp quoted by a finding
// does not count (F-0785). A spec review round, which carries a verdict, is
// read only in the place cerne writes it.
func readRound(name, body, spec string) Round {
	r := Round{Name: name}
	stamp := headerStamp(body)
	if strings.HasPrefix(name, reviewPrefix) {
		stamp = stampLine(body)
	}
	// The reason is the critic's own text: nothing after it is read.
	stamp, why, _ := strings.Cut(stamp, " · why:")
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
	if m := roundVerdictRe.FindStringSubmatch(stamp); m != nil && strings.HasPrefix(name, reviewPrefix) {
		r.Verdict, r.why = m[1], why
		for _, a := range roundImpactRe.FindAllStringSubmatch(stamp, -1) {
			if a[1] == "reversible" {
				r.reversible = a[2]
			} else {
				r.structural = a[2]
			}
		}
	}
	if strings.Contains(stamp, " · text:earlier") {
		r.stamped, r.SpecChanged = true, true
	}
	return r
}

// headerStamp is the first stamp before the first section or separator.
func headerStamp(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "## ") || line == "---" {
			break
		}
		if strings.HasPrefix(line, "Rodada: ") {
			return line
		}
	}
	return ""
}

// stampLine is the header's stamp, read only where cerne writes it: after one
// heading line that ends in the card id, a blank line, the preamble and a blank
// line. A heading that runs over lines leaves that same shape further down, so
// a file with a verdict stamp in that shape twice has none that can be told
// apart.
func stampLine(body string) string {
	lines := strings.Split(strings.ReplaceAll(body, "\r", ""), "\n")
	at := func(i int) bool {
		return i+4 < len(lines) && roundHeadingRe.MatchString(lines[i]) && lines[i+1] == "" &&
			lines[i+2] != "" && lines[i+3] == "" && strings.HasPrefix(lines[i+4], "Rodada: ")
	}
	if !strings.HasPrefix(body, "# ") || !at(0) {
		return ""
	}
	for i := 1; i < len(lines); i++ {
		if at(i) && roundVerdictRe.MatchString(lines[i+4]) {
			return ""
		}
	}
	return lines[4]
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
// not show: the key off, an unreadable spec, or — unless gates.approve is
// review, where every level owes a round (F-0810) — a light spec or one with
// no level.
func SpecReviewOf(repoDir, projDir, id string) *SpecReview {
	gates := projectGates(projDir)
	if gates.SpecReviewMode() == "off" {
		return nil
	}
	spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil || !reviewedLevel(spec) && (gates.ApproveGate() != project.GateReview || !reviewKind(id)) {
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

// ErrSpecReview is the sentinel of a refused review record: nothing is written.
var ErrSpecReview = errors.New("spec review refused")

// ShortSpecSHA is the fingerprint a round stamps for a document.
func ShortSpecSHA(doc string) string { return shortSHA(doc) }

// SpecReviewRound is what an agent brings back from its critic.
type SpecReviewRound struct {
	Verdict, Findings string
	// The critic's answers to approval by impact (F-0831): yes or no, and why
	// when they leave the approval to a person.
	Reversible, Structural, Why string
	// Earlier: the critic read a text that is no longer the spec's.
	Earlier bool
}

// SpecReviewResult is what a recorded round did: its file, and either the
// approval it gave or what still misses for one.
type SpecReviewResult struct {
	File     string
	Approved bool
	Missing  []ApproveImpediment
	Cascade  []string
}

// RecordSpecReview writes round as a file of the card and its event, in one
// backend commit, and approves the card in that commit when the conditions of
// the review hold (F-0810). It reads the tip of origin, so the fingerprint is
// the backend's text, not a clone trailing it.
func RecordSpecReview(repoDir, projDir, id string, round SpecReviewRound) (SpecReviewResult, error) {
	if round.Verdict != ReviewApprove && round.Verdict != ReviewRequestChanges {
		return SpecReviewResult{}, fmt.Errorf("%w: --verdict takes one of approve, request-changes; got %q", ErrSpecReview, round.Verdict)
	}
	if strings.TrimSpace(round.Findings) == "" {
		return SpecReviewResult{}, fmt.Errorf("%w: the findings are empty — pass them with --file or on stdin", ErrSpecReview)
	}
	if err := checkImpact(projDir, domain.CanonicalID(id), &round, AgentEnv()); err != nil {
		return SpecReviewResult{}, err
	}
	var res SpecReviewResult
	err := retryConflict(func() (err error) {
		res, err = reviewOnce(repoDir, projDir, id, round)
		return err
	})
	return res, err
}

func reviewOnce(repoDir, projDir, id string, round SpecReviewRound) (SpecReviewResult, error) {
	if round.Verdict == ReviewApprove && projectGates(projDir).ApproveGate() == project.GateReview {
		var name string
		out, err := approveByReview(repoDir, projDir, id, func(*store.Feature) (err error) {
			_, name, err = writeRound(repoDir, id, round)
			return err
		})
		// A card the transition does not find is the record path's refusal.
		if !errors.Is(err, errReviewHeld) && cardExists(repoDir, id) {
			return SpecReviewResult{File: name, Approved: err == nil, Cascade: out.Cascade}, err
		}
	}
	return recordReview(repoDir, projDir, id, round)
}

// recordReview writes a round that approves nothing. It saves a card an
// approve may move too: events union-merge, so without it an approval in
// flight on another machine would not see a request for changes.
func recordReview(repoDir, projDir, id string, round SpecReviewRound) (SpecReviewResult, error) {
	var res SpecReviewResult
	err := mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
		f, name, err := writeRound(repoDir, id, round)
		if err != nil {
			return "", err
		}
		res.File = name
		if f.State == domain.StateCandidate || f.State == domain.StateApproved {
			f.UpdatedAt = time.Now().UTC()
			if err := store.SaveFeature(repoDir, f); err != nil {
				return "", err
			}
		}
		if round.Verdict == ReviewApprove {
			res.Missing, err = stillMissing(repoDir, projDir, f)
		}
		return fmt.Sprintf("cerne: spec review %s: %s", id, round.Verdict), err
	})
	return res, err
}

// writeRound writes the round of card id into the clone.
func writeRound(repoDir, id string, round SpecReviewRound) (store.Feature, string, error) {
	f, spec, err := reviewable(repoDir, id)
	if err != nil {
		return f, "", err
	}
	name, err := writeSpecReview(repoDir, f, spec, round)
	return f, name, err
}

// reviewable is the card and spec of id, or why it takes no review.
func reviewable(repoDir, id string) (store.Feature, []byte, error) {
	f, err := store.LoadFeature(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		return f, nil, fmt.Errorf("%w: %s not found in backend", ErrSpecReview, id)
	}
	if err != nil {
		return f, nil, err
	}
	switch f.State {
	case domain.StateDone, domain.StateRejected, domain.StateSuperseded:
		return f, nil, fmt.Errorf("%w: %s is %s, and a closed card takes no review", ErrSpecReview, id, f.State)
	}
	docs, err := FeatureDocSet(repoDir, "", id)
	if err != nil {
		return f, nil, err
	}
	if domain.CheckGate(id, domain.ActionApprove, docs) != nil {
		return f, nil, fmt.Errorf("%w: the spec of %s is missing or still the template stub", ErrSpecReview, id)
	}
	spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	return f, spec, err
}

// stampImpact adds the critic's answers to the stamp line and the event, the
// reason last.
func stampImpact(stamp string, payload map[string]string, round SpecReviewRound) string {
	for _, a := range [][2]string{{"reversible", round.Reversible}, {"structural", round.Structural}, {"why", round.Why}} {
		if a[1] != "" {
			stamp, payload[a[0]] = stamp+" · "+a[0]+":"+a[1], a[1]
		}
	}
	return stamp
}

// writeSpecReview writes the round's file — a header with the stamp line, then
// the findings as they came — and the event that names it, into the clone.
func writeSpecReview(repoDir string, f store.Feature, spec []byte, round SpecReviewRound) (string, error) {
	now := time.Now().UTC()
	name := reviewPrefix + now.Format("20060102T150405.000000000Z") + ".md"
	sha := shortSHA(string(spec))
	stamp := fmt.Sprintf("Rodada: %s · spec sha256:%s · verdict:%s", now.Format(time.RFC3339), sha, round.Verdict)
	payload := map[string]string{"verdict": round.Verdict, "sha": sha, "file": name}
	if level, ok := doccheck.SpecLevel(spec); ok {
		payload["level"] = level
	}
	if round.Earlier {
		stamp, payload["text"] = stamp+" · text:earlier", "earlier"
	}
	stamp = stampImpact(stamp, payload, round)
	lang := store.DocsLanguage(repoDir)
	body := fmt.Sprintf("# %s: %s (%s)\n\n%s\n\n%s\n\n---\n\n%s", doclang.SpecReviewTitle(lang), oneLine(f.Title), f.ID, doclang.SpecReviewPreamble(lang), stamp, round.Findings)
	dir := filepath.Join(repoDir, "content", "artifacts", f.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		return "", err
	}
	return name, store.AppendEvent(repoDir, domain.NewEvent(f.ID, eventSpecReviewed, payload, EventActor()))
}
