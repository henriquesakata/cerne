package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/verbs"
)

func newFeatureCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "feature",
		Short: "Create and manage features in the backend",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(newFeatureNewCmd(&dir))
	cmd.AddCommand(verbs.MarkChat(newFeatureListCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newFeatureRetagCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newFeatureSetCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newFeatureReparentCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newFeatureCapabilityCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newFeatureRenameCmd(&dir)))
	cmd.AddCommand(newFeatureSpecCmd(&dir))
	cmd.AddCommand(verbs.MarkLocal(newFeatureAmendCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newFeatureMirrorCmd(&dir)))
	cmd.AddCommand(newTransitionCmds(&dir)...)
	cmd.AddCommand(newFeatureDeliverCmd(&dir))
	cmd.AddCommand(newFeatureAcceptCmd(&dir))
	cmd.AddCommand(newFeatureFeedbackCmd(&dir))
	cmd.AddCommand(newFeatureLearningsCmd(&dir))
	cmd.AddCommand(verbs.MarkLocal(newFeatureWaitCmd(&dir))) // blocks for hours: never the chat's (F-0460)
	cmd.AddCommand(verbs.MarkChat(newErrataCmd(&dir)))
	return cmd
}

// errFeatureContextRequired is the hard creation gate (F-0120): a candidate
// born as title-only loses its creation context the moment the session that
// minted it is gone, so the CLI refuses it and teaches the minimal path.
var errFeatureContextRequired = errors.New(
	"feature has no context: pass at least --context \"<1-3 sentences on why>\", or the full spec via --file <spec.md>/stdin")

func newFeatureNewCmd(dir *string) *cobra.Command {
	var module, parent, fixes, facet, component, file, context, owner, priority, onBehalf, capability string
	var force bool
	cmd := &cobra.Command{
		Use:   "new [title]",
		Short: "Create a feature in candidate state",
		Long: "Use it for a result a person approves beforehand and accepts afterwards, whether or not it changes the product. " +
			"Creates the candidate with its context already captured: --file/stdin brings the full spec (one-shot, " +
			"nothing to fill in later) and --context seeds the draft's Problem section with why it was created. " +
			"Without one of the two, creation is refused — the title alone does not survive the session that minted it. The title argument may be omitted when the body (--file or stdin) opens with a `# ` heading: that heading becomes the title.",
		Example: "  # register the candidate with the why captured (minimum)\n" +
			"  cerne feature new \"<title>\" --context \"<1-3 sentences on why>\" [--module <m>] [--parent F-NNNN]\n" +
			"  # or with the full spec already (one-shot)\n" +
			"  cerne feature new \"<title>\" --file spec.md\n" +
			"  cerne pull\n" + lifecycleSeq,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFeatureNew(cmd, *dir, args, module, parent, fixes, facet, component, file, context, force, owner, priority, onBehalf, capability)
		},
	}
	cmd.Flags().StringVar(&module, "module", "", "module the feature belongs to")
	cmd.Flags().StringVar(&parent, "parent", "", "parent feature ID (the epic this one decomposes)")
	cmd.Flags().StringVar(&fixes, "fixes", "", "feature ID whose delivered defect this one fixes (F-0321)")
	cmd.Flags().StringVar(&facet, "facet", "", "facets (CSV; closed set: infra,code,data,process,auth)")
	cmd.Flags().StringVar(&component, "component", "", "components (CSV; subsystem/tool, e.g. gitback,materialize)")
	cmd.Flags().StringVar(&file, "file", "", "file with the full spec body (defaults to piped stdin)")
	cmd.Flags().StringVar(&context, "context", "", "creation context (1-3 sentences) seeded into the spec's Problem section")
	cmd.Flags().BoolVar(&force, "force", false, "bypass the duplicate-registration guard (F-0147) for a consciously distinct problem, and accept a component near an existing one (E-0005; check 'cerne tags' first)")
	cmd.Flags().StringVar(&owner, "owner", "", "responsible handle (free text, F-0204)")
	cmd.Flags().StringVar(&priority, "priority", "", "priority (closed set: p0,p1,p2,p3, F-0204)")
	cmd.Flags().StringVar(&onBehalf, "on-behalf", "", onBehalfHelp)
	addOriginFlag(cmd)
	addLinkFlag(cmd)
	cmd.Flags().StringVar(&capability, "capability", "", "capability nodes to link at birth (CSV of C- ids; validated before anything is written, one commit)")
	addHoldFlag(cmd)
	return verbs.MarkChatTool(cmd)
}

// onBehalfHelp is the --on-behalf flag text shared by feature/epic/task new (T-0005).
const onBehalfHelp = "quote of the human's request when an agent creates this for them: records origin human and the quote on the creation event"

// addOriginFlag registers --origin on the four `new` commands (B-0086): the
// agent's own idea, as opposed to --on-behalf with a human's words.
func addOriginFlag(cmd *cobra.Command) {
	cmd.Flags().String("origin", "", "set to agent when the idea is yours; in an agent shell a new card needs this or --on-behalf, not both (B-0086)")
}

// addLinkFlag registers --link on the four `new` commands (F-0647): the ideas
// and pendings the card carries, linked in the commit that creates it.
func addLinkFlag(cmd *cobra.Command) {
	cmd.Flags().String("link", "", "ideas (I-) and pendings (P-) this card carries, linked at birth in the same commit (CSV; see the related list a creation prints)")
}

// inChat reports that the command runs for the Backlog chat: the verb executor
// stamps CERNE_ORIGIN=chat, the claude-cli provider llm.DenyLifecycleEnv.
func inChat() bool {
	return os.Getenv("CERNE_ORIGIN") == "chat" || os.Getenv(llm.DenyLifecycleEnv) != ""
}

// errChatLink refuses --link in the Backlog chat (F-0647): linking an idea or a
// pending is a local verb there, as 'idea link' and 'pending link' are.
var errChatLink = errors.New("linking an idea or a pending is a local verb: run the creation without --link and link from the terminal")

// checkChatLink refuses a non-empty --link when the command runs for the chat.
func checkChatLink(cmd *cobra.Command) error {
	if v, _ := cmd.Flags().GetString("link"); strings.TrimSpace(v) != "" && inChat() {
		return errChatLink
	}
	return nil
}

// checkOriginChoice is app.CheckOriginChoice with the Backlog chat's two
// channels exempt: the verb executor stamps CERNE_ORIGIN=chat, the claude-cli
// provider stamps llm.DenyLifecycleEnv. A human is in that conversation.
// It returns the value to hand the create function: an explicit --origin agent
// becomes app.AgentOrigin, so the card is born agent in any shell.
func checkOriginChoice(cmd *cobra.Command, onBehalf string) (string, error) {
	v, _ := cmd.Flags().GetString("origin")
	if err := app.CheckOriginChoice(onBehalf, v, inChat()); err != nil {
		return "", err
	}
	if v == "agent" {
		return app.AgentOrigin, nil
	}
	return onBehalf, nil
}

func runFeatureNew(cmd *cobra.Command, dir string, args []string, module, parent, fixes, facet, component, file, context string, force bool, owner, priority, onBehalf, capability string) error {
	return runFeatureLikeNew(cmd, dir, args, module, parent, facet, component, file, context, force, owner, priority, onBehalf, capability, "F", fixes)
}

func newFeatureSpecCmd(dir *string) *cobra.Command {
	var file, base string
	cmd := &cobra.Command{
		Use:   "spec <id>",
		Short: "Rewrite a candidate's or an approved feature's spec from a file or stdin",
		Long: "Replaces the whole spec.md of a candidate or an approved feature — the same gated write the Backlog " +
			"chat performs on confirmation (F-0256), now reachable from the CLI so an agent can update a feature it did " +
			"not just create. Touches the document only: no state transition, no retitle. On an approved feature a spec " +
			"that differs from the approved one stales the approval: 'cerne feature start' is refused until it is " +
			"approved again (F-0318). Past approval it is refused.\n" +
			"A draft that would erase what someone else wrote after the version it started from (--base, else the " +
			"cerne_base line 'cerne show <id> --doc spec' put in it) is refused, showing those lines: bring them into " +
			"the draft, or name the current version with --base to replace them.\n" +
			"When the two edits do not cross, the refusal also offers --merge <current version>: it stores the draft " +
			"together with what changed since it started, and lists the lines it brought in.",
		Example: "  cerne feature spec F-0001 --file spec.md\n" +
			"  cat spec.md | cerne feature spec F-0001",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFeatureSpec(cmd, *dir, args[0], file, base)
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "file with the full spec body (defaults to piped stdin)")
	cmd.Flags().StringVar(&base, "base", "", baseHelp)
	addMergeFlag(cmd)
	return verbs.MarkChatTool(cmd)
}

func runFeatureSpec(cmd *cobra.Command, dir, id, file, base string) error {
	body, err := readOptionalBody(cmd, file)
	if err != nil {
		return err
	}
	if strings.TrimSpace(body) == "" {
		return missingInput("empty spec body: pass the full spec via --file <spec.md> or on stdin")
	}
	from, err := draftBase(cmd, base, body)
	if err != nil {
		return err
	}
	if inChat() && from.Merge != "" {
		return errMergeInChat
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	fromDocs(from, ctx.projDir, file)
	var checked []*app.DraftBase
	if !inChat() { // the chat writes as it did: it took no draft from a file (F-0714)
		checked = append(checked, from)
	}
	f, changed, err := app.UpdateCandidateSpec(ctx.repoDir, ctx.projDir, id, body, checked...)
	if err != nil {
		return err
	}
	if !changed {
		fmt.Fprintf(cmd.OutOrStdout(), "%s spec unchanged — nothing to update.\n", f.ID)
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "✓ %s spec updated (%s) — already synced. Run 'cerne pull' to materialize it locally.\n", f.ID, f.State)
		printMerge(cmd.OutOrStdout(), from, f.ID, "spec")
	}
	printDraftWarning(cmd.OutOrStdout(), from)
	if stale, _, _ := lint.SpecChangedAfterApproval(ctx.repoDir, f); stale {
		fmt.Fprintln(cmd.OutOrStdout(), approvalStaleLine(f.ID))
	}
	printApproveReadiness(cmd.OutOrStdout(), ctx.repoDir, ctx.projDir, f.ID)
	return nil
}

func newFeatureAmendCmd(dir *string) *cobra.Command {
	var file, reason, doc, base string
	var force bool
	cmd := &cobra.Command{
		Use:   "amend <id>",
		Short: "Replace a feature document with a reason: the result before the accept, or the spec/plan while approved or in development",
		Long: "Replaces a whole feature document, with the reason on the feature.doc_edited event. Three forms:\n" +
			"  --doc result (default): the result.md of an IMPLEMENTED feature — the correction window between " +
			"'complete' and the human 'accept' (F-0305); the new result must pass the result checks (evidence per " +
			"criterion, Gauntlet record).\n" +
			"  --doc spec | --doc plan: the spec or plan of an APPROVED or IN-DEVELOPMENT feature (F-0338). Write the " +
			"amendment into the criterion or task it changes — a body with an appended amendment section is refused. " +
			"The replaced text stays readable as a revision ('cerne show <id> --doc <doc> --rev N'); amending an " +
			"approved spec stales the approval until it is approved again; in development the amend takes effect at once, " +
			"with no re-approval. The spec/plan amend is refused when another session or actor has active work on the " +
			"card or on a live child: it lists who is on it, what the amend causes in that state and what was written " +
			"against the current text — confirm with them, then --force to amend anyway (recorded as guard: forced). " +
			"A same-actor work with no session bound on this machine only warns.\n" +
			"All three forms refuse a draft that would erase what someone else wrote after the version it started from " +
			"(--base, else the cerne_base line 'cerne show' put in it, else the .docs/ copy's): the refusal shows those " +
			"lines. Bring them into the draft, or name the current version with --base to replace them; --force does not " +
			"skip this. When the two edits do not cross, the refusal also offers --merge <current version>: it stores " +
			"the draft together with what changed since it started, and lists the lines it brought in; --force does " +
			"not stand for it, nor it for --force.\n" +
			"Start from the stored text: 'cerne show <id> --doc <doc> > <doc>.md'. Before the approve a spec is a " +
			"draft (pull/push); anything else is corrected with 'cerne feature errata'.",
		Example: "  cerne feature amend F-0001 --file result.md --reason \"criterion 2 had no evidence\"\n" +
			"  cerne feature amend F-0001 --doc spec --file spec.md --reason \"<why>\"\n" +
			"  cat plan.md | cerne feature amend F-0001 --doc plan --reason \"<why>\"",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFeatureAmend(cmd, *dir, args[0], doc, file, reason, base, force)
		},
	}
	cmd.Flags().StringVar(&doc, "doc", "result", "document to amend: result|spec|plan")
	cmd.Flags().BoolVar(&force, "force", false, "spec/plan: amend even though another session or actor has active work on the card")
	cmd.Flags().StringVar(&file, "file", "", "file with the full document body (defaults to piped stdin)")
	cmd.Flags().StringVar(&reason, "reason", "", "why the document is amended (required; recorded on the event)")
	cmd.Flags().StringVar(&base, "base", "", baseHelp)
	addMergeFlag(cmd)
	return cmd
}

func runFeatureAmend(cmd *cobra.Command, dir, id, doc, file, reason, base string, force bool) error {
	body, err := readOptionalBody(cmd, file)
	if err != nil {
		return err
	}
	from, err := draftBase(cmd, base, body)
	if err != nil {
		return err
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	fromDocs(from, ctx.projDir, file)
	if doc != "result" {
		f, rev, changed, notes, err := app.AmendFeatureDoc(ctx.repoDir, ctx.projDir, id, doc, body, reason, force, from)
		if err != nil {
			return err
		}
		if !changed {
			fmt.Fprintf(cmd.OutOrStdout(), "%s %s unchanged — nothing to amend.\n", f.ID, doc)
			return nil
		}
		fmt.Fprintf(cmd.OutOrStdout(), "✓ %s %s amended (%s) — revision %d keeps the previous text: 'cerne show %s --doc %s --rev %d'. Run 'cerne pull' to refresh .docs/.\n",
			f.ID, doc, f.State, rev, f.ID, doc, rev)
		printMerge(cmd.OutOrStdout(), from, f.ID, doc)
		printDraftWarning(cmd.OutOrStdout(), from)
		for _, n := range notes {
			fmt.Fprintln(cmd.OutOrStdout(), n)
		}
		return nil
	}
	f, changed, err := app.AmendFeatureResultFromDraft(ctx.repoDir, ctx.projDir, id, body, reason, from)
	if err != nil {
		return err
	}
	if !changed {
		fmt.Fprintf(cmd.OutOrStdout(), "%s result unchanged — nothing to amend.\n", f.ID)
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "✓ %s result amended (%s) — already synced. Read it with 'cerne show %s --doc result'.\n", f.ID, f.State, f.ID)
		printMerge(cmd.OutOrStdout(), from, f.ID, "result")
	}
	printDraftWarning(cmd.OutOrStdout(), from)
	// An amend read from the .docs/ copy leaves that copy behind: push refuses it
	// until it is removed, so say so (F-0307).
	if abs, err := filepath.Abs(file); file != "" && err == nil {
		if rel, err := filepath.Rel(filepath.Join(ctx.projDir, ".docs"), abs); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			fmt.Fprintf(cmd.OutOrStdout(), "Next: remove .docs/%s now — the local copy keeps blocking 'cerne push' until it is gone.\n", filepath.ToSlash(rel))
		}
	}
	return nil
}

func newFeatureRetagCmd(dir *string) *cobra.Command {
	var facet, component string
	var force bool
	cmd := &cobra.Command{
		Use:   "retag <id>",
		Short: "Redefine a feature's tags (facet/component)",
		Long: "Sets or replaces a feature's tag axes without touching the lifecycle — preserves state, " +
			"module, epic and docs. Changes only the axis passed: 'retag F-0001 --component gitback' keeps the facets; " +
			"'--facet \"\"' clears the facets. A facet outside the closed set (infra,code,data,process,auth) is rejected. " +
			"Applies in any state, closed ones included: a closed feature changes only its tags, its body only by erratum.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFeatureRetag(cmd, *dir, args[0], facet, component,
				cmd.Flags().Changed("facet"), cmd.Flags().Changed("component"), force)
		},
	}
	cmd.Flags().StringVar(&facet, "facet", "", "new facets (CSV; closed set) — empty clears")
	cmd.Flags().StringVar(&component, "component", "", "new components (CSV) — empty clears")
	cmd.Flags().BoolVar(&force, "force", false, forceComponentHelp)
	return cmd
}

func runFeatureRetag(cmd *cobra.Command, dir, id, facet, component string, setFacets, setComponents, force bool) error {
	if !setFacets && !setComponents {
		return fmt.Errorf("pass at least --facet or --component")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	notice := componentNotice(cmd, ctx.repoDir, component)
	f, err := app.RetagFeature(ctx.repoDir, ctx.projDir, id,
		splitInforms(facet), splitInforms(component), setFacets, setComponents, force)
	if err != nil {
		return err
	}
	notice()
	fmt.Fprintf(cmd.OutOrStdout(), "%s retagged — facets: [%s] · components: [%s]\n",
		f.ID, strings.Join(f.Facets, ", "), strings.Join(f.Components, ", "))
	return nil
}

func newFeatureSetCmd(dir *string) *cobra.Command {
	var owner, priority, fixes, acceptMode, origin, onBehalf, hold string
	cmd := &cobra.Command{
		Use:   "set <id>",
		Short: "Set a feature's owner, priority, fixes link and/or accept mode in place (F-0204, F-0321, F-0518)",
		Long: "Changes owner and/or priority without touching the lifecycle — preserves state, module, tags and docs. " +
			"Changes only the flag passed: 'set F-0001 --priority p1' keeps the owner; '--owner \"\"' clears the owner. " +
			"A priority outside the closed set (p0,p1,p2,p3) is rejected, nothing written. Applies to a live or " +
			"implemented feature; a terminal feature (done/rejected/superseded) is frozen history. " +
			"--accept-mode is the owner's mark for the risk gate, on a card before its complete: human holds it for " +
			"a person, auto waives the sensitive-area condition (the Gauntlet win and the tested criteria still count), " +
			"gate lets the gate decide. An agent is refused it. " +
			"--origin human|agent (B-0085) corrects who asked for the card, in any state, recording a correction event; " +
			"--origin human needs --on-behalf with the human's words, and an agent shell is refused.\n" +
			"--hold on marks a candidate, approved or in-development card or task as waiting, with --reason and an optional " +
			"--until date; a second --hold on changes only what it passes, and --until \"\" drops the date (F-0811). On a " +
			"candidate the mark also keeps it there: no agent approves it (F-0810). --hold off takes the mark off, and " +
			"under gates.approve = review approves a candidate in the same write when the spec review's conditions hold. " +
			"An agent marks only with a reason, and releases or replaces a mark in candidate, or a person's mark anywhere, " +
			"only with --on-behalf carrying the person's words.",
		Example: "  cerne feature set F-0001 --owner ana --priority p1\n" +
			"  cerne feature set F-0001 --priority p0   # owner untouched\n" +
			"  cerne feature set F-0002 --fixes F-0001  # F-0002 corrects a defect F-0001 shipped\n" +
			"  cerne feature set F-0003 --accept-mode human  # the owner wants to look at this one\n" +
			"  cerne feature set F-0003 --origin human --on-behalf \"the owner's words\"\n" +
			"  cerne feature set F-0004 --hold on --reason \"the next release\" --until 2027-03-01\n" +
			"  cerne feature set F-0004 --hold off   # released (an agent adds --on-behalf)",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fl := cmd.Flags()
			if setFlagsConflict(fl) {
				return app.ErrOriginFlagConflict
			}
			if (fl.Changed("reason") || fl.Changed("until")) && !fl.Changed("hold") {
				return fmt.Errorf("%w: --reason and --until go with a mark — pass --hold on", app.ErrHoldInput)
			}
			if fl.Changed("hold") {
				return runSetHold(cmd, *dir, args[0], hold, onBehalf)
			}
			if fl.Changed("accept-mode") {
				// The owner's mark (F-0518 crit. 16): refused before anything the call carries is written.
				if err := app.CheckOwnerAct("marking a card's accept mode"); err != nil {
					return err
				}
			}
			if fl.Changed("origin") {
				return runSetOrigin(cmd, *dir, args[0], origin, onBehalf)
			}
			return runFeatureSet(cmd, *dir, args[0], owner, priority, fixes, acceptMode,
				fl.Changed("owner"), fl.Changed("priority"), fl.Changed("fixes"), fl.Changed("accept-mode"))
		},
	}
	cmd.Flags().StringVar(&owner, "owner", "", "new owner (free text) — empty clears")
	cmd.Flags().StringVar(&priority, "priority", "", "new priority (closed set: p0,p1,p2,p3) — empty clears")
	cmd.Flags().StringVar(&fixes, "fixes", "", "feature ID this one fixes — empty clears")
	cmd.Flags().StringVar(&acceptMode, "accept-mode", "", "the owner's mark for the risk gate, before the complete: human (needs a person), auto (may pass alone) or gate (the gate decides)")
	cmd.Flags().StringVar(&origin, "origin", "", "correct the card's origin: human (needs --on-behalf) or agent; a human act (B-0085)")
	cmd.Flags().StringVar(&onBehalf, "on-behalf", "", "the human's literal words, required by --origin human and by an agent that releases or replaces a person's mark")
	cmd.Flags().StringVar(&hold, "hold", "", "on marks the card as waiting, with --reason and --until (a date, more testing, real users asking); off takes the mark off")
	addHoldTextFlags(cmd)
	return cmd
}

// setFlagsConflict: --origin and --hold each stand alone, and --on-behalf
// belongs to them.
func setFlagsConflict(fl *pflag.FlagSet) bool {
	other := fl.Changed("owner") || fl.Changed("priority") || fl.Changed("fixes") || fl.Changed("accept-mode")
	origin, hold := fl.Changed("origin"), fl.Changed("hold")
	return fl.Changed("on-behalf") && !origin && !hold || (origin || hold) && other || origin && hold
}

func runSetOrigin(cmd *cobra.Command, dir, id, origin, onBehalf string) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	f, err := app.SetFeatureOrigin(ctx.repoDir, ctx.projDir, id, origin, onBehalf)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s origin set to %s\n", f.ID, f.Origin)
	return nil
}

func runFeatureSet(cmd *cobra.Command, dir, id, owner, priority, fixes, acceptMode string, setOwner, setPriority, setFixes, setAcceptMode bool) error {
	if !setOwner && !setPriority && !setFixes && !setAcceptMode {
		return fmt.Errorf("pass at least --owner, --priority, --fixes, --accept-mode, --hold or --origin")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	if setAcceptMode {
		f, err := app.SetFeatureAcceptMode(ctx.repoDir, ctx.projDir, id, acceptMode)
		if err != nil {
			return err
		}
		mode := f.AcceptMode
		if mode == "" {
			mode = "gate"
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s set — accept mode: %s\n", f.ID, mode)
		if !setOwner && !setPriority && !setFixes {
			return nil
		}
	}
	f, err := app.SetFeature(ctx.repoDir, ctx.projDir, id, owner, priority, fixes, setOwner, setPriority, setFixes)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s set — owner: %q · priority: %q · fixes: %q\n", f.ID, f.Owner, f.Priority, f.Fixes)
	return nil
}
