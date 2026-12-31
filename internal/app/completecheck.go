package app

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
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

// fileNothingWritten ends the refusal of a complete --file. The path is never
// repeated (N-0214).
const fileNothingWritten = "nothing was written: fix these, changing the result in the file you passed with --file, then run the same command again"

// refusal joins the problems of a complete. With a file, the instructions that
// name the .docs/ copy, which holds another text, give way to one at the end.
func refusal(f store.Feature, fromFile bool, problems []error) error {
	if !fromFile || len(problems) == 0 {
		return joinProblems(problems)
	}
	edit := EditDoc(f, "result.md")
	words := strings.NewReplacer("\n— "+edit, "", " — "+edit, "",
		"the result: "+edit, "the result in the file you passed with --file", edit, "in the file you passed",
		lint.CloseResultFix(f.ID), "fix it in the file you passed")
	for i, p := range problems {
		problems[i] = &reworded{p, words.Replace(p.Error())}
	}
	err := joinProblems(problems)
	return &reworded{err, err.Error() + "\n" + fileNothingWritten}
}

// pointed is err with the files it names to edit as they are in projDir.
func pointed(projDir string, f store.Feature, err error) error {
	return &reworded{err, PointAtCopies(projDir, f, err.Error())}
}

// completeProblems runs every check of a complete (F-0770): the result
// document, the card sent back, the result record, the paid pendings and the
// marked tests, read from ref's tree ("" is the checkout). rewritten is true
// when this complete brings a result that differs from the stored one. The
// second return is a failure to read, not a finding.
func completeProblems(repoDir, projDir string, f store.Feature, ref string, rewritten bool) ([]error, error) {
	problems, _, err := completeFindings(repoDir, projDir, f, ref, rewritten)
	return problems, err
}

// completeFindings is completeProblems plus the criteria accepted by their test
// marks, from the one scan of the test files (F-0795).
func completeFindings(repoDir, projDir string, f store.Feature, ref string, rewritten bool) ([]error, []int, error) {
	marked, untested := criterionGate(repoDir, projDir, f, ref)
	problems, err := resultProblems(repoDir, projDir, f, rewritten, marked)
	if err != nil {
		return nil, nil, err
	}
	if untested != nil {
		problems = append(problems, untested)
	}
	return problems, marked, nil
}

// resultProblems is the part of completeProblems that reads the result
// document, not the code.
func resultProblems(repoDir, projDir string, f store.Feature, rewritten bool, marked []int) ([]error, error) {
	docs, err := FeatureDocSet(repoDir, projDir, f.ID)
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
		add(checkRecordToEdit(repoDir, f, projectGates(projDir), marked...))
		add(checkResultQuestions(repoDir, f))
	}
	add(CheckPaidCited(repoDir, f))
	return problems, nil
}

// ResultStatus is what the end-of-turn reminder reads about feature id's
// result (F-0771): when session sess last sent it (zero: never) and what the
// complete's document checks still say about it, one line each, without the
// instructions that close the card.
func ResultStatus(repoDir, projDir, id, sess string) (sent time.Time, problems []string, err error) {
	writes, err := DocWrites(repoDir, id)
	if err != nil {
		return sent, nil, err
	}
	for _, w := range writes {
		if w.Doc == "result" && w.Session == sess {
			sent = w.At
		}
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return sent, nil, err
	}
	var marked []int
	if lint.LacksEvidence(repoDir, f) { // else no mark can change the answer
		marked = checkoutMarks(repoDir, projDir, f)
	}
	errs, err := resultProblems(repoDir, projDir, f, false, marked)
	words := reminderWords(f)
	for _, e := range errs {
		problems = append(problems, strings.Join(strings.Fields(words.Replace(e.Error())), " "))
	}
	return sent, problems, err
}

// checkRecordToEdit is CheckResultRecord naming the file to edit.
func checkRecordToEdit(repoDir string, f store.Feature, gates project.GatesConfig, marked ...int) error {
	if err := CheckResultRecord(repoDir, f, gates, marked...); err != nil {
		return fmt.Errorf("%w\n— %s", err, EditDoc(f, "result.md"))
	}
	return nil
}

// checkResultQuestions refuses a result that still asks something (B-0181): a
// draft with an open marker would close the card as if it were the delivery.
func checkResultQuestions(repoDir string, f store.Feature) error {
	items, err := ListClarifications(repoDir, f.ID)
	if err != nil {
		return err
	}
	var open strings.Builder
	n := 0
	for _, c := range items {
		if path.Base(c.Doc) == "result.md" {
			n++
			open.WriteString("\n  - " + cmp.Or(c.Question, c.Raw))
		}
	}
	if n == 0 {
		return nil
	}
	return fmt.Errorf("%w — %d open question(s) in it:%s\n— write what is known in their place: %s", ErrResultIncomplete, n, open.String(), EditDoc(f, "result.md"))
}

// checkStartDocs is the document gate of every action but the complete, whose
// own is one item of completeProblems. waivedByKey says a start passes with no
// plan because of [gates] plan, which its event records (F-0797).
func checkStartDocs(repoDir, projDir string, f store.Feature, action domain.Action) (waivedByKey bool, err error) {
	docs, err := FeatureDocSet(repoDir, projDir, f.ID)
	if err != nil || action == domain.ActionComplete {
		return false, err
	}
	waivedByKey = action == domain.ActionStart && !docs.HasPlan && docs.PlanWaived && !lint.LightCard(repoDir, f.ID)
	if err := checkActionDocs(f, action, docs); err != nil {
		return waivedByKey, pointed(projDir, f, err)
	}
	return waivedByKey, nil
}

// markSkipped adds to a transition's event what the card crossed without, so it
// stays auditable after .cernerc flips back: the Gauntlet on an approve or a
// complete (F-0364), the plan on a start (F-0797). A task or a bug never owes
// a plan, so the key skipped nothing of theirs.
func markSkipped(payload map[string]string, id string, action domain.Action, gauntletOn, planWaived bool) map[string]string {
	add := func(key, value string) {
		if payload == nil {
			payload = map[string]string{}
		}
		payload[key] = value
	}
	if !gauntletOn && (action == domain.ActionApprove || action == domain.ActionComplete) {
		add("gauntlet", "off")
	}
	if planWaived && domain.NeedsPlan(id, false) {
		add(lint.StartPlanKey, lint.StartPlanWaived)
	}
	return payload
}

// checkCompletion is the complete's gate: every problem in one refusal. A
// result brought by --file is written first, so the checks read it, and its
// event is recorded only once they pass: the event marks this session as the
// writer on this machine, which a refusal must not leave.
func checkCompletion(repoDir, projDir string, f store.Feature, ref string, file *ResultFile) error {
	wrote, extra, err := file.write(repoDir, f)
	if err != nil {
		return err
	}
	problems, marked, err := completeFindings(repoDir, projDir, f, ref, wrote)
	if err != nil {
		return err
	}
	if err := refusal(f, file != nil, problems); err != nil {
		return pointed(projDir, f, err)
	}
	if wrote { // the event is of the author's text, before cerne's line
		if err := file.by.recordDocEdited(repoDir, f.ID, "result", f.State, extra); err != nil {
			return err
		}
	}
	return stampMarkedInResult(repoDir, f, marked)
}

// ResultFile is the result a 'feature complete --file' brings (F-0770).
type ResultFile struct {
	Body    string
	From    *DraftBase // the version the file started from
	Refusal error      // the .docs/ copy has an edit not sent: refused before the version
	by      DocAuthor
}

// write stores the file as f's result in the backend clone, inside the
// transition's critical section, under the version rules of 'feature spec'.
// wrote is false for no file and for one already stored; extra goes on the
// write's event.
func (r *ResultFile) write(repoDir string, f store.Feature) (wrote bool, extra map[string]string, err error) {
	if r == nil {
		return false, nil, nil
	}
	if r.Refusal != nil {
		return false, nil, r.Refusal
	}
	if err := checkCerneID(f.ID, r.Body); err != nil {
		return false, nil, err
	}
	content, err := stampedDoc(f.ID, "result", r.Body, false)
	if err != nil {
		return false, nil, err
	}
	path := FeatureDocPath(repoDir, f.ID, "result.md")
	stored, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, nil, err
	}
	// cerne's own blocks are nobody's edit: a file that differs only in them is
	// the stored result (F-0770: a card sent back stays sent back), and one that
	// changes the text keeps them.
	blocks := cerneBlocks(f, string(stored))
	if authoredText(string(stored), blocks) == authoredText(content, blocks) {
		return false, nil, nil
	}
	content = carryBlocks(content, string(stored), blocks)
	r.From.cerneOnly = func(before, after []byte) bool {
		return authoredText(string(before), blocks) == authoredText(string(after), blocks)
	}
	text, extra, err := r.From.check(repoDir, f, "result", stored, content, r.by)
	if err != nil || text == string(stored) { // a merge can add up to it
		return false, nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, nil, err
	}
	return true, extra, os.WriteFile(path, []byte(text), 0o644)
}

// CompleteFeature is the complete of TransitionFeatureAt with what its commit
// carries beside the transition: the result brought as a file, stored and
// checked (nothing written when refused), and the cost stamp. Both may be nil.
func CompleteFeature(repoDir, projDir, id string, d *Delivery, force bool, ref string, file *ResultFile, stamp *CostStamp) (TransitionOutcome, error) {
	if file != nil {
		file.by = docAuthor(projDir) // the transcript read stays outside the lock
	}
	op := telemetry.StartOp("backend")
	complete := func(stamp *CostStamp) (TransitionOutcome, error) {
		return transitionFeature(op, repoDir, projDir, id, domain.ActionComplete, "", "", d, force, nil, srcCLI, nil, ref, file, stamp)
	}
	out, err := complete(stamp)
	// The stamp makes a plain complete write the result: when another machine
	// wrote it too, redo on its version, and without the stamp if it moved again
	// (F-0805). A file has its own version rules, so its conflict stands.
	if stamp != nil && file == nil && onlyResultConflict(err, id) {
		if gitback.SafePullNow(repoDir) == nil {
			out, err = complete(stamp)
		}
		if moved := err; onlyResultConflict(err, id) {
			out, err = complete(nil)
			stamp.Changed, stamp.Err = false, moved
		}
	}
	status := "ok"
	if err != nil {
		status = "error"
	}
	op.End(status)
	return out, err
}

// onlyResultConflict tells that err is a conflict on the result of id alone.
func onlyResultConflict(err error, id string) bool {
	var c *ConflictError
	return errors.As(err, &c) && len(c.Conflicts) == 1 && c.Conflicts[0].Path == "content/features/"+id+"/result.md"
}

// reminderWords takes out of a document check of f the instructions that close
// the card, which the end-of-turn reminder never gives.
func reminderWords(f store.Feature) *strings.Replacer {
	edit := EditDoc(f, "result.md")
	return strings.NewReplacer("\n— "+edit, "", " — "+edit, "", " ("+edit+")", "", "the result: "+edit, "the result",
		" — feature "+string(f.State)+": "+lint.CloseResultFix(f.ID), "")
}
