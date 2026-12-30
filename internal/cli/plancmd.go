package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/store"
)

func newPlanCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Author a feature's execution plan (LLM layer)",
	}
	cmd.AddCommand(newPlanDraftCmd())
	return cmd
}

func newPlanDraftCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "draft <id>",
		Short: "AI-draft a feature's execution plan",
		Long: "Drafts a feature's execution plan (with the spec already approved) using the configured " +
			"provider. In delegation mode (default) it prints the assembled prompt for the host agent to " +
			"write the plan; in byo-key and claude-cli modes it generates the text, writes it to " +
			"content/features/<id>/plan.md and pushes.\n\n" +
			"The plan has three optional sections (rules that apply here, traps and order) and holds only what the " +
			"builder would not find alone. On a card that does not require one, write it only when there is a rule, " +
			"a trap or an order to tell.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPlanDraft(cmd, dir, args[0])
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

func runPlanDraft(cmd *cobra.Command, dir, id string) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	f, err := app.CheckDocWritable(ctx.repoDir, id, "plan") // a closed feature's documents are history (F-0305)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("feature %s not found in the backend", id)
		}
		return err
	}
	spec := readFeatureDoc(ctx.repoDir, id, "spec.md")
	current := readFeatureDoc(ctx.repoDir, id, "plan.md")
	feats, err := store.LoadAllFeatures(ctx.repoDir)
	if err != nil {
		return err
	}
	children := store.ChildrenByParent(feats)[id]
	prompt := BuildPlanDraftPrompt(store.DocsLanguage(ctx.repoDir), f, spec, current, children)
	out := cmd.OutOrStdout()

	// delegation (default): print the prompt for the host agent to draft inline.
	if llm.ResolveMode(ctx.cfg.LLM.Mode) == llm.ModeDelegation {
		fmt.Fprint(out, prompt)
		fmt.Fprintf(out, "\n\nWrite the result into the plan, keeping the cerne_id frontmatter: %s.\n", pointAtCopies(ctx.projDir, f, app.EditDoc(f, "plan.md")))
		return nil
	}

	// byo-key / claude-cli: synthesize, write the plan, commit and push.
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
		if _, err := app.CheckDocWritable(ctx.repoDir, id, "plan"); err != nil {
			return "", err // closed while the provider was drafting
		}
		if err := app.WriteStampedDraft(featureDocPath(ctx.repoDir, id, "plan.md"), id, "plan", body); err != nil {
			return "", err
		}
		if err := app.RecordDocWrite(ctx.repoDir, id, "plan", app.LLMAuthorAnswered(ctx.cfg.LLM, llm.AnsweredModel(prov))); err != nil {
			return "", err
		}
		return "cerne: draft plan " + id, nil
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s's plan drafted and pushed — read it with 'cerne show %s --doc plan'.\n", id, id)
	return nil
}

// featureDocPath is the backend path of one of a feature's lifecycle documents.
func featureDocPath(repoDir, id, file string) string {
	return filepath.Join(repoDir, "content", "features", id, file)
}

// readFeatureDoc returns content/features/<id>/<file>, or "" when it is missing.
func readFeatureDoc(repoDir, id, file string) string {
	data, err := os.ReadFile(featureDocPath(repoDir, id, file))
	if err != nil {
		return ""
	}
	return string(data)
}

// BuildPlanDraftPrompt assembles the English prompt instructing the LLM to write
// the plan of a feature whose spec is approved: the three optional sections of
// plantmpl (F-0803), only with what adds to the spec, or one line when nothing
// does. It feeds the feature id/title/module, the spec (context to reference,
// not repeat) and the current plan.
// children, when non-empty, makes the prompt list the roster (id, title,
// state) and ask for the canonical "Etapa N: ID (title)" execution map
// (F-0213 criterion 3) — same stage = parallel, order/parallelism justified.
func BuildPlanDraftPrompt(l doclang.Lang, f store.Feature, specContent, currentContent string, children []store.Feature) string {
	module := f.Module
	if module == "" {
		module = "(no module)"
	}
	var b strings.Builder
	b.WriteString("You are writing the PLAN of a software feature (the spec is already approved).\n\n")
	b.WriteString("Feature:\n")
	fmt.Fprintf(&b, "- id: %s\n", f.ID)
	fmt.Fprintf(&b, "- title: %s\n", f.Title)
	fmt.Fprintf(&b, "- module: %s\n\n", module)
	b.WriteString("Approved spec (CONTEXT — the builder reads it whole, so do NOT repeat it):\n")
	b.WriteString("---\n")
	b.WriteString(strings.TrimSpace(specContent))
	b.WriteString("\n---\n\n")
	b.WriteString("Current plan content (stub or partial draft; may be empty):\n")
	b.WriteString("---\n")
	b.WriteString(strings.TrimSpace(currentContent))
	b.WriteString("\n---\n\n")
	writePlanRoster(&b, l, children)
	writePlanRules(&b, l, f.Title)
	b.WriteString("Use the title, module and spec above as context. Do not include frontmatter (cerne stamps the cerne_id). ")
	b.WriteString(app.DraftOutputContract + "\n")
	b.WriteString(doclang.Directive(l))
	return b.String()
}

// writePlanRoster lists an epic's children and asks for their execution map.
func writePlanRoster(b *strings.Builder, l doclang.Lang, children []store.Feature) {
	if len(children) == 0 {
		return
	}
	b.WriteString("This feature is an EPIC — it already has these tasks/children minted:\n")
	for _, c := range children {
		fmt.Fprintf(b, "- %s (%s) — state: %s\n", c.ID, c.Title, c.State)
	}
	b.WriteString("In the " + heading(doclang.Plan, l, "Order") + " section, include an execution map in the canonical format — one line " +
		"per stage, children of the same stage are parallel (the agent that runs the epic follows it; keep the words Etapa and paralelas exactly):\n")
	b.WriteString("  Etapa 1: T-0001 (title)\n  Etapa 2 (paralelas): T-0002 (title) · T-0003 (title)\n")
	b.WriteString("Justify the chosen order and parallelism.\n\n")
}

// writePlanRules asks for the sections and says what earns a place in them.
func writePlanRules(b *strings.Builder, l doclang.Lang, title string) {
	b.WriteString("Write only what the builder needs to know and would not find alone in the spec, the code, CLAUDE.md or its own profile. " +
		"The sections, in this order; delete each one that has nothing to add:\n")
	writeSections(b, doclang.Plan, l)
	b.WriteString("\nAuthoring rules:\n")
	b.WriteString("- " + heading(doclang.Plan, l, "Rules that apply here") + ": one line per rule, with what to do and the note's number (N-NNNN). Look the notes up ('cerne note tags', 'cerne note list --component <topic>'); leave out a rule CLAUDE.md or the builder's profile already states.\n")
	b.WriteString("- " + heading(doclang.Plan, l, "Traps") + ": edge cases, guard tests that will complain, steps that cannot be undone, where to stop and ask.\n")
	b.WriteString("- " + heading(doclang.Plan, l, "Order") + ": only when the order changes the result, as in a migration or an external dependency.\n")
	b.WriteString("- Do not write a task list, files, tests, commit messages, a strategy, a definition of done, a link to the spec, a branch or a bar. Aim for 2 KB at most.\n")
	b.WriteString("- Mark any uncertainty with the ambiguity marker instead of guessing.\n")
	b.WriteString("- With nothing to add, the whole plan is two lines: \"# " + title + "\" and one sentence saying there is nothing to add to the spec, in the document language.\n\n")
}
