package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/verbs"
)

func newRunbookCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "runbook",
		Short: "Create and manage runbooks (operational procedures) in the backend",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(verbs.MarkChat(newRunbookNewCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newRunbookDraftCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newRunbookRetagCmd(&dir)))
	cmd.AddCommand(newRunbookSupersedeCmd(&dir), legacyName(newRunbookSupersedeCmd(&dir), "substituir"))
	cmd.AddCommand(newRunbookRetireCmd(&dir))
	cmd.AddCommand(verbs.MarkChat(newRunbookKeepCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newQuestionsCmd(&dir, "runbook", "RB")))
	cmd.AddCommand(verbs.MarkLocal(newRunbookMigrateCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newErrataCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newRunbookDecideCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newRunbookMergeCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newRunbookRunCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newRunbookStepCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newRunbookReportCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newRunbookPreflightCmd(&dir)))
	return cmd
}

func newRunbookRetagCmd(dir *string) *cobra.Command {
	var facet, component string
	var force bool
	cmd := &cobra.Command{
		Use:   "retag <id>",
		Short: "Reset the tags (facet/component) of a runbook",
		Long: "Sets or replaces the tag axes of a runbook in any state, without superseding it — preserves body and " +
			"state. Changes only the axis passed: 'retag RB-0001 --component gitback' keeps the facets; '--facet \"\"' " +
			"clears the facets. A facet outside the closed set (infra,code,data,process,auth) is rejected.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRunbookRetag(cmd, *dir, args[0], facet, component,
				cmd.Flags().Changed("facet"), cmd.Flags().Changed("component"), force)
		},
	}
	cmd.Flags().StringVar(&facet, "facet", "", "new facets (CSV; closed set) — empty clears")
	cmd.Flags().StringVar(&component, "component", "", "new components (CSV) — empty clears")
	cmd.Flags().BoolVar(&force, "force", false, forceComponentHelp)
	return cmd
}

func runRunbookRetag(cmd *cobra.Command, dir, id, facet, component string, setFacets, setComponents, force bool) error {
	if !setFacets && !setComponents {
		return fmt.Errorf("provide at least --facet or --component")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	notice := componentNotice(cmd, ctx.repoDir, component)
	rb, err := app.RetagRunbook(ctx.repoDir, ctx.projDir, id,
		splitInforms(facet), splitInforms(component), setFacets, setComponents, force)
	if err != nil {
		return err
	}
	notice()
	fmt.Fprintf(cmd.OutOrStdout(), "%s retagged — facets: [%s] · components: [%s]\n",
		rb.ID, strings.Join(rb.Facets, ", "), strings.Join(rb.Components, ", "))
	return nil
}

func newRunbookMigrateCmd(dir *string) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Reclassify references imported from docs/runbooks into runbooks",
		Long: "Finds references whose doc was imported from docs/runbooks/ (before the runbook existed) and " +
			"reclassifies them into runbooks: mints an RB- id, moves the content, rewrites the cross-links (R-→RB-, " +
			"references/→runbooks/) and removes the old reference. Without --yes, it only lists what it would do.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRunbookMigrate(cmd, *dir, yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "apply the migration (without this, dry-run)")
	return cmd
}

func runRunbookMigrate(cmd *cobra.Command, dir string, yes bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if !yes {
		plan, err := app.PlanRunbookMigration(ctx.repoDir)
		if err != nil {
			return err
		}
		if len(plan) == 0 {
			fmt.Fprintln(out, "No docs/runbooks references to migrate.")
			return nil
		}
		fmt.Fprintf(out, "%d reference(s) would become runbooks (use --yes to apply):\n", len(plan))
		for _, m := range plan {
			fmt.Fprintf(out, "  %s  %s  (%s)\n", m.FromRef, m.Title, m.Source)
		}
		return nil
	}
	// Scan, convert and commit inside the backend lock (F-0122).
	var migrated []app.RunbookMigration
	mErr := app.MutateAndSnapshot(ctx.repoDir, ctx.projDir, func() (string, error) {
		var err error
		migrated, err = app.MigrateRunbooksFromReferences(ctx.repoDir)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: migrate %d runbook(s) from references", len(migrated)), nil
	})
	if errors.Is(mErr, gitback.ErrNothingToCommit) || len(migrated) == 0 {
		fmt.Fprintln(out, "No docs/runbooks references to migrate.")
		return nil
	}
	if mErr != nil {
		return mErr
	}
	fmt.Fprintf(out, "Migrated %d reference(s) to runbooks:\n", len(migrated))
	for _, m := range migrated {
		fmt.Fprintf(out, "  %s → %s  %s\n", m.FromRef, m.ToRunbook, m.Title)
	}
	fmt.Fprintln(out, "Run 'cerne pull' to materialize.")
	return nil
}

func newRunbookNewCmd(dir *string) *cobra.Command {
	var file, facet, component string
	var force bool
	cmd := &cobra.Command{
		Use:   "new [title]",
		Short: "Create a runbook (active); one-shot with a --file/stdin body",
		Long: "Creates an active runbook. With a body (--file or piped stdin) it is one-shot: born with real " +
			"content, already committed and pushed — no draft+push cycle. Without a body, it is born as a stub of the " +
			"template to fill in. Use --facet (closed axis: infra,code,data,process,auth) and --component (subsystem/tool) " +
			"to organize it from birth — both multi-valued, comma-separated. The title argument may be omitted when the body (--file or stdin) opens with a `# ` heading: that heading becomes the title.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRunbookNew(cmd, *dir, args, file, facet, component, force)
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "file with the runbook body (defaults to piped stdin); one-shot, skips draft+push")
	cmd.Flags().StringVar(&facet, "facet", "", "facets (comma-separated; closed set: infra,code,data,process,auth)")
	cmd.Flags().StringVar(&component, "component", "", "components (comma-separated subsystem/tool tags, e.g. gitea,kpack)")
	cmd.Flags().BoolVar(&force, "force", false, forceComponentHelp)
	return cmd
}

func runRunbookNew(cmd *cobra.Command, dir string, args []string, file, facet, component string, force bool) error {
	body, err := readOptionalBody(cmd, file)
	if err != nil {
		return err
	}
	title, err := newTitle(args, body)
	if err != nil {
		return err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return fmt.Errorf("the runbook title cannot be empty")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	notice := componentNotice(cmd, ctx.repoDir, component)
	rb, err := app.CreateRunbook(ctx.repoDir, ctx.projDir, title, body, splitInforms(facet), splitInforms(component), force)
	if err != nil {
		return err
	}
	notice()
	// A runbook created with a body is already real content, committed and pushed
	// by CreateRunbook (CommitAndSnapshot) — nothing to draft or push. A bodyless
	// runbook is a stub: keep the draft + push next step.
	if strings.TrimSpace(body) != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "✓ %s created (active) with a body — already synced. Run 'cerne pull' to materialize locally.\n", rb.ID)
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s created (active). Next step: fill in the runbook ('cerne runbook draft %s' scaffolds it) and run 'cerne push'.\n", rb.ID, rb.ID)
	return nil
}

func newRunbookSupersedeCmd(dir *string) *cobra.Command {
	var by, reason string
	cmd := &cobra.Command{
		Use:   "supersede <id>",
		Short: "Supersede one runbook with another (requires --by and --reason)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRunbookSupersede(cmd, *dir, args[0], by, reason)
		},
	}
	cmd.Flags().StringVar(&by, "by", "", "id of the runbook that supersedes")
	cmd.Flags().StringVar(&reason, "reason", "", "reason for the supersession")
	return verbs.MarkLifecycle(cmd)
}

func runRunbookSupersede(cmd *cobra.Command, dir, id, by, reason string) error {
	// Validate flags before resolveProject so bad invocations fail fast
	// without touching origin.
	if err := app.ValidateTransitionFlags(domain.ActionSupersede, by, reason); err != nil {
		return err
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	out, err := app.TransitionRunbook(ctx.repoDir, ctx.projDir, id, by, reason)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s: %s → %s\n", out.ID, out.From, out.To)
	printLeftQuestions(cmd.OutOrStdout(), ctx.repoDir, []string{id}, by)
	return nil
}

func newRunbookKeepCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "keep <id>",
		Short: "Record that an active runbook was reviewed and still holds",
		Long: "Stamps the review date and the actor (person or agent) on an active runbook: the verdict that it " +
			"still holds. 'cerne lint' (review-due) counts the review window from it and warns again when the " +
			"content changes afterwards. The runbook stays active; to take it out, use 'cerne runbook retire' or 'supersede'.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			rb, err := app.KeepRunbook(ctx.repoDir, ctx.projDir, args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s reviewed — 'cerne lint' (review-due) counts the window from now.\n", rb.ID)
			return nil
		},
	}
}

func newRunbookRetireCmd(dir *string) *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   "retire <id>",
		Short: "Retire an obsolete runbook (goes to superseded, no successor; --reason required)",
		Long: "Moves a runbook from active to superseded WITHOUT a successor — for a procedure that no longer holds " +
			"(e.g. it became an explanation/note, or the flow was discontinued). The runbook leaves the current state " +
			"(.docs/CONTEXT.md) and becomes searchable history ('cerne search --history'/'ask --history'). To swap it for another " +
			"runbook, use 'cerne runbook supersede --by'.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRunbookRetire(cmd, *dir, args[0], reason)
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "reason for retiring (required)")
	return verbs.MarkLifecycle(cmd)
}

func runRunbookRetire(cmd *cobra.Command, dir, id, reason string) error {
	// Validate the required reason before resolveProject so bad invocations
	// fail fast without touching origin. retire is supersede with no successor.
	if strings.TrimSpace(reason) == "" {
		return missingInput("--reason is required")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	out, err := app.TransitionRunbook(ctx.repoDir, ctx.projDir, id, "", reason)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s retired: %s → %s\n", out.ID, out.From, out.To)
	return nil
}

func newRunbookDraftCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "draft <id>",
		Short: "AI-draft a runbook",
		Long: "Drafts a runbook using the configured provider. In delegation mode (default) it prints the " +
			"assembled prompt for the host agent to write the runbook; in byo-key and claude-cli modes it generates " +
			"the text, writes it to content/runbooks/<id>.md and pushes.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRunbookDraft(cmd, *dir, args[0])
		},
	}
}

func runRunbookDraft(cmd *cobra.Command, dir, id string) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	rb, err := store.LoadRunbook(ctx.repoDir, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("runbook %s not found in the backend", id)
		}
		return err
	}
	current := readRunbookCurrent(ctx.repoDir, id)
	prompt := BuildRunbookDraftPrompt(store.DocsLanguage(ctx.repoDir), rb, current)
	out := cmd.OutOrStdout()

	// delegation (default): print the prompt for the host agent to draft inline.
	if llm.ResolveMode(ctx.cfg.LLM.Mode) == llm.ModeDelegation {
		fmt.Fprint(out, prompt)
		fmt.Fprintf(out, "\n\nWrite the result to content/runbooks/%s.md (keeping the cerne_id frontmatter) and run 'cerne push'.\n", id)
		return nil
	}

	// byo-key / claude-cli: synthesize, write the runbook, commit and push.
	prov, err := llm.NewProvider(ctx.cfg.LLM)
	if err != nil {
		return err
	}
	body, err := prov.Complete(cmd.Context(), prompt)
	if err != nil {
		return err
	}
	// Write and commit inside the backend lock (F-0122); the provider call
	// above stays outside it.
	err = app.MutateAndSnapshot(ctx.repoDir, ctx.projDir, func() (string, error) {
		if err := app.WriteStampedDraft(app.RunbookDocPath(ctx.repoDir, id), id, "runbook", body); err != nil {
			return "", err
		}
		return "cerne: draft runbook " + id, nil
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "runbook %s drafted and pushed — run 'cerne pull' to review.\n", id)
	return nil
}

// readRunbookCurrent returns the current content/runbooks/<id>.md, or "" when it
// is missing.
func readRunbookCurrent(repoDir, id string) string {
	data, err := os.ReadFile(app.RunbookDocPath(repoDir, id))
	if err != nil {
		return ""
	}
	return string(data)
}

// BuildRunbookDraftPrompt assembles the English prompt instructing the LLM to write
// a COMPLETE runbook from the runbook's id/title and the current stub or content.
// It requests the canonical runtmpl.Sections in order and the authoring rules:
// a clear trigger, numbered actionable steps with expected output, prerequisites,
// verification, rollback and escalation, the ambiguity marker, and
// right-sizing.
func BuildRunbookDraftPrompt(l doclang.Lang, rb store.Runbook, currentContent string) string {
	var b strings.Builder
	b.WriteString("You are writing a software runbook (an actionable operational procedure).\n\n")
	b.WriteString("Runbook:\n")
	fmt.Fprintf(&b, "- id: %s\n", rb.ID)
	fmt.Fprintf(&b, "- title: %s\n\n", rb.Title)
	b.WriteString("Current runbook content (stub or partial draft; may be empty):\n")
	b.WriteString("---\n")
	b.WriteString(strings.TrimSpace(currentContent))
	b.WriteString("\n---\n\n")
	b.WriteString("Write a COMPLETE, actionable runbook, in Markdown, with exactly these sections in this order:\n")
	writeSections(&b, doclang.Runbook, l)
	b.WriteString("\nAuthoring rules:\n")
	b.WriteString("- In " + heading(doclang.Runbook, l, "When to use") + ", make the trigger/symptoms clear so the reader confirms in seconds that this is the right runbook.\n")
	b.WriteString("- In " + heading(doclang.Runbook, l, "Procedure") + ", numbered steps, action first, copyable commands, each with its EXPECTED OUTPUT (" + doclang.Examples(l).ExpectedOutput + ").\n")
	b.WriteString("- Include " + heading(doclang.Runbook, l, "Prerequisites") + " (access/tools/state), " + heading(doclang.Runbook, l, "Verification") + " (how to confirm success) and " + heading(doclang.Runbook, l, "Rollback and troubleshooting") + " (how to undo + whom to escalate to).\n")
	b.WriteString("- Mark any uncertainty with the ambiguity marker instead of guessing.\n")
	b.WriteString("- Size by the task: a simple runbook has short sections; \"N/A\" where it does not apply. Do not inflate.\n\n")
	b.WriteString("Do not include frontmatter (cerne stamps the cerne_id). " + app.DraftOutputContract + "\n")
	b.WriteString(doclang.Directive(l))
	return b.String()
}
