package lint

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// resultEvidenceSince is the rule's adoption cutoff (F-0272): only features
// completed after it are checked — earlier results were written before the
// evidence convention existed and flagging them would be pure retroactive noise.
var resultEvidenceSince = time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)

// criteriaSection is the canonical spec heading whose numbered items are the
// acceptance contract this rule enforces. Pinned by test against
// spectmpl.Sections so a template rename cannot silently detach the rule.
const criteriaSection = "Objetivo e critérios de aceitação"

// maxCriteriaRange caps how wide a cited "critérios N-M" range may expand.
const maxCriteriaRange = 100

var (
	// Top-of-line only: indented numbered lines are sub-items of a criterion,
	// not criteria themselves.
	numberedItemRe = regexp.MustCompile(`^(\d+)[.)]\s`)
)

// criterionLine is one line of the acceptance-criteria section: N is its
// 1-based line in the spec file, Text the line as written.
type criterionLine struct {
	N    int
	Text string
}

// criteriaLines returns the lines of the acceptance-criteria section of a
// spec, heading excluded — the one cut of "where the criteria are" shared by
// result-missing-evidence and spec-cli-literal-pt (F-0353).
func criteriaLines(spec []byte) []criterionLine {
	var out []criterionLine
	inSection := false
	for i, line := range strings.Split(string(spec), "\n") {
		if h, ok := strings.CutPrefix(strings.TrimSpace(line), "## "); ok {
			inSection = doclang.IsCriteriaSection(h)
			continue
		}
		if inSection {
			out = append(out, criterionLine{i + 1, line})
		}
	}
	return out
}

// specCriteria returns the numbers of the numbered list items inside the
// acceptance-criteria section of a spec, in order. No section or no numbered
// items means no contract to enforce (F-0272, criterion 4).
func specCriteria(spec []byte) []int {
	var out []int
	seen := map[int]bool{}
	for _, l := range criteriaLines(spec) {
		if m := numberedItemRe.FindStringSubmatch(l.Text); m != nil {
			n, err := strconv.Atoi(m[1])
			if err == nil && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}

// resultMentions returns the criterion numbers a result.md explicitly cites via
// "critério N" (single, range "N-M"/"N a M", or list "N, M e K").
func resultMentions(result []byte) map[int]bool {
	out := map[int]bool{}
	for _, c := range doclang.Citations(string(result)) {
		if len(c.Numbers) == 0 {
			continue
		}
		if !c.Plural {
			// singular vouches for exactly one criterion — the first number;
			// whatever follows ("2 a 3 horas") is prose, not a range
			out[c.Numbers[0]] = true
			continue
		}
		for _, r := range c.Ranges {
			if r[1]-r[0] > maxCriteriaRange { // prose like "critérios 1 a 999999" must not flood the map
				continue
			}
			for n := r[0]; n <= r[1]; n++ {
				out[n] = true
			}
		}
		for _, n := range c.Numbers {
			out[n] = true
		}
	}
	return out
}

// lastCompletions indexes the latest complete event of each feature, built once
// per rule instead of scanning the log for every card (F-0777).
func lastCompletions(events []domain.Event) map[string]time.Time {
	last := map[string]time.Time{}
	for _, e := range events {
		if e.Type == "feature.completed" && e.At.After(last[e.EntityID]) {
			last[e.EntityID] = e.At
		}
	}
	return last
}

// completedAfter reports whether the feature's latest complete event lands
// after the adoption cutoff. No complete event on record means legacy history
// (imported or pre-event-log) — grandfathered.
func completedAfter(last map[string]time.Time, id string, since time.Time) bool {
	at := last[id]
	return !at.IsZero() && at.After(since)
}

// resultEvidenceFindings flags implemented/done features (completed after the
// cutoff) whose result.md does not cite every numbered acceptance criterion of
// the spec (F-0272). Reads the canonical backend content/ tree — implemented
// prose is history and never materialized under .docs/.
func resultEvidenceFindings(pass *Pass, repoDir string, features []store.Feature, events []domain.Event) []Finding {
	var out []Finding
	last := lastCompletions(events)
	for _, f := range features {
		if f.State != domain.StateImplemented && f.State != domain.StateDone {
			continue
		}
		if !completedAfter(last, f.ID, resultEvidenceSince) {
			continue
		}
		out = append(out, evidenceFinding(pass, repoDir, f)...)
	}
	return out
}

// evidenceFinding is the per-feature result-missing-evidence check, shared by
// the lint loop and CheckResult. marked are the criteria a test mark proves
// right now, which owe no line (F-0795).
func evidenceFinding(pass *Pass, repoDir string, f store.Feature, marked ...int) []Finding {
	spec, err := os.ReadFile(filepath.Join(repoDir, "content", "features", f.ID, "spec.md"))
	if err != nil {
		return nil
	}
	criteria := pass.criteria("content/features/"+f.ID+"/spec.md", spec)
	if len(criteria) == 0 {
		return nil
	}
	resultPath := filepath.Join("content", "features", f.ID, "result.md")
	result, err := os.ReadFile(filepath.Join(repoDir, resultPath))
	if err != nil {
		result = nil // gate doc coverage is missing-gate-doc's job; here absence = zero evidence
	}
	if domain.TitleEditable(f.State) {
		result = withoutMarkedLine(result)
	}
	mentions := map[int]bool{}
	for _, n := range marked {
		mentions[n] = true
	}
	for _, n := range pass.cited(filepath.ToSlash(resultPath), result) {
		mentions[n] = true
	}
	// the errata completes what the result lacks (F-0305)
	for _, n := range pass.cited("content/errata/"+f.ID+".md", errataText(repoDir, f)) {
		mentions[n] = true
	}
	var missing []string
	for _, n := range criteria {
		if !mentions[n] {
			missing = append(missing, strconv.Itoa(n))
		}
	}
	if len(missing) == 0 {
		return nil
	}
	// English prose, the citation in the project's language (N-0068, F-0418).
	cite := doclang.Display(doclang.Criterion, store.DocsLanguage(repoDir)) + " N"
	return []Finding{{
		Rule:   RuleResultMissingEvidence,
		Entity: f.ID,
		File:   filepath.ToSlash(resultPath),
		Detail: fmt.Sprintf(`result.md has no evidence for spec criterion(s) %s (%s) — feature %s: %s. Form: cite "%s" with the proof of each one`, strings.Join(missing, ", "), f.Title, f.State, resultFix(f, `citing "`+cite+`"`), cite),
	}}
}

// withoutMarkedLine drops the line of the marked criteria from a live card's
// result: it is of an earlier complete, and the next one writes it again
// (F-0795).
func withoutMarkedLine(result []byte) []byte {
	lines := strings.Split(string(result), "\n")
	return []byte(strings.Join(slices.DeleteFunc(lines, doclang.IsMarkedTestLine), "\n"))
}

// errataText returns the feature's errata without HTML comments, for the
// result presence rules (F-0305) — only once the feature is past the live
// states: while live the result itself is the document to fix, and the
// complete gate must not be opened by an erratum. Unreadable or absent errata
// is no errata.
func errataText(repoDir string, f store.Feature) []byte {
	if domain.TitleEditable(f.State) {
		return nil
	}
	er, _ := store.LoadErrata(repoDir, f.ID)
	return StripHTMLComments([]byte(er))
}

// LacksEvidence reports that the result of f cites not every criterion of its
// spec, so that knowing the marked ones can change the check (F-0795).
func LacksEvidence(repoDir string, f store.Feature) bool {
	return len(evidenceFinding(nil, repoDir, f)) > 0
}

// CheckResult returns the result-record findings of ONE feature, ignoring the
// adoption cutoffs and its state — except that the errata counts only once the
// feature is closed (errataText): result-missing-evidence and
// result-missing-gauntlet, in RuleOrder. It reads only the strict Gauntlet
// reader (no legacy tolerance) — the gate at `complete` (F-0303). marked are
// the criteria the gate accepts by their test marks (F-0795).
func CheckResult(repoDir string, f store.Feature, marked ...int) []Finding {
	features, _ := store.LoadAllFeatures(repoDir) // unreadable: no inheriting task is seen
	events, _ := store.ReadEvents(repoDir)        // unreadable: no critic pass is seen
	return append(evidenceFinding(nil, repoDir, f, marked...), cardGauntletFinding(repoDir, f, features, events, false)...)
}
