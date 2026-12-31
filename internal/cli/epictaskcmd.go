package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// F-0203: epics (E-) and tasks (T-) reuse the feature entity — same lifecycle,
// store and documents. `epic new` mints a declared epic (full lifecycle, born
// candidate); `task new` mints an execution unit of a committed PRD, born
// approved (the human gate was paid on the parent) with a light start gate.

func newEpicCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "epic",
		Short: "Create declared epics (E-) in the backend",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(verbs.MarkChat(newEpicNewCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newEpicCoverageCmd(&dir)))
	return cmd
}

func newEpicNewCmd(dir *string) *cobra.Command {
	var module, parent, facet, component, file, context, owner, priority, onBehalf, capability string
	var force bool
	cmd := &cobra.Command{
		Use:   "new <title>",
		Short: "Create an epic in candidate state",
		Long: "Use it when the work needs more than one delivery to be ready, with one task per step. " +
			"Creates a declared epic (E-): a feature with its own id sequence and the full lifecycle, " +
			"for a PRD known to decompose. Epic behavior stays structural (a feature with children acts as an " +
			"epic regardless of prefix); E- only signals the intent at birth. The same creation gate applies: " +
			"pass --context (or the full spec via --file/stdin).",
		Example: "  cerne epic new \"<title>\" --context \"<1-3 sentences on why>\"\n" +
			"  cerne task new \"<step>\" --parent E-NNNN --context \"...\"   # decompose it\n" +
			"  cerne pull\n" + lifecycleSeq,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFeatureLikeNew(cmd, *dir, args, module, parent, facet, component, file, context, force, owner, priority, onBehalf, capability, "E", "")
		},
	}
	cmd.Flags().StringVar(&module, "module", "", "module the epic belongs to")
	cmd.Flags().StringVar(&parent, "parent", "", "parent feature ID (an epic can nest under another)")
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
	return cmd
}

func newTaskCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "task",
		Short: "Create tasks (T-) in the backend",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(verbs.MarkChat(newTaskNewCmd(&dir)))
	return cmd
}

func newTaskNewCmd(dir *string) *cobra.Command {
	var module, parent, facet, component, file, context, owner, priority, onBehalf, capability string
	var force bool
	cmd := &cobra.Command{
		Use:   "new <title>",
		Short: "Create a task, a step of an epic or feature, approved with its parent",
		Long: "Creates a task (T-). Use it for a step of an epic or feature that already explains why, " +
			"and can be approved and accepted along with it. --parent is mandatory: under a candidate " +
			"parent the task is born a candidate and the parent's approve takes it along; under an approved " +
			"one it is born approved. It needs no plan of its own; completing still requires a real result.md.",
		Example: "  cerne task new \"<step>\" --parent F-NNNN --context \"<what this step does>\"\n" +
			"  cerne feature start T-NNNN     # no plan gate\n" +
			"  cerne feature complete T-NNNN  # result.md still required",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFeatureLikeNew(cmd, *dir, args, module, parent, facet, component, file, context, force, owner, priority, onBehalf, capability, "T", "")
		},
	}
	cmd.Flags().StringVar(&module, "module", "", "module the task belongs to")
	cmd.Flags().StringVar(&parent, "parent", "", "the F-/E- this task is a step of (required)")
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
	return cmd
}

// runFeatureLikeNew is runFeatureNew generalized over the creation core
// (F-0203): the same context gate, spec seeding and messages for F-/E-/T-.
func runFeatureLikeNew(cmd *cobra.Command, dir string, args []string, module, parent, facet, component, file, context string, force bool, owner, priority, onBehalf, capability, prefix, fixes string) error {
	if err := requireFeatureFlowAt(dir); err != nil {
		return err
	}
	r := readNewRequest(cmd, args, file, onBehalf)
	r.checkText(context, "spec")
	ctx, err := r.project(dir)
	if err != nil {
		return err
	}
	specBody := r.body
	hasContext := strings.TrimSpace(context) != ""
	if hasContext {
		specBody = spectmpl.StubWithContextIn(store.DocsLanguage(ctx.repoDir), r.title, context)
	}
	notice := componentNotice(cmd, ctx.repoDir, component)
	on, _ := cmd.Flags().GetBool("hold") // task new has no flag
	hold := holdAsk(cmd, on, "")
	f, err := app.CreateLike(ctx.repoDir, ctx.projDir, prefix, r.title, module, parent, fixes,
		splitInforms(facet), splitInforms(component), splitInforms(capability), specBody, force, owner, priority, r.onBehalf, hold.Seeded(hasContext), splitInforms(r.links), r.refused...)
	if err != nil {
		return err
	}
	notice()
	printCardCreated(cmd, ctx, f, r, specBody, hasContext)
	return nil
}

// printCardCreated says what was written and what comes next, for a card born
// with a full spec or with its context seeded.
func printCardCreated(cmd *cobra.Command, ctx projCtx, f store.Feature, r *newRequest, specBody string, hasContext bool) {
	out := cmd.OutOrStdout()
	if f.Parent != "" && app.EpicPlanStub(ctx.repoDir, f.Parent) {
		fmt.Fprintf(out, "epic plan scaffolded — fill it in before approve\n")
	}
	if hasContext {
		fmt.Fprintf(out, "%s created (%s) with its context seeded into the spec.\n", f.ID, f.State)
	} else {
		fmt.Fprintf(out, "✓ %s created (%s) with spec — already synced. Run 'cerne pull' to materialize it locally.\n", f.ID, f.State)
	}
	printBirthNotes(out, ctx, f)
	printLinked(out, r.links)
	related := printRelated(out, ctx, f, app.ComparisonText(r.title, specBody, false), nil)
	// The seeded spec is already a written one for lint and --check (F-0308).
	imps := printApproveReadiness(out, ctx.repoDir, ctx.projDir, f.ID)
	printNewCardNextStep(out, ctx, f, hasContext, related, imps)
}

// printBirthNotes is what a card's birth says about its parent's gates
// (T-0007): a task hears whose approval it is under (F-0804 crit. 5), then its
// level advice (crit. 6); another candidate born under a parent hears that
// 'cerne task new' is the lighter path (crit. 8 — a hint, nothing changes).
func printBirthNotes(w io.Writer, ctx projCtx, f store.Feature) {
	switch id := f.ID; {
	case strings.HasPrefix(id, "T-"):
		if parent := app.ApprovalCarrier(ctx.repoDir, f); parent != "" {
			fmt.Fprintf(w, "%s waits for the approval of its parent %s, which approves it along.\n", f.ID, parent)
		} else {
			fmt.Fprintf(w, "%s is born approved: its parent %s is past approval.\n", f.ID, f.Parent)
		}
	case f.State == domain.StateCandidate && f.Parent != "":
		if hint, err := parentTaskHint(ctx.repoDir, f.Parent); err == nil && hint != "" {
			fmt.Fprintf(w, "Hint: %s (%s stays a candidate)\n", hint, f.ID)
		}
	}
	printTaskAdvice(w, ctx, f.ID)
}

// parentTaskHint is the sentence that points at 'cerne task new' under a
// parent. Empty for a candidate bug, which takes no task; an error when the
// parent does not exist. Shared by the birth and 'spec check --parent'.
func parentTaskHint(repoDir, parentID string) (string, error) {
	p, err := store.LoadFeature(repoDir, parentID)
	if err != nil {
		return "", err
	}
	create := fmt.Sprintf("'cerne task new \"<title>\" --parent %s' creates a task", p.ID)
	switch {
	case p.State != domain.StateCandidate:
		return fmt.Sprintf("%s is already %s: %s born approved, with no approve of its own", p.ID, p.State, create), nil
	case domain.IsBugID(p.ID):
		return "", nil
	}
	return fmt.Sprintf("%s is a candidate: %s that is approved and accepted along with it", p.ID, create), nil
}

// printTaskAdvice is the approve check's level advice for a task, which has
// no approve (T-0007 crit. 6): a standard or advanced task declaring "não
// aplicável" hears it at birth and at start — never a refusal.
func printTaskAdvice(w io.Writer, ctx projCtx, id string) {
	if !strings.HasPrefix(id, "T-") {
		return
	}
	for _, a := range app.ApproveAdvices(ctx.repoDir, ctx.projDir, id) {
		if a.Code == app.AdviceStandardWithoutBar {
			fmt.Fprintf(w, "Advice (it never blocks the task): %s: %s\n", a.Code, a.Message)
		}
	}
}
