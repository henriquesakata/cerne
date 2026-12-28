package app

import (
	"fmt"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// completeRefusal is a complete refused by two or more checks: every one in a
// numbered list, each still matched by errors.Is.
type completeRefusal []error

func (r completeRefusal) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "the complete is refused with %d problems:", len(r))
	for i, err := range r {
		fmt.Fprintf(&b, "\n%d. %s", i+1, strings.ReplaceAll(err.Error(), "\n", "\n   "))
	}
	return b.String()
}

// Unwrap is what errors.Is walks.
func (r completeRefusal) Unwrap() []error { return r }

// joinProblems is nil, the only problem as it is, or the numbered list.
func joinProblems(problems []error) error {
	switch len(problems) {
	case 0:
		return nil
	case 1:
		return problems[0]
	}
	return completeRefusal(problems)
}

// completeProblems runs every check of a complete (F-0770): the result
// document, the card sent back, the result record, the paid pendings and the
// marked tests, read from ref's tree ("" is the checkout). rewritten is true
// when this complete brings a result that differs from the stored one. The
// second return is a failure to read, not a finding.
func completeProblems(repoDir, projDir string, f store.Feature, ref string, rewritten bool) ([]error, error) {
	docs, err := FeatureDocSet(repoDir, f.ID)
	if err != nil {
		return nil, err
	}
	var problems []error
	add := func(err error) {
		if err != nil {
			problems = append(problems, err)
		}
	}
	noDoc := checkActionDocs(f, domain.ActionComplete, docs)
	add(noDoc)
	if !rewritten {
		add(CheckSentBackResult(repoDir, f))
	}
	if noDoc == nil { // on an empty result, evidence and Gauntlet only repeat it
		add(checkRecordToEdit(repoDir, f, projectGates(projDir)))
	}
	add(CheckPaidCited(repoDir, f))
	add(CheckCriterionTestsAt(repoDir, projDir, f, ref))
	return problems, nil
}

// checkRecordToEdit is CheckResultRecord naming the file to edit.
func checkRecordToEdit(repoDir string, f store.Feature, gates project.GatesConfig) error {
	if err := CheckResultRecord(repoDir, f, gates); err != nil {
		return fmt.Errorf("%w\n— %s", err, EditDoc(f, "result.md"))
	}
	return nil
}

// checkStartDocs is the document gate of every action but the complete, whose
// own is one item of completeProblems.
func checkStartDocs(repoDir string, f store.Feature, action domain.Action) error {
	docs, err := FeatureDocSet(repoDir, f.ID)
	if err != nil || action == domain.ActionComplete {
		return err
	}
	return checkActionDocs(f, action, docs)
}

// checkCompletion is the complete's gate: every problem in one refusal.
func checkCompletion(repoDir, projDir string, f store.Feature, ref string) error {
	problems, err := completeProblems(repoDir, projDir, f, ref, false)
	if err != nil {
		return err
	}
	return joinProblems(problems)
}
