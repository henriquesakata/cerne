package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/clarify"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// Approve impediment codes (F-0308).
const (
	ImpedimentSpecMissing = "spec-missing"
	// The spec lacks template sections (F-0435): a truncated proposal.
	ImpedimentIncompleteSpec = "incomplete-spec"
	ImpedimentBarMissing     = "bar-missing"
	ImpedimentBarMalformed   = "bar-malformed"
	// The bar names a reference but the spec has no judge question (F-0381).
	ImpedimentJudgeQuestionMissing = "judge-question-missing"
	// The question exists but outside the Verificação section (F-0381).
	ImpedimentJudgeQuestionMisplaced = "judge-question-misplaced"
	ImpedimentOpenClarification      = "open-clarification"
	// The card impediments (F-0336): soft, like an open clarification, but
	// the agent's to fix — one command each — not a question for the human.
	ImpedimentUntagged          = "untagged"
	ImpedimentCapabilityMissing = "capability-missing"
	// The spec has no level line in the closed set (F-0611).
	ImpedimentLevelMissing = "level-missing"
	// No review round on a standard or advanced candidate under
	// gates.spec_review = "required" (F-0785).
	ImpedimentSpecUnreviewed = "spec-unreviewed"
)

// ApproveImpediment is one reason a candidate cannot be approved yet. Hard
// ones are refused by the shared transition core on every surface; the others
// only by the CLI, which --force crosses.
type ApproveImpediment struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hard    bool   `json:"hard"`
}

// approveReadiness returns every impediment to approving candidate id — or
// re-approving an approved one whose approval went stale (F-0318): the
// document gate, then the bar gate (both hard: the shared core refuses them on
// every surface), then one per open clarification, then the card's own (all
// soft: only the CLI refuses them, before the core). It composes the same
// predicates the gates and the lint run — domain.CheckGate over FeatureDocSet,
// doccheck.SpecBar, clarify.Open, lint.Untagged, lint.HasCapabilityTaxonomy —
// so an empty hard list is exactly an approve the core accepts. A missing feature, one
// past approval or an approved one with nothing to renew is an error, the
// approve's own refusal.
func approveReadiness(repoDir, id string, gauntletOn bool) ([]ApproveImpediment, error) {
	f, err := store.LoadFeature(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("feature %s not found in backend", id)
	}
	if err != nil {
		return nil, err
	}
	if _, err := domain.Transition(f.State, domain.ActionApprove); err != nil {
		return nil, err
	}
	if err := checkListable(repoDir, f); err != nil {
		return nil, err
	}
	docs, err := FeatureDocSet(repoDir, "", id) // only the spec is read here
	if err != nil {
		return nil, err
	}
	spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []ApproveImpediment
	lang := store.DocsLanguage(repoDir)
	if domain.CheckGate(id, domain.ActionApprove, docs) != nil {
		out = append(out, ApproveImpediment{ImpedimentSpecMissing, "the spec is missing or still the template stub", true})
	} else {
		// Section and bar impediments are independent: list both (F-0435). They
		// come from doccheck.CheckBody, the one check the lint and the chat run
		// too (F-0438). The inherited form is a task's only: specBarFor resolves
		// it first, and only when the check found no bar problem of its own.
		kind := doclang.Spec
		if strings.HasPrefix(id, "B-") {
			kind = doclang.Bug
		}
		barBad := false
		for _, is := range doccheck.CheckBody(spec, kind, lang, !gauntletOn) {
			if is.Severity != doccheck.SeverityError {
				continue
			}
			out = append(out, ApproveImpediment{is.Code, is.Detail, true})
			barBad = barBad || is.Code != doccheck.IssueIncompleteSpec
		}
		if !barBad && gauntletOn {
			if _, err := specBarFor(id, spec, lang); err != nil {
				out = append(out, barImpediment(err))
				barBad = true
			}
		}
		if gauntletOn && !barBad {
			if _, err := doccheck.SpecJudgeQuestion(spec); err != nil {
				code := ImpedimentJudgeQuestionMissing
				if errors.Is(err, doccheck.ErrJudgeQuestionMisplaced) {
					code = ImpedimentJudgeQuestionMisplaced
				}
				out = append(out, ApproveImpediment{code, judgeQuestionProblem(err, lang, "").Error(), true})
			}
		}
	}
	for _, c := range clarify.Open(string(spec)) {
		q := c.Question
		if q == "" {
			q = c.Raw
		}
		out = append(out, ApproveImpediment{ImpedimentOpenClarification, q, false})
	}
	card, err := cardImpediments(repoDir, f)
	if err != nil {
		return nil, err
	}
	out = append(out, card...)
	if _, ok := doccheck.SpecLevel(spec); !ok && !slices.ContainsFunc(out, func(im ApproveImpediment) bool { return im.Code == ImpedimentSpecMissing }) {
		form := "**Nível:** leve | padrão | avançado"
		if lang == doclang.EN {
			form = "**Level:** light | standard | advanced"
		}
		out = append(out, ApproveImpediment{ImpedimentLevelMissing,
			fmt.Sprintf("the spec has no valid level line — add `%s` (pick one value; the cost screen groups and compares by it)", form), false})
	}
	return out, nil
}

// cardImpediments are the soft impediments of the card itself (F-0336): no
// tag on either axis, and no capability linked while the project curates a
// taxonomy. They ask the predicates the untagged-live and capability-orphan
// lint rules ask (the lint's live-state filter is the approve's own state
// guard here), so the check and the lint agree on every approvable card.
func cardImpediments(repoDir string, f store.Feature) ([]ApproveImpediment, error) {
	var out []ApproveImpediment
	if lint.Untagged(f.Facets, f.Components) {
		out = append(out, ApproveImpediment{ImpedimentUntagged,
			fmt.Sprintf("no tag (facet/component) — classify it with 'cerne feature retag %s --facet <f> --component <c>' (facet: one of %s; component: free, e.g. the package it touches)", f.ID, strings.Join(domain.ValidFacets, ", ")), false})
	}
	if len(f.Capabilities) == 0 {
		caps, err := store.LoadAllCapabilities(repoDir)
		if err != nil {
			return nil, err
		}
		if lint.HasCapabilityTaxonomy(caps) {
			out = append(out, ApproveImpediment{ImpedimentCapabilityMissing,
				fmt.Sprintf("no capability linked — link it with 'cerne feature capability %s C-…'; pick the node in 'cerne capability list --tree'", f.ID), false})
		}
	}
	return out, nil
}

// AcceptedBar returns the valid bar line of feature id's spec — the one an
// approve accepts (F-0308) — or "" when the spec is missing or names none.
func AcceptedBar(repoDir, id string) (string, error) {
	spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	bar, _ := doccheck.SpecBar(spec)
	return bar, nil
}

// ErrIncompleteCard is the sentinel for an approve attempted over a card with
// no tag, or with no capability while the project curates a taxonomy
// (F-0336), or with no spec review where the project requires one (F-0785). Like ErrOpenClarifications it is enforced at the CLI and --force
// crosses it; the shared core and the UI approve do not refuse it.
var ErrIncompleteCard = errors.New("card missing tags, capability or spec review")

// CheckIncompleteCard refuses when feature id's card lacks what the board
// filters on, listing each impediment with the command that fixes it. It
// reads the card impediments off ApproveReadiness, so an approve the core
// itself refuses (missing feature, invalid state, nothing to re-approve)
// passes and the core names it; any other error fails closed. The id is
// canonicalized first, as the core accepts a lowercase one.
func CheckIncompleteCard(repoDir, projDir, id string) error {
	id = domain.CanonicalID(id)
	if f, err := store.LoadFeature(repoDir, id); errors.Is(err, store.ErrNotFound) || checkReapprove(repoDir, f) != nil {
		return nil
	}
	imps, err := ApproveReadiness(repoDir, projDir, id)
	if errors.Is(err, domain.ErrInvalidTransition) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("checking the card of %s: %w", id, err)
	}
	var b strings.Builder
	var lacks []string
	for _, im := range imps {
		switch im.Code {
		case ImpedimentUntagged:
			lacks = append(lacks, "untagged")
		case ImpedimentCapabilityMissing:
			lacks = append(lacks, "with no capability")
		case ImpedimentLevelMissing:
			lacks = append(lacks, "with no level")
		case ImpedimentSpecUnreviewed:
			lacks = append(lacks, "with no spec review")
		default:
			continue
		}
		fmt.Fprintf(&b, "\n  - %s: %s", im.Code, im.Message)
	}
	if len(lacks) == 0 {
		return nil
	}
	fmt.Fprintf(&b, "\nthen run 'cerne feature approve %s' again.", id)
	fmt.Fprintf(&b, "\n--force skips this check only: it approves the card %s; the spec gates still apply.", strings.Join(lacks, " and "))
	return fmt.Errorf("%w — %s is not registered complete (the registering agent's to complete: fix it with the commands below, or hand it back):%s", ErrIncompleteCard, id, b.String())
}

// ApproveReadiness is the readiness under the project's [gates] (F-0364): in
// light mode (gauntlet = "off") the bar is not charged, so neither the check
// nor the UI button lists it — the core gate skips it the same way.
func ApproveReadiness(repoDir, projDir, id string) ([]ApproveImpediment, error) {
	imps, err := gatedReadiness(repoDir, projDir, id, projectGates(projDir).GauntletEnabled())
	// An agent does not approve a bug its own check decides, so it is not told
	// to get a review the check stands for (F-0785).
	if err != nil || !AgentEnv() || !slices.ContainsFunc(imps, isSpecUnreviewed) {
		return imps, err
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return nil, err
	}
	route, _, err := RouteBug(repoDir, projDir, f)
	if route == BugRouteCheck || route == BugRouteComplete || route == BugRouteSecondVote {
		imps = slices.DeleteFunc(imps, isSpecUnreviewed)
	}
	return imps, err
}

func isSpecUnreviewed(im ApproveImpediment) bool { return im.Code == ImpedimentSpecUnreviewed }

// gatedReadiness is approveReadiness plus spec-unreviewed (F-0785): under
// gates.spec_review = "required", a first approval of a standard or advanced
// spec with no review round. A bug a person reported is approved by the report
// and owes none; a round on an earlier text, or one asking for changes, is a
// round.
func gatedReadiness(repoDir, projDir, id string, gauntletOn bool) ([]ApproveImpediment, error) {
	imps, err := approveReadiness(repoDir, id, gauntletOn)
	if err != nil {
		return imps, err
	}
	f, owes, err := owesReview(repoDir, projDir, id)
	if owes {
		imps = append(imps, unreviewedImpediment(repoDir, f))
	}
	return imps, err
}

// owesReview reports a card the required spec review holds.
func owesReview(repoDir, projDir, id string) (store.Feature, bool, error) {
	var f store.Feature
	if projectGates(projDir).SpecReviewMode() != "required" {
		return f, false, nil
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return f, false, err
	}
	if f.State != domain.StateCandidate || (domain.IsBugID(f.ID) && f.Origin == "human") {
		return f, false, nil
	}
	spec, err := os.ReadFile(FeatureDocPath(repoDir, f.ID, "spec.md"))
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !reviewedLevel(spec)) {
		return f, false, nil
	}
	if err != nil {
		return f, false, err
	}
	rounds, err := SpecRounds(repoDir, f.ID, string(spec))
	return f, err == nil && len(rounds) == 0, err
}

// unreviewedImpediment asks for the first round, or for the answer of the
// critic already reading (F-0821).
func unreviewedImpediment(repoDir string, f store.Feature) ApproveImpediment {
	ask := AnnounceAsk(KindSpecReview, f.ID) + ", then run a fresh-context spec critic and record it with"
	if r := freshRun(repoDir, f, KindSpecReview); r != nil {
		ask = r.waitAsk() + ", then record it with"
	}
	return ApproveImpediment{ImpedimentSpecUnreviewed, fmt.Sprintf(
		"no spec review recorded — %s '%s' (how: 'cerne guide \"spec review\"')", ask, AnswerCommand(KindSpecReview, f.ID)), false}
}

func barImpediment(err error) ApproveImpediment {
	code := ImpedimentBarMissing
	if errors.Is(err, doccheck.ErrBarMalformed) {
		code = ImpedimentBarMalformed
	}
	return ApproveImpediment{code, err.Error(), true}
}

// epicCriterionWarnings is one line per criterion of an epic's spec that cites
// no child and is not dispensed with "(manual verification)": the criteria
// whose complete will ask for a test marked with the epic's own id (F-0534).
// Nothing for a feature that is no epic, or when the backend cannot be listed.
func epicCriterionWarnings(repoDir string, f store.Feature, spec []byte) []string {
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil || !lint.IsEpic(f.ID, all) {
		return nil
	}
	hint := lint.EpicCiteHint(f.ID, all)
	var out []string
	for _, n := range lint.EpicCriteriaWithoutChild(spec) {
		out = append(out, fmt.Sprintf("criterion %d cites no child and is not marked (manual verification): complete will ask for a test marked %s crit. %d%s", n, f.ID, n, hint))
	}
	return out
}
