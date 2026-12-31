package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

func newResultCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "result",
		Short: "Author a feature's result/closeout (LLM layer)",
	}
	cmd.AddCommand(newResultDraftCmd())
	return cmd
}

func newResultDraftCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "draft <id>",
		Short: "AI-draft a feature's result",
		Long: "Drafts a feature's result (delivery record) using the configured provider, " +
			"with the spec and plan as context. In delegation mode (default) it prints the assembled prompt for the " +
			"host agent to write the result; in byo-key and claude-cli modes it generates the text, writes it to " +
			"content/features/<id>/result.md and pushes.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runResultDraft(cmd, dir, args[0])
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

func runResultDraft(cmd *cobra.Command, dir, id string) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	f, err := app.CheckDocWritable(ctx.repoDir, id, "result") // a closed feature's documents are history (F-0305)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("feature %s not found in the backend", id)
		}
		return err
	}
	spec := readFeatureDoc(ctx.repoDir, id, "spec.md")
	plan := readFeatureDoc(ctx.repoDir, id, "plan.md")
	current := readFeatureDoc(ctx.repoDir, id, "result.md")
	// An epic's result transcribes its coverage (F-0598); any other card has none.
	var coverage strings.Builder
	if rep, err := app.EpicCoverage(ctx.repoDir, ctx.projDir, f.ID); err == nil {
		writeEpicCoverage(&coverage, rep)
	} else if !errors.Is(err, app.ErrNotEpic) {
		return err
	}
	prompt := BuildResultDraftPrompt(store.DocsLanguage(ctx.repoDir), f, spec, plan, current, coverage.String())
	out := cmd.OutOrStdout()

	// delegation (default): print the prompt for the host agent to draft inline.
	if llm.ResolveMode(ctx.cfg.LLM.Mode) == llm.ModeDelegation {
		fmt.Fprint(out, prompt)
		fmt.Fprintf(out, "\n\nWrite the result into the result, keeping the cerne_id frontmatter: %s.\n", pointAtCopies(ctx.projDir, f, app.EditDoc(f, "result.md")))
		return nil
	}

	// byo-key / claude-cli: synthesize, write the result, commit and push.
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
		if _, err := app.CheckDocWritable(ctx.repoDir, id, "result"); err != nil {
			return "", err // closed while the provider was drafting
		}
		if err := app.WriteStampedDraft(featureDocPath(ctx.repoDir, id, "result.md"), id, "result", body); err != nil {
			return "", err
		}
		if err := app.RecordDocWrite(ctx.repoDir, id, "result", app.LLMAuthorAnswered(ctx.cfg.LLM, llm.AnsweredModel(prov))); err != nil {
			return "", err
		}
		return "cerne: draft result " + id, nil
	})
	if err != nil {
		return err
	}
	reportResultDraft(out, ctx, f)
	return nil
}

// reportResultDraft ends a draft that wrote the result: the .docs/ copy gets
// it too (F-0770), unless it holds an edit not sent, so the next push does not
// conflict.
func reportResultDraft(w io.Writer, ctx projCtx, f store.Feature) {
	refreshed := false
	_, _, unsent, err := resultCopy(ctx.projDir, f)
	if err == nil && !unsent {
		refreshed, err = refreshResultCopy(ctx, f.ID)
	}
	if err != nil {
		fmt.Fprintf(w, "warning: the .docs/ copy of the result was not updated: %v\n", err)
	}
	next := "read it with 'cerne show " + f.ID + " --doc result'"
	if unsent {
		next = "your .docs/ copy has an edit not sent and was left as it is: 'cerne pull' merges the draft into it"
	}
	if refreshed {
		next = "review it in the .docs/ copy"
	}
	fmt.Fprintf(w, "%s's result drafted and pushed — %s.\n", f.ID, next)
}

// resultKeepsRule is what a result holds (F-0795), for the drafting model.
const resultKeepsRule = "- The code is already documentation: write only what cannot be found in the code or is very hard to find there — the decisions the spec did not make, the deviations, the accepted limits, what was not verified. Do not list files, functions or modules.\n" +
	"- A criterion with a test marked in the code needs no line: write one for each criterion with no marked test or with a reservation, and for every criterion when the context does not say which have a marked test.\n"

// BuildResultDraftPrompt assembles the English prompt instructing the LLM to write a
// COMPLETE result (closeout) for a feature, feeding the spec (the acceptance
// criteria to verify) and the plan (rules, traps and order) as context. It requests the
// canonical restmpl.Sections in order and the authoring rules: what shipped (not
// planned), binary acceptance 1:1 with the numbered spec criteria backed by
// evidence, honest debts as concrete follow-ups, the ambiguity
// marker, and right-sizing. coverage is an epic's `cerne epic coverage` text
// (F-0598), "" for any other card: then the prompt is today's, byte for byte.
func BuildResultDraftPrompt(l doclang.Lang, f store.Feature, specContent, planContent, currentContent, coverage string) string {
	module := f.Module
	if module == "" {
		module = "(no module)"
	}
	d := func(t doclang.Term) string { return doclang.Display(t, l) }
	var b strings.Builder
	b.WriteString("You are writing the RESULT (delivery record) of a software feature.\n\n")
	b.WriteString("Feature:\n")
	fmt.Fprintf(&b, "- id: %s\n", f.ID)
	fmt.Fprintf(&b, "- title: %s\n", f.Title)
	fmt.Fprintf(&b, "- module: %s\n\n", module)
	b.WriteString("Spec (CONTEXT — the numbered acceptance criteria to verify):\n")
	b.WriteString("---\n")
	b.WriteString(strings.TrimSpace(specContent))
	b.WriteString("\n---\n\n")
	b.WriteString("Plan (CONTEXT — rules, traps and order of the build, not the definition of done; may be empty):\n")
	b.WriteString("---\n")
	b.WriteString(strings.TrimSpace(planContent))
	b.WriteString("\n---\n\n")
	b.WriteString("Current result content (stub or partial draft; may be empty):\n")
	b.WriteString("---\n")
	b.WriteString(strings.TrimSpace(currentContent))
	b.WriteString("\n---\n\n")
	if coverage != "" {
		b.WriteString("Coverage (CONTEXT — from cerne, transcribe, never invent):\n")
		b.WriteString("---\n")
		b.WriteString(coverage)
		b.WriteString("---\n\n")
	}
	b.WriteString("Write a COMPLETE, honest result, in Markdown, with exactly these sections in this order:\n")
	writeSections(&b, doclang.Result, l)
	b.WriteString("\nAuthoring rules:\n")
	b.WriteString("- Record what was DELIVERED, not what was planned.\n")
	b.WriteString(resultKeepsRule)
	b.WriteString("- In " + heading(doclang.Result, l, "Acceptance") + ", give each criterion you write there as met/unmet (the marks of the language note) with EVIDENCE (test name, file:line, numbers) — binary, 1:1, no \"looks done\".\n")
	if coverage != "" {
		b.WriteString("- This feature is an epic: in " + heading(doclang.Result, l, "Acceptance") + ", write one line per numbered criterion of the epic, transcribed from the Coverage above: the child it cites, its state, its PRs, its Gauntlet rounds and its proof (the marked and manual counts, the epic's own test marks or the manual verification). " +
			"Mark a criterion met only for a criterion the coverage says covered; an open one is unmet, with the coverage's reason. Write nothing the coverage does not carry.\n")
	}
	b.WriteString("- Show evidence, not assertion. Debts and deferred items become concrete follow-ups (a new feature/case), not an orphan TODO.\n")
	b.WriteString("- Mark any uncertainty with the ambiguity marker instead of guessing.\n")
	b.WriteString("- Size by the work: a small delivery has short sections; \"N/A\" where it does not apply (never in the " + heading(doclang.Result, l, "Gauntlet") + " section). Do not inflate.\n")
	b.WriteString("- In the " + heading(doclang.Result, l, "Gauntlet") + " section, transcribe only the real record of the loop found in the current content or in the plan: the `" + d(doclang.BarLabel) + ":` line, one line `" + d(doclang.Round) + " N — <verdict>: \"<quote of the judge>\"` per round and the `" + d(doclang.CriticFindings) + ":` line. " +
		"cerne feature complete checks this record: never invent a round, a verdict, a judge quote or a waiver. Without the record, write in the section only the ambiguity marker followed by a question naming what is missing (the bar, the rounds with the judge's quoted verdict, the disposition of the findings) and a closing bracket.\n")
	b.WriteString("- In the METADATA, emit the Agent line with the CONCRETE id of the model you are running (\"" + project.LLMConfig{}.WithDefaults().Model + "\") or the human form, never a guess nor a generic category. Do not write the effort: it comes measured in the ## Custo block, by cerne cost --stamp.\n\n")
	b.WriteString("Use the spec, the plan and the title above as context. Do not include frontmatter (cerne stamps the cerne_id). ")
	b.WriteString(app.DraftOutputContract + "\n")
	b.WriteString(doclang.Directive(l))
	return b.String()
}
