package app

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrNotEpic is returned when the coverage is asked of a feature with no
// children (F-0598).
var ErrNotEpic = errors.New("is not an epic: it has no children")

// EpicCoverageReport is every numbered criterion of an epic against its proof
// (F-0598), the totals, and the children no criterion cites.
type EpicCoverageReport struct {
	Epic     string              `json:"epic"`
	Criteria []CoverageCriterion `json:"criteria"`
	Covered  int                 `json:"covered"`
	Open     int                 `json:"open"`
	Uncited  []string            `json:"uncited_children"`
}

// CoverageCriterion is one criterion of the epic: its verdict (covered or
// open) and, when open, the reason criterion-without-test gives.
type CoverageCriterion struct {
	N       int             `json:"n"`
	Text    string          `json:"text"`
	Verdict string          `json:"verdict"`
	Why     string          `json:"why,omitempty"`
	Manual  bool            `json:"manual"`
	Marks   []string        `json:"marks,omitempty"`
	Cited   []CoverageChild `json:"cited,omitempty"`
}

// CoverageChild is an id a criterion cites: a child's state, delivery PRs,
// Gauntlet rounds and how many of its criteria a test marks or are manual.
type CoverageChild struct {
	ID       string              `json:"id"`
	NotChild bool                `json:"not_child,omitempty"`
	State    string              `json:"state,omitempty"`
	PRs      []string            `json:"prs,omitempty"`
	Rounds   []lint.RoundOutcome `json:"rounds,omitempty"`
	Criteria int                 `json:"criteria"`
	Tested   int                 `json:"tested"`
	Manual   int                 `json:"manual"`
	Bug      bool                `json:"bug,omitempty"`
	BugMarks int                 `json:"bug_marks,omitempty"`
	Exempt   bool                `json:"exempt,omitempty"`
	// Skipped says where its unproven marks sit: in an always skipped test.
	Skipped string `json:"skipped,omitempty"`
}

// EpicCoverage reads the coverage of epic id against the project's tests
// (F-0598): the verdicts are lint.EpicCoverage's, the rest comes from each
// cited child's card and result. Read-only and offline: the forge is never asked.
func EpicCoverage(repoDir, projDir, id string) (EpicCoverageReport, error) {
	id = domain.CanonicalID(id)
	epic, err := store.LoadFeature(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		return EpicCoverageReport{}, fmt.Errorf("%s is not a feature in this project", id)
	}
	if err != nil {
		return EpicCoverageReport{}, err
	}
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return EpicCoverageReport{}, err
	}
	if !lint.IsEpic(id, all) {
		return EpicCoverageReport{}, fmt.Errorf("%s %w", id, ErrNotEpic)
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		cfg = project.Config{}
	}
	// The epic is the card charged: its start decides for its children too. An
	// unreadable log never refuses the report: no card reads as started before.
	events, _ := store.ReadEvents(repoDir)
	idx := ScanProjectTests(projDir, cfg).ChargedTo(id, events)
	kids := store.ChildrenByParent(all)[id]
	rep := EpicCoverageReport{Epic: id, Criteria: []CoverageCriterion{}, Uncited: []string{}}
	cited := map[string]bool{}
	for _, c := range lint.EpicCoverage(repoDir, epic, all, idx) {
		row := CoverageCriterion{N: c.N, Text: c.Text, Verdict: "open", Why: c.Why, Manual: c.Manual}
		if c.Covered {
			row.Verdict = "covered"
			rep.Covered++
		} else {
			rep.Open++
		}
		for _, m := range c.EpicMarks {
			row.Marks = append(row.Marks, fmt.Sprintf("%s:%d", m.File, m.Line))
		}
		for _, cid := range c.Cited {
			cited[cid] = true
			row.Cited = append(row.Cited, coverageChild(repoDir, cid, kids, idx))
		}
		rep.Criteria = append(rep.Criteria, row)
	}
	for _, k := range kids {
		if !cited[k.ID] {
			rep.Uncited = append(rep.Uncited, k.ID)
		}
	}
	return rep, nil
}

// coverageChild is what the coverage shows of cited id: the card and result
// of a child, or only that it is not one.
func coverageChild(repoDir, id string, kids []store.Feature, idx lint.TestIndex) CoverageChild {
	i := slices.IndexFunc(kids, func(k store.Feature) bool { return k.ID == id })
	if i < 0 {
		return CoverageChild{ID: id, NotChild: true}
	}
	k := kids[i]
	result, _ := os.ReadFile(FeatureDocPath(repoDir, id, "result.md"))
	criteria, tested, manual := lint.CriterionCoverage(repoDir, id, idx)
	c := CoverageChild{ID: id, State: string(k.State), PRs: k.DeliveryMRs(), Rounds: lint.GauntletRoundList(result),
		Criteria: len(criteria), Tested: len(tested), Manual: len(manual), Skipped: lint.SkippedChildNote(repoDir, id, idx), Exempt: lint.GauntletExempt(result) || lint.OwesNoRecord(repoDir, id, result)}
	if strings.HasPrefix(id, "B-") {
		c.Bug = true
		for _, m := range idx.Marks {
			if m.ID == id && !m.Skipped {
				c.BugMarks++
			}
		}
	}
	return c
}
