package app

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
)

// Approval by impact (F-0831): the spec review approves a card only when its
// critic answered that the change can be undone and is not structural. The
// rest is a person's.

const (
	impactYes = "yes"
	impactNo  = "no"
	// maxWhy is the ceiling of the critic's reason, in characters.
	maxWhy = 300
)

// impactGuide is how a step hands the critic the two questions.
const impactGuide = `cerne guide "approval by impact"`

// impactQuestions is what a refusal shows: the two questions and what each
// one means. The guide entry says the same.
const impactQuestions = `Ask both to the same critic that read this text; whoever wrote the spec does not answer them:
  1. Can the change be undone later? (--reversible yes|no)
  2. Does it change the software's architecture or the project's structure? (--structural yes|no)
Cannot be undone: reverting the code does not bring the previous state back, as in deleting or converting data with no copy, publishing or sending something outside, or breaking a format or contract others already use.
Changes the structure: swaps or creates a piece the others depend on (database, protocol, framework, service, the way data is stored), moves a boundary between modules, or goes against a decision in force.
Not structural: a screen, a text, a new command or option inside the pieces that exist, even across many files.
In doubt, it is a person's: answer so, and --why says what the doubt is.`

// toPerson reports answers that leave the approval to a person.
func toPerson(reversible, structural string) bool {
	return reversible == impactNo || structural == impactYes
}

// checkImpact refuses, before anything is written, answers a round cannot
// carry or lacks. Under another gates.approve they are dropped: they change
// nothing. agent reports who records the round.
func checkImpact(projDir, id string, round *SpecReviewRound, agent bool) error {
	for flag, v := range map[string]string{"--reversible": round.Reversible, "--structural": round.Structural} {
		if v != "" && v != impactYes && v != impactNo {
			return fmt.Errorf("%w: %s takes one of yes, no; got %q", ErrSpecReview, flag, v)
		}
	}
	round.Why = strings.Join(strings.Fields(round.Why), " ")
	if n := utf8.RuneCountInString(round.Why); n > maxWhy {
		return fmt.Errorf("%w: --why takes up to %d characters; got %d", ErrSpecReview, maxWhy, n)
	}
	if projectGates(projDir).ApproveGate() != project.GateReview {
		round.Reversible, round.Structural, round.Why = "", "", ""
		return nil
	}
	if !agent || round.Verdict != ReviewApprove || !reviewKind(id) {
		return nil
	}
	answered := round.Reversible != "" && round.Structural != ""
	if answered && (round.Why != "" || !toPerson(round.Reversible, round.Structural)) {
		return nil
	}
	missing := "the critic's two answers"
	if answered {
		missing = "--why, since these answers leave the approval to a person"
	}
	return fmt.Errorf("%w: an approve of %s needs %s — nothing was recorded.\n%s\nThe same is in '%s'. Then record it with '%s'", ErrSpecReview, domain.CanonicalID(id), missing, impactQuestions, impactGuide, AnswerCommand(KindSpecReview, id))
}

// CriticAnswers is what a critic answered to the two questions, and why.
type CriticAnswers struct {
	Reversible string `json:"reversible"`
	Structural string `json:"structural"`
	Why        string `json:"why,omitempty"`
}

// impactOf reads the approving rounds of the current text, newest first: why
// they leave the approval to a person ("" when none does) with that round's
// answers, and whether any of them answered both questions.
func impactOf(rounds []Round) (person string, by *CriticAnswers, answered bool) {
	for _, r := range rounds {
		if !r.stamped || r.SpecChanged || r.Verdict != ReviewApprove {
			continue
		}
		answered = answered || r.reversible != "" && r.structural != ""
		if person != "" || !toPerson(r.reversible, r.structural) {
			continue
		}
		var said []string
		if r.reversible == impactNo {
			said = append(said, "cannot be undone")
		}
		if r.structural == impactYes {
			said = append(said, "is structural")
		}
		person = "the critic answered that the change " + strings.Join(said, " and ")
		if r.why != "" {
			person += " (" + r.why + ")"
		}
		by = &CriticAnswers{r.reversible, r.structural, r.why}
	}
	return person, by, answered
}
