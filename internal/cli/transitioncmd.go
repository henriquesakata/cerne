package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// transitionSpec wires one lifecycle subcommand to its domain action.
type transitionSpec struct {
	use     string
	short   string
	action  domain.Action
	example string // shown in --help: the gate precondition + lifecycle sequence
}

// lifecycleSeq is the feature lifecycle, repeated in each gate example so the
// reader always sees where the transition sits.
const lifecycleSeq = "  # lifecycle: new → approve → start → complete"

var transitionSpecs = []transitionSpec{
	{"approve", "Approve a candidate, or re-approve an approved feature whose spec changed (requires a real spec)", domain.ActionApprove,
		"  # gate: the spec must be filled in (not the stub), name its bar, and be pushed\n" +
			"  cerne feature approve <id> --check   # rehearsal: lists every impediment, writes nothing\n" +
			"  cerne push && cerne feature approve <id>\n" +
			"  # an approved spec edited since its approval blocks the start until re-approved:\n" +
			"  cerne feature approve <id>           # renews the approval with the current spec\n" + lifecycleSeq},
	{"reject", "End a card nobody will finish: candidate, approved, in_development or implemented → rejected (requires --reason)", domain.ActionReject,
		"  # a candidate bug is the exception (gates.bug_check): after one not-a-bug\n" +
			"  # an agent waits for the second vote, and checks that disagree or two\n" +
			"  # unsure are for a person to end\n" +
			"  # terminal, with no way back; agent or human, no gate. Documents and\n" +
			"  # delivery links stay, the card's works close, its pendings and ideas reopen\n" +
			"  cerne feature reject <id> --reason \"the vendor API was discontinued\"\n" +
			"  # refused while another session works on the card; confirm with it first:\n" +
			"  cerne feature reject <id> --reason \"…\" --force\n" +
			"  # done? undo the acceptance first (cerne feature revert). Replaced by\n" +
			"  # another card? cerne feature supersede\n" + lifecycleSeq},
	{"start", "Start development (requires a real plan when the card owes one)", domain.ActionStart,
		"  # gate: the plan must be filled in (not the stub) and pushed. A light feature,\n" +
			"  # a bug and a task owe none; a standard feature owes none under\n" +
			"  # gates.plan = advanced ('cerne next <id>' says what this one lacks)\n" +
			"  cerne push && cerne feature start <id>\n" + lifecycleSeq},
	{"complete", "Complete development (requires a real result)", domain.ActionComplete,
		"  # gate: the result must be filled in (not the stub), cite\n" +
			"  # \"criterion N\" (pt-BR: \"critério N\") for each criterion with no marked test,\n" +
			"  # and carry a \"## Gauntlet\" record (cited verdict, or the literal exemption)\n" +
			"  cerne feature complete <id> --file result.md   # stores it, checks and completes\n" +
			"  cerne feature complete <id>                    # a result already pushed\n" + lifecycleSeq},
	{"supersede", "Supersede a feature with another (requires --by and --reason)", domain.ActionSupersede,
		"  # a candidate bug is the exception (gates.bug_check): after one not-a-bug\n" +
			"  # an agent waits for the second vote, and checks that disagree or two\n" +
			"  # unsure are for a person to end\n" +
			"  cerne feature supersede <id> --by <new-id> --reason \"replaced by the new card\"\n" + lifecycleSeq},
	{"revert", "Walk a feature one step back: approved → candidate, in_development → approved, implemented → in_development, done → implemented (requires --reason)", domain.ActionRevert,
		"  # one step back: the event keeps the why, the documents and the\n" +
			"  # delivery links stay intact; only undoing an acceptance is a human\n" +
			"  # act, the other steps need no gate\n" +
			"  cerne feature revert <id> --reason \"approved by mistake\"      # approved → candidate\n" +
			"  cerne feature revert <id> --reason \"picked the wrong card\"    # in_development → approved\n" +
			"  cerne feature revert <id> --reason \"login fails on Safari\"    # implemented → in_development\n" +
			"  cerne feature revert <id> --reason \"accepted by mistake\"      # done → implemented\n" + lifecycleSeq},
}

func newTransitionCmds(dir *string) []*cobra.Command {
	cmds := make([]*cobra.Command, 0, len(transitionSpecs))
	for _, ts := range transitionSpecs {
		uses := []string{ts.use}
		if ts.action == domain.ActionSupersede {
			uses = append(uses, "substituir") // hidden pt-BR alias for installed scripts (B-0015)
		}
		for _, use := range uses {
			var by, reason, commit, mr, ref string
			var force, check, noStamp bool
			cmd := &cobra.Command{
				Use:     use + " <id>",
				Short:   ts.short,
				Example: ts.example,
				Args:    cobra.ExactArgs(1),
				RunE: func(cmd *cobra.Command, args []string) error {
					file, err := readCompleteFile(cmd)
					if err != nil {
						return err
					}
					return runTransition(cmd, *dir, ts.action, args[0], by, reason, commit, mr, ref, force, check, noStamp, file)
				},
			}
			cmd.Flags().StringVar(&by, "by", "", "id of the superseding feature (supersede only)")
			cmd.Flags().StringVar(&reason, "reason", "", "reason for the transition (reject, supersede and revert)")
			cmd.Flags().StringVar(&commit, "commit", "", "delivery commit: full URL, or bare SHA resolved via [delivery] commit_url (complete only)")
			cmd.Flags().StringVar(&mr, "mr", "", "delivery MR/PR: full URL, or #<n>/!<n> via [delivery] pr_url (complete only)")
			cmd.Flags().BoolVar(&force, "force", false, "approve with open [CLARIFY]/[ESCLARECER] clarifications (approve), or start, complete or reject despite another session's active work (start, complete, reject)")
			if ts.action == domain.ActionComplete {
				cmd.Flags().StringVar(&ref, "ref", "", "branch or commit holding the delivery: read the test marks and the risk measurements from it, not from the checkout (F-0592)")
				cmd.Flags().BoolVar(&noStamp, "no-stamp", false, "complete without stamping the cost; run 'cerne cost <id> --stamp' later (F-0402)")
				addCompleteFileFlags(cmd)
			}
			if ts.action == domain.ActionApprove {
				cmd.Flags().BoolVar(&check, "check", false, "list every impediment to approving without approving — no human gate, nothing written (F-0308)")
			}
			cmd.Hidden = use != ts.use
			cmds = append(cmds, verbs.MarkLifecycle(cmd)) // every transition is lifecycle (F-0323)
		}
	}
	return cmds
}

// transitionLine is a transition's headline. Renewing a stale approval
// (F-0318) says so and names the approval it renewed (F-0417), instead of the
// bare "approved → approved". waits is what a card the risk gate held waits
// for (app.RiskHeldWait); "" for every other outcome.
func transitionLine(action domain.Action, out app.TransitionOutcome, waits string) string {
	if r := out.Risk; r != nil && r.Low() { // the risk gate accepted it (F-0516)
		return fmt.Sprintf("%s: %s → %s\n%s: %s → %s (accepted as low risk: %s)", out.ID, out.From, domain.StateImplemented, out.ID, domain.StateImplemented, out.To, r.Summary())
	}
	if r := out.Risk; r != nil { // held: one line per condition that failed
		line := fmt.Sprintf("%s: %s → %s\n%s waits for %s ([gates] accept = %q); what held it:", out.ID, out.From, out.To, out.ID, waits, project.GateRisk)
		for _, h := range r.Held() {
			line += "\n  - " + h
		}
		return line
	}
	if action != domain.ActionApprove || out.From != domain.StateApproved || out.Baseline {
		return fmt.Sprintf("%s: %s → %s", out.ID, out.From, out.To)
	}
	if out.RenewedApprovalAt.IsZero() {
		return out.ID + ": re-approved (the spec changed since its last approval)"
	}
	return fmt.Sprintf("%s: re-approved (the spec changed since the approval of %s UTC)", out.ID, out.RenewedApprovalAt.UTC().Format("2006-01-02 15:04"))
}

func runTransition(cmd *cobra.Command, dir string, action domain.Action, id, by, reason, commit, mr, ref string, force, check, noStamp bool, file *completeFile) error {
	// Validate flags before resolveProject so bad invocations fail fast
	// without touching origin.
	if err := app.ValidateTransitionFlags(action, by, reason); err != nil {
		return err
	}
	id = domain.CanonicalID(id) // before anything loads the entity: Linux file names are case-sensitive
	if (commit != "" || mr != "") && action != domain.ActionComplete {
		return fmt.Errorf("--commit/--mr are only allowed for complete, not %s", action)
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	if ref != "" { // F-0592: before the transition, so a typo leaves nothing half-done
		if _, err := gauntlet.ResolveRef(ctx.projDir, ref); err != nil {
			return err
		}
	}
	// F-0658: a checkout that is not the delivery reads the card's only branch.
	if ref == "" && action == domain.ActionComplete && !check {
		if f, err := store.LoadFeature(ctx.repoDir, id); err == nil {
			f.ID = id
			var base string
			if ref, base, err = app.DeliveryRef(ctx.repoDir, ctx.projDir, f); err != nil {
				return err
			} else if ref != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "reading the delivery of %s from %s: no commit from %s to HEAD cites it\n", id, ref, base)
			}
		}
	}
	// Delivery links (F-0179): resolved and validated before the transition so
	// a bad link never leaves a half-applied complete.
	var delivery *app.Delivery
	if commit != "" || mr != "" {
		d, err := app.ResolveDelivery(ctx.cfg, commit, mr)
		if err != nil {
			return err
		}
		// With a [delivery] forge, ask it for the PR (F-0355); a failure only
		// prints how to link it by hand.
		if line := app.DiscoverPR(ctx.cfg, ctx.projDir, id, &d); line != "" {
			fmt.Fprintln(cmd.ErrOrStderr(), line)
		}
		delivery = &d
	}
	// The approve rehearsal (F-0308 crit. 3) reads, never writes, so it comes
	// before the human gate: the agent that may not approve is exactly the one
	// that needs to know what still stops the human.
	if check {
		return runApproveCheck(cmd.OutOrStdout(), ctx, id)
	}
	// Approve is the start-of-flow human gate (F-0131 crit. 9): checked here,
	// in the CLI, rather than inside app.TransitionFeature — the server/UI path
	// is a human interaction by definition and carries no such check. Revert's
	// gate, only on undoing an acceptance (F-0712), depends on the card's state,
	// so app.TransitionFeature judges it under the lock.
	if action == domain.ActionApprove {
		if err := app.CheckApproveGate(ctx.repoDir, ctx.projDir, id); err != nil {
			return err
		}
		// The Gauntlet bar gate is not here: it lives in the shared transition
		// core so the UI enforces it too (F-0295), and --force never reaches it.
		// Open [ESCLARECER] markers mean the spec still has questions for the
		// human — the template's "none remaining before approve" rule as a gate,
		// not prose (F-0175 crit. 7). Same CLI-side placement as the human gate:
		// the UI path renders the markers as chips the human answers directly.
		if !force && !app.ReviewDecides(ctx.projDir, id) { // the review lists them itself (F-0810)
			if err := app.CheckOpenClarifications(ctx.repoDir, ctx.projDir, id); err != nil {
				return err
			}
			// A card with no tag, or no capability while the project curates a
			// taxonomy, is the agent's half-registration (F-0336): same
			// CLI-side placement, same --force escape, the core never refuses it.
			if err := app.CheckIncompleteCard(ctx.repoDir, ctx.projDir, id); err != nil {
				return err
			}
		}
	}
	transition := transitionFor(cmd, ctx, ref, file)
	out, err := transition(ctx.repoDir, ctx.projDir, id, action, by, reason, delivery, force)
	if err != nil {
		return err
	}
	// Parallel-implementation guard advisories (F-0257 crit. 4): same actor, no
	// session evidence — the start proceeds, the human gets told.
	for _, w := range out.Warnings {
		fmt.Fprintln(cmd.ErrOrStderr(), w)
	}
	var waits string
	if out.Risk != nil {
		f, _ := store.LoadFeature(ctx.repoDir, id)
		f.ID = id
		waits = app.RiskHeldWait(ctx.repoDir, f)
	}
	fmt.Fprintln(cmd.OutOrStdout(), transitionLine(action, out, waits))
	printMovedPendings(cmd.OutOrStdout(), out.Pendings)
	printMovedPendings(cmd.OutOrStdout(), out.Ideas)
	printMovedPendings(cmd.OutOrStdout(), out.Cascade) // the children it carried (T-0007)
	// Approving is accepting the proposed bar (F-0308 crit. 9): say which.
	if out.Bar != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "Accepted bar: %s\n", out.Bar)
	}
	if action == domain.ActionApprove {
		if err := printJudgeQuestionAccepted(cmd.OutOrStdout(), ctx, id, out); err != nil {
			return err
		}
	}
	// Starting a child pulls its ready ancestor epics into development too:
	// report them so the author sees the board moved without a second command.
	printPropagated(cmd, ctx, out.Propagated)
	if action == domain.ActionApprove {
		printApproveNextStep(cmd.OutOrStdout(), ctx, id, out)
	}
	if action == domain.ActionComplete {
		// The transition is the act that counts: a stamp that cannot be made
		// warns and the exit stays 0 (F-0402 crit. 3).
		if !noStamp {
			o, serr := stampCost(ctx, id, out.To == domain.StateDone)
			fmt.Fprintln(cmd.OutOrStdout(), completeStampLine(id, o, serr, out.To == domain.StateDone))
		}
		file.finish(cmd, ctx, id)
		if ref == "" { // with --ref the delivery is not this checkout
			printCompleteEnforces(cmd.OutOrStdout(), ctx)
		}
		printCompleteQuestions(cmd.OutOrStdout(), ctx.repoDir, ctx.projDir, id)
	}
	if action == domain.ActionStart {
		printStartNextStep(cmd, ctx, id)
	}
	// Completing the last alive child of an epic scaffolds the epic's result
	// (F-0214): point the author at it so the closure isn't left to be noticed
	// later — the complete gate still requires a real result before it fires.
	if out.EpicReadyToClose != "" {
		epic := out.EpicReadyToClose
		ef, _ := store.LoadFeature(ctx.repoDir, epic)
		fmt.Fprintf(cmd.OutOrStdout(), "↳ epic %s ready to close: fill in its result: %s\n", epic, pointAtCopies(ctx.projDir, ef, app.EditAndClose(epic, app.DocRef(ctx.projDir, ef, "result.md"))))
	}
	if out.EpicNotReady != "" { // every child concluded, criteria still open (B-0144)
		fmt.Fprintf(cmd.OutOrStdout(), "↳ epic %s is not ready to close: every child is concluded, but %d of its criteria are still open — 'cerne epic coverage %s' lists them; cite the child that proves each, or register the children still missing\n", out.EpicNotReady, out.EpicOpenCriteria, out.EpicNotReady)
	}
	if action == domain.ActionComplete {
		printCompleteNextStep(cmd.OutOrStdout(), ctx.repoDir, id, noStamp, ctx.cfg.Gates)
	}
	return nil
}

// printApproveNextStep points the author at what comes after an approve: the
// plan the start will charge, or the start itself when the card owes no plan
// (F-0779). A re-approval or a baseline record (F-0318) says so, and says the
// start is open only when its document gate would pass.
func printApproveNextStep(w io.Writer, ctx projCtx, id string, out app.TransitionOutcome) {
	switch {
	case out.Baseline:
		fmt.Fprintln(w, "Approval baseline recorded: the current spec is now the approved version.")
	case out.From == domain.StateApproved:
		fmt.Fprintln(w, "Approval renewed: the current spec is now the approved version.")
	}
	docs, err := app.FeatureDocSet(ctx.repoDir, ctx.projDir, id)
	switch {
	case out.From == domain.StateApproved && err == nil && domain.CheckGate(id, domain.ActionStart, docs) == nil:
		fmt.Fprintf(w, "Next step: 'cerne feature start %s' is open again.\n", id)
	case err == nil && !domain.NeedsPlan(id, docs.PlanWaived):
		if out.To != domain.StateApproved {
			return // a baseline of a card already in development
		}
		fmt.Fprintf(w, "Next step: 'cerne feature start %s'. No plan is required; 'cerne plan draft %s' writes one if you want it.\n", id, id)
	default:
		f, _ := store.LoadFeature(ctx.repoDir, id)
		fmt.Fprintf(w, "Next step: fill in the plan ('cerne plan draft %s' scaffolds it): %s, before 'cerne feature start'.\n", id, pointAtCopies(ctx.projDir, f, app.EditDoc(f, "plan.md")))
	}
}

// printPropagated names the epics a start pulled along, and why a marked one
// waited.
func printPropagated(cmd *cobra.Command, ctx projCtx, epics []string) {
	for _, epic := range epics {
		fmt.Fprintf(cmd.OutOrStdout(), "  ↳ epic %s started along with it (a child entered development)\n", epic)
		warnMarked(cmd.ErrOrStderr(), ctx, epic)
	}
}

// printStartNextStep is the moment-of-action guidance of a start, on stdout for
// every harness (F-0426). It never sends the work to the plan: the progress goes
// in the result (F-0803).
func printStartNextStep(cmd *cobra.Command, ctx projCtx, id string) {
	warnMarked(cmd.ErrOrStderr(), ctx, id)
	printTaskAdvice(cmd.OutOrStdout(), ctx, id) // a task has no approve check (T-0007)
	w := cmd.OutOrStdout()
	fmt.Fprintln(w, "Next step:")
	fmt.Fprintln(w, "  - before the code: consult the active notes (cerne note list, filter with --facet/--component) and cite the applicable conventions in the spec or the result")
	fmt.Fprintln(w, "  - mark each proving test with a comment `"+id+" crit. N` (a bug: `"+id+"`), or end an untested criterion with \"(manual verification)\" — complete refuses unmarked criteria")
	fmt.Fprintln(w, "  - keep progress real-time: gather evidence in result.md, cerne sync at each milestone")
	f, _ := store.LoadFeature(ctx.repoDir, id)
	fmt.Fprintf(w, "  - when done: fill in the result ('cerne result draft %s' scaffolds it): %s\n", id, pointAtCopies(ctx.projDir, f, app.EditDoc(f, "result.md")))
	printTaskIndex(w, ctx.projDir, ctx.repoDir, id, "", true) // E-0005 criterion 9: the session binds here
}

// printAcceptedBar says which bar and judge question an approve would accept.
func printAcceptedBar(w io.Writer, ctx projCtx, id string) error {
	bar, err := app.AcceptedBar(ctx.repoDir, id)
	if err != nil {
		return err
	}
	if bar == "" || !ctx.cfg.Gates.GauntletEnabled() { // light mode (F-0364): no bar is charged
		fmt.Fprintln(w, lightModeApprove)
		return nil
	}
	fmt.Fprintf(w, "Approving accepts its bar:\n  %s\n", bar)
	question, exempt, err := app.AcceptedJudgeQuestion(ctx.repoDir, id)
	if err != nil {
		return err
	}
	switch {
	case exempt:
		fmt.Fprintln(w, barExemptApprove)
	case question != "":
		fmt.Fprintf(w, "Approving accepts its judge question:\n  %s\n", question)
	}
	return nil
}

// printPlanKeyLine says in one line that [gates] plan lets the card being
// checked start with no plan (F-0797).
func printPlanKeyLine(w io.Writer, ctx projCtx, id string) {
	spec, err := os.ReadFile(app.FeatureDocPath(ctx.repoDir, id, "spec.md"))
	if err == nil && lint.PlanKeyWaives(ctx.repoDir, id, spec, ctx.cfg.Gates) {
		fmt.Fprintln(w, "gates.plan = advanced: this standard feature starts without a plan.")
	}
}

// printLightLevel says in one line what the light level of the spec being
// checked leaves out (F-0779), so the person knows what approving accepts. An
// unreadable spec says nothing: the check's impediments speak.
func printLightLevel(w io.Writer, ctx projCtx, id string) {
	printPlanKeyLine(w, ctx, id) // a standard card's counterpart (F-0797)
	spec, err := os.ReadFile(app.FeatureDocPath(ctx.repoDir, id, "spec.md"))
	if level, _ := doccheck.SpecLevel(spec); err != nil || level != "leve" || domain.IsEpicID(id) {
		return
	}
	plan, gauntlet := "", ""
	if domain.NeedsPlan(id, false) {
		plan = "this card with no plan required, and "
	}
	if doccheck.BarNamed(spec) {
		gauntlet = ", plus Gauntlet for its named bar"
	}
	fmt.Fprintf(w, "Light level: approving accepts %sa result born with only the Result and Acceptance sections%s.\n", plan, gauntlet)
}

// printCompleteNextStep ends a complete with the one block of what stays
// outside cerne (F-0402 crit. 5): the cost stamp when --no-stamp skipped it,
// the human accept, and the delivery line when the feature carries a link
// (--mr, the forge's PR or one recorded before).
func printCompleteNextStep(w io.Writer, repoDir, id string, noStamp bool, gates project.GatesConfig) {
	fmt.Fprintln(w, "Next step:")
	f, err := store.LoadFeature(repoDir, id)
	// A card the automatic accept carried to done refuses the stamp (B-0090).
	if noStamp && !(err == nil && f.State == domain.StateDone) {
		fmt.Fprintf(w, "  - record its token cost: cerne cost %s --stamp, before the human accept (F-0309)\n", id)
	}
	// B-0070: the link 'cerne next' asks for comes before the accept, or the
	// card closes with no PR on it. An epic has none to link (F-0598).
	epic := false
	if err == nil {
		all, _ := store.LoadAllFeatures(repoDir)
		epic = lint.IsEpic(id, all)
		if owed := app.DeliveryOwed(f, epic); owed != "" {
			fmt.Fprintf(w, "  - record the delivery PR: %s (next time, 'cerne feature complete %s --mr <url>' records it in the same command)\n", owed, id)
		}
	}
	task := err == nil && strings.HasPrefix(id, "T-") && f.Parent != ""
	// A card the gate carried to done (auto, or risk: F-0516) owes no accept.
	done := err == nil && f.State == domain.StateDone
	// Under the merge gate (or the delivery the risk gate holds) the human's
	// act is the merge, and the wait records it (F-0607).
	merge := err == nil && gates.AcceptsOnMerge() && !epic && !task && !done
	switch {
	case merge:
		fmt.Fprintln(w, "  - human merge: a person merges the PR into the default branch; that merge is the acceptance, and an agent never merges it")
	case done && f.AcceptedVia == project.GateRisk:
		fmt.Fprintln(w, "  - accepted as low risk: a person merges the PR when they choose; an agent never merges it")
	case done:
	case task:
		// A task rides its parent's accept (T-0007): one human act for all.
		fmt.Fprintf(w, "  - human accept: %s is accepted along with its parent: cerne feature accept %s\n", id, f.Parent)
	default:
		fmt.Fprintf(w, "  - human accept: cerne feature accept %s (or drag the card to Done)\n", id)
	}
	if err == nil {
		if line := app.DeliveryLine(f, true); line != "" {
			if len(f.DeliveryMRs()) > 0 {
				line += " — mark it ready for review now: human review starts on Ready, not after CI"
			}
			fmt.Fprintf(w, "  - %s\n", line)
		}
	}
	if merge && hooks.Unattended() {
		fmt.Fprintf(w, "  - to record the acceptance on the merge: %s; after the merge run 'cerne feature accept %s --merged'\n", hooks.NoWait, id)
	} else if merge {
		fmt.Fprintf(w, "  - to record the acceptance on the merge: %s, leave '%s' running in the background before you stop (each round asks the forge and records the merge); otherwise stop, and after the merge run 'cerne feature accept %s --merged'\n", waitWhen, app.WaitDoneCommand(id), id)
	} else if !task && !done { // last: it is what the agent does right before it stops (F-0460)
		fmt.Fprintln(w, waitStep(id, domain.StateDone))
	}
}

// errCheckImpediments is the non-zero exit of an approve --check whose list
// is not empty — hard impediments, or only open clarifications for a human.
var errCheckImpediments error = classed{"approve check found impediments", app.ErrFindings}

// barForms are the three literal bar forms (cerne-authoring skill, F-0270),
// taught by the check instead of every refusal (F-0308 crit. 11). The prose
// is English; the forms are text written inside the spec, so they follow the
// project's documentation language (N-0068, F-0418).
var barForms = map[doclang.Lang]string{
	doclang.PT: `The spec's Verificação section needs one of these literal forms:
  Barra: <referência nomeada + acesso (URL, comando ou arquivo que um crítico abre)>
  Barra: não aplicável (<justificativa de 1 linha>) — padrão alternativo: <teste/benchmark/invariante>
  Barra: dispensada por decisão humana (<citação curta da fala que dispensou>)
or, to ask for the critic and no judge:
  Barra: só o crítico (<motivo>)
`,
	doclang.EN: `The spec's Verification section needs one of these literal forms:
  Bar: <named reference + access (URL, command or file a critic opens)>
  Bar: not applicable (<one-line justification>) — alternative standard: <test/benchmark/invariant>
  Bar: waived by human decision (<short quote of the words that waived it>)
or, to ask for the critic and no judge:
  Bar: critic only (<reason>)
`,
}

// lightModeApprove replaces the accepted-bar line when the project runs
// without the Gauntlet (F-0364): a ready spec then has no bar to accept.
const lightModeApprove = `light mode: no Gauntlet bar or judge question is charged ([gates] gauntlet = "off" in .cernerc)`

// barExemptApprove says why a bar that is "não aplicável" or waived owes no
// judge question (F-0381).
const barExemptApprove = "bar not applicable/waived: no judge question is charged"

// judgeQuestionForms are the accepted forms of the question line, taught by
// the check like the bar's three (F-0381), per documentation language like
// them (F-0418).
var judgeQuestionForms = map[doclang.Lang]string{
	doclang.PT: `Under the bar, in the spec's Verificação section, one line:
  Pergunta ao juiz: <a pergunta que o juiz cego responde>
  Question for the judge: <the question the blind judge answers>
`,
	doclang.EN: `Under the bar, in the spec's Verification section, one line:
  Question for the judge: <the question the blind judge answers>
`,
}

// printJudgeQuestionAccepted ends an approve's confirmation with what the
// approve accepted beside the bar, or why no question was charged (F-0381).
func printJudgeQuestionAccepted(w io.Writer, ctx projCtx, id string, out app.TransitionOutcome) error {
	switch {
	case !ctx.cfg.Gates.GauntletEnabled():
		fmt.Fprintln(w, lightModeApprove)
	case out.JudgeQuestion != "":
		fmt.Fprintf(w, "Accepted judge question: %s\n", out.JudgeQuestion)
	case out.Bar != "":
		if _, exempt, err := app.AcceptedJudgeQuestion(ctx.repoDir, id); err != nil {
			return err
		} else if exempt {
			fmt.Fprintln(w, barExemptApprove)
		}
	}
	return nil
}

// runApproveCheck prints every impediment to approving id and returns
// errCheckImpediments while the list is not empty (crit. 3). Hard impediments
// and the card's (F-0336) are the agent's to fix; open clarifications are questions for the human
// (F-0175), never for the agent to answer — so with only those left the check
// says there is no hard impediment and shows the bar the approve would accept.
// It only reads the backend clone.
func runApproveCheck(w io.Writer, ctx projCtx, id string) error {
	imps, err := app.ApproveReadiness(ctx.repoDir, ctx.projDir, id)
	if err != nil {
		return err
	}
	// Open clarifications are the human's; everything else is the agent's to
	// fix — the hard ones and the card's (F-0336), soft as they are.
	var agent, soft []app.ApproveImpediment
	hard := 0
	for _, im := range imps {
		if im.Hard {
			hard++
		}
		if im.Code == app.ImpedimentOpenClarification {
			soft = append(soft, im)
		} else {
			agent = append(agent, im)
		}
	}
	if len(agent) > 0 {
		fmt.Fprintf(w, "Check: %s is not approvable yet — %d impediment(s) (nothing approved, nothing written):\n", id, len(imps))
		barProblem, questionProblem := false, false
		for _, im := range imps {
			suffix := ""
			switch {
			case im.Code == app.ImpedimentOpenClarification:
				suffix = " (for a human to answer; the CLI approve refuses it without --force, the UI does not)"
			case !im.Hard:
				suffix = " (yours to fix; the CLI approve refuses it without --force, the UI does not)"
			}
			fmt.Fprintf(w, "  - %s: %s%s\n", im.Code, im.Message, suffix)
			barProblem = barProblem || im.Code == app.ImpedimentBarMissing || im.Code == app.ImpedimentBarMalformed
			questionProblem = questionProblem || im.Code == app.ImpedimentJudgeQuestionMissing || im.Code == app.ImpedimentJudgeQuestionMisplaced
		}
		lang := store.DocsLanguage(ctx.repoDir)
		if barProblem {
			fmt.Fprint(w, "\n"+barForms[lang])
		}
		if questionProblem {
			fmt.Fprint(w, "\n"+judgeQuestionForms[lang])
		}
		if hard > 0 {
			fmt.Fprintf(w, "The check reads the backend: edit the spec (.docs/current/features/%s-*/spec.md), 'cerne push', and check again.\n", id)
		}
		if len(agent) > hard {
			fmt.Fprintln(w, "Complete the card with the commands above, then check again.")
		}
	} else {
		head := "is approvable"
		if len(soft) > 0 {
			head = "has no hard impediment"
		}
		fmt.Fprintf(w, "Check: %s %s (nothing approved, nothing written).\n", id, head)
		// F-0318 crit. 14: approved before the copy existed — the approve records it.
		if f, err := store.LoadFeature(ctx.repoDir, id); err == nil && app.ApprovalBaselineMissing(ctx.repoDir, f) {
			fmt.Fprintf(w, "No approved version is recorded for %s yet: approving records the current spec as its approved version (the baseline later edits are compared with).\n", id)
		}
		if len(soft) > 0 {
			fmt.Fprintf(w, "%d open clarification(s) for a human to answer — the CLI approve refuses them without --force; the UI does not:\n", len(soft))
			for _, im := range soft {
				fmt.Fprintf(w, "  - %s: %s\n", im.Code, im.Message)
			}
		}
		if err := printAcceptedBar(w, ctx, id); err != nil {
			return err
		}
	}
	printSpecNotes(w, ctx, id)
	// Warnings never count as impediments (F-0353): the exit code ignores them.
	warnings, err := app.ApproveWarnings(ctx.repoDir, ctx.projDir, id)
	if err != nil {
		return err
	}
	if len(warnings) > 0 {
		fmt.Fprintln(w, "Warnings (they do not block the approve):")
		for _, msg := range warnings {
			fmt.Fprintf(w, "  - %s\n", msg)
		}
	}
	// Advice never refuses either (F-0390): the exit code ignores it.
	if advice := app.ApproveAdvices(ctx.repoDir, ctx.projDir, id); len(advice) > 0 {
		fmt.Fprintln(w, "Advice (it never blocks the approve):")
		for _, a := range advice {
			fmt.Fprintf(w, "  - %s: %s\n", a.Code, a.Message)
		}
	}
	if len(soft) > 0 {
		fmt.Fprintf(w, "Do not answer them yourself: leave the questions for the human, with the approve request: 'cerne clarify list %s'.\n", id)
	}
	if len(imps) > 0 {
		return checkImpedimentsEnd(w, ctx, id, len(imps), hard)
	}
	printCheckNext(w, ctx, id)
	return nil
}

// printCheckNext ends an approve --check with no impediment: who approves, or
// the check a candidate bug gets (F-0789).
func printCheckNext(w io.Writer, ctx projCtx, id string) {
	if st, ok := printReviewNext(w, ctx, id, "Next: ", "run: "); ok {
		if st.Actor == app.ActorHuman && !hooks.Unattended() {
			fmt.Fprintf(w, "Then, %s, leave 'cerne feature wait %s --for approved' running in the background before you stop; otherwise just stop.\n", waitWhen, id)
		}
		return
	}
	if printBugCheckNext(w, ctx, id) {
		return
	}
	if f, err := store.LoadFeature(ctx.repoDir, id); err == nil {
		if nothingToApprove(ctx.repoDir, f) { // born approved, listed for its card (B-0192)
			fmt.Fprintf(w, "Next: cerne feature start %s\n", id)
			return
		}
		if way := app.ClosedParentWay(ctx.repoDir, f); way != "" {
			fmt.Fprintf(w, "Next: %s.\n", way)
			return
		}
		if parent := app.ApprovalCarrier(ctx.repoDir, f); parent != "" {
			fmt.Fprintf(w, "%s is approved along with %s.\n", id, parent)
			id = parent
		}
	}
	if app.CheckHumanGate(ctx.cfg.Gates.ApproveGate()) != nil {
		fmt.Fprintf(w, "Next: ask a human to run 'cerne feature approve %s'.\n", id)
		if hooks.Unattended() {
			fmt.Fprintf(w, "Then: %s.\n", hooks.NoWait)
		} else {
			fmt.Fprintf(w, "Then, %s, leave 'cerne feature wait %s --for approved' running in the background before you stop; otherwise just stop.\n", waitWhen, id)
		}
	} else {
		fmt.Fprintf(w, "Next: cerne feature approve %s\n", id)
	}
}

// nothingToApprove reports an approved card whose recorded approval stands.
func nothingToApprove(repoDir string, f store.Feature) bool {
	stale, _, _ := lint.SpecChangedAfterApproval(repoDir, f)
	return f.State == domain.StateApproved && !stale && !app.ApprovalBaselineMissing(repoDir, f)
}

// printApproveReadiness ends a spec write with the candidate's approve
// readiness in one line (F-0308 crit. 5): approvable with the bar it would
// accept, or the impediment codes and the check that details them. Past
// candidacy (a task is born approved) there is nothing to approve: it prints
// nothing — unless the write staled the approval (F-0318), whose re-approve
// has the same readiness. An approval with no baseline yet is not staled by a
// write, so it stays silent too. It returns the impediments it read, for the
// next-step block that follows a card's birth (F-0426).
func printApproveReadiness(w io.Writer, repoDir, projDir, id string) []app.ApproveImpediment {
	// An approved card whose approval stands has nothing to say about approving,
	// and one with no baseline is not staled by a write, so it stays silent too.
	if f, err := store.LoadFeature(repoDir, id); err == nil && (app.ApprovalBaselineMissing(repoDir, f) || nothingToApprove(repoDir, f)) {
		return nil
	}
	imps, err := app.ApproveReadiness(repoDir, projDir, id)
	if errors.Is(err, domain.ErrInvalidTransition) {
		return nil
	}
	if err != nil {
		fmt.Fprintf(w, "Approve readiness: unknown (%v)\n", err)
		return nil
	}
	if len(imps) == 0 {
		bar, err := app.AcceptedBar(repoDir, id)
		if err != nil {
			fmt.Fprintf(w, "Approve readiness: unknown (%v)\n", err)
			return imps
		}
		if bar == "" {
			fmt.Fprintln(w, "Approve readiness: approvable — "+lightModeApprove)
			return imps
		}
		fmt.Fprintf(w, "Approve readiness: approvable — approving accepts %s\n", bar)
		return imps
	}
	var codes []string
	agent := false // anything but an open clarification is the agent's to fix (F-0336)
	for _, im := range imps {
		agent = agent || im.Code != app.ImpedimentOpenClarification
		if !slices.Contains(codes, im.Code) {
			codes = append(codes, im.Code)
		}
	}
	verdict := "not approvable — " + strings.Join(codes, ", ")
	if !agent {
		// Only open clarifications: questions for a human, not the agent (F-0175).
		verdict = "no hard impediment — open-clarification pending for a human"
	}
	fmt.Fprintf(w, "Approve readiness: %s; details: 'cerne feature approve %s --check'\n", verdict, id)
	return imps
}

// printNewCardNextStep ends a candidate's birth with the moment-of-action
// guidance (F-0426): complete the card before any code, check it, ask a human
// to approve and stop. It rides the command's stdout, the one channel every
// harness delivers, and names only what the card still lacks: the spec when it
// was seeded from --context, the tags when an axis is empty, the capability
// when the check says the project's taxonomy wants one. The approve line names
// the bar form the agent proposed, in the project's language (F-0418), unless
// the project runs light mode. Past candidacy (a task is born approved) there
// is nothing to approve, so it prints nothing.
func printNewCardNextStep(w io.Writer, ctx projCtx, f store.Feature, seeded bool, related relatedShown, imps []app.ApproveImpediment) {
	if f.State != domain.StateCandidate {
		return
	}
	fmt.Fprintln(w, "Next step:")
	fmt.Fprintln(w, "  - complete the card now, in this same turn, before any code")
	if seeded {
		renewNow()
		get := ""
		if app.PullFirst(ctx.projDir, app.DocRef(ctx.projDir, f, "spec.md")) != "" {
			get = "cerne pull, "
		}
		fmt.Fprintf(w, "  - write the real spec: %sfill .docs/current/features/%s-*/spec.md, cerne push\n", get, f.ID)
	}
	if len(f.Facets) == 0 || len(f.Components) == 0 {
		fmt.Fprintf(w, "  - tag it: cerne feature retag %s --facet <f> --component <c>\n", f.ID)
	}
	if slices.ContainsFunc(imps, func(im app.ApproveImpediment) bool { return im.Code == app.ImpedimentCapabilityMissing }) {
		fmt.Fprintf(w, "  - link its capability: cerne feature capability %s C-… (pick one in 'cerne capability list --tree')\n", f.ID)
	}
	if related.ideas {
		fmt.Fprintln(w, "  - read the candidate ideas and pendings above: show the human only the ones about this same problem, and link only the ones they confirm")
	}
	if related.leftOut {
		fmt.Fprintln(w, "  - if this card reopens one of the exclusions above, cite that feature in the spec's Problem ([[F-NNNN]]) and say what changed since")
	}
	fmt.Fprintf(w, "  - run 'cerne feature approve %s --check' and fix every impediment it lists except open clarifications, which go to the human with the approve request\n", f.ID)
	accepts := ""
	if ctx.cfg.Gates.GauntletEnabled() {
		accepts = fmt.Sprintf(" (approving accepts the `%s:` line you proposed)", doclang.Display(doclang.BarLabel, store.DocsLanguage(ctx.repoDir)))
	}
	if parent := app.ApprovalCarrier(ctx.repoDir, f); parent != "" && ctx.cfg.Gates.ApproveGate() != project.GateReview { // F-0804: never the task alone
		fmt.Fprintf(w, "  - human approve: ask a human to run 'cerne feature approve %s', which approves %s along%s once its check passes (an open clarification leaves it behind: get it answered first), and stop — an agent does not approve its own spec and does not implement an unapproved task\n", parent, f.ID, accepts)
		fmt.Fprintln(w, waitStep(parent, domain.StateApproved))
		return
	}
	printApprovalAsk(w, ctx, f, accepts)
}

// waitStep is the line that teaches the background wait at a human gate
// (F-0460): only where the harness wakes the agent; the gate stays human.
func waitStep(id string, st domain.FeatureState) string {
	if hooks.Unattended() {
		return "  - " + hooks.NoWait
	}
	return fmt.Sprintf("  - to be woken when they do: %s, leave 'cerne feature wait %s --for %s' running in the background before you stop; otherwise just stop", waitWhen, id, st)
}

// waitWhen is the harness condition of the background wait (F-0460).
const waitWhen = "if your harness wakes you when a background command ends"
