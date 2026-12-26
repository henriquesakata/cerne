package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/store"
)

// The handoff files of a lessons pass in delegation mode.
const (
	lessonsPromptRel = ".docs/dream/.pending/lessons.md"
	lessonsAnswerRel = ".docs/dream/.pending/lessons.json"
)

// runDreamLessons is cerne dream --lessons <component> (F-0752): it reads the
// component's cards and asks for its lessons page, or, with ingest, queues the
// page the agent answered.
func runDreamLessons(cmd *cobra.Command, dir, component string, ingest, yes bool) error {
	ctx, err := dreamProject(dir)
	if err != nil {
		return err
	}
	cacheDir := filepath.Dir(ctx.repoDir)
	answer := filepath.Join(ctx.projDir, filepath.FromSlash(lessonsAnswerRel))
	if ingest {
		pass, err := app.LoadLessonsPass(cacheDir, component)
		if err != nil {
			return fmt.Errorf("%w — run 'cerne dream --lessons %s' first", err, component)
		}
		data, err := os.ReadFile(answer)
		if err != nil {
			return fmt.Errorf("reading the answer at %s: %w", lessonsAnswerRel, err)
		}
		if err := ingestLessons(cmd, ctx, pass, string(data), delegatedRun(pass.DreamCarrier, pass.Until.Format(time.RFC3339Nano))); err != nil {
			return err
		}
		closeDreamWork(cmd, ctx, pass.DreamCarrier)
		return nil
	}

	pass, err := app.BuildLessonsPass(ctx.repoDir, component, time.Now())
	if err != nil {
		return err
	}
	prompt := app.BuildLessonsPrompt(store.DocsLanguage(ctx.repoDir), ctx.repoDir, pass, lessonsAnswerRel)
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Lessons of %s: %d delivered card(s) and %d rejected one(s) to read, ~%d tokens (estimate: half of the characters, plus room for the answer).\n",
		pass.Component, pass.Delivered, pass.Rejected, app.EstimateLinkTokens([]string{prompt}))
	mode := llm.ResolveMode(ctx.cfg.LLM.Mode)
	if mode != llm.ModeDelegation {
		if ok, err := confirmDream(cmd, yes); !ok || err != nil {
			return err
		}
		prov, err := llm.NewProvider(ctx.cfg.LLM)
		if err != nil {
			return err
		}
		reply, run, err := completeDream(cmd.Context(), prov, mode, prompt)
		if err != nil {
			return err
		}
		return ingestLessons(cmd, ctx, pass, reply, run)
	}
	prev, _ := app.LoadLessonsPass(cacheDir, component) // none yet: nothing to reuse
	if err := os.MkdirAll(filepath.Dir(answer), 0o755); err != nil {
		return err
	}
	if err := os.Remove(answer); err != nil && !os.IsNotExist(err) { // an older answer is not this pass's
		return err
	}
	if err := os.WriteFile(filepath.Join(ctx.projDir, filepath.FromSlash(lessonsPromptRel)), []byte(prompt), 0o644); err != nil {
		return err
	}
	carrier, line := carryDreamPass(cmd, ctx, false, prev.DreamCarrier)
	pass.DreamCarrier = carrier
	if err := app.SaveLessonsPass(cacheDir, pass); err != nil {
		return err
	}
	fmt.Fprintf(out, "Reading them spends those tokens: confirm with the person before you open %s, unless they already asked for this pass.\n", lessonsPromptRel)
	fmt.Fprintf(out, "Answer it into %s and run 'cerne dream --lessons %s --ingest'.\n", lessonsAnswerRel, pass.Component)
	if line != "" {
		fmt.Fprintln(out, line) // last: a cut output keeps it for the bind hook
	}
	return nil
}

func ingestLessons(cmd *cobra.Command, ctx projCtx, pass app.LessonsPass, reply string, run app.DreamRun) error {
	raw, err := app.ParseLessons(reply)
	if err != nil {
		return err
	}
	got, err := app.IngestLessons(ctx.repoDir, ctx.projDir, pass, raw, run, time.Now())
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Queued proposal %d: the lessons page of %s, %d characters, %d line(s) received.", got.Proposal.N, pass.Component, len([]rune(got.Proposal.Text)), got.Received)
	if len(got.Dropped) > 0 {
		fmt.Fprintf(out, " Dropped: %s.", app.DreamDroppedText(got.Dropped))
	}
	fmt.Fprintf(out, "\nA person reads it with 'cerne dream pending' or on the Dreaming screen of cerne ui, and it holds only after 'cerne dream accept %d'.\n", got.Proposal.N)
	return nil
}

// printLessons is an open lessons page in 'cerne dream pending': the page
// whole and, for a new version, what it changes in the one in force.
func printLessons(cmd *cobra.Command, v app.DreamView) {
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "#%s  lessons  %s  %s, written from %d card(s)\n", app.DreamLabel(v.DreamProposal), v.Target, dreamSources(v.DreamProposal), len(v.Lessons.Cards))
	fmt.Fprintf(out, "      | %s\n", indentLines(v.Text))
	d := v.LessonsDiff
	if d == nil {
		return
	}
	fmt.Fprintf(out, "    Against the page in force: %d line(s) in, %d out, %d changed.\n", len(d.Added), len(d.Removed), len(d.Changed))
	for _, l := range d.Added {
		fmt.Fprintf(out, "      + %s\n", l)
	}
	for _, l := range d.Removed {
		fmt.Fprintf(out, "      - %s\n", l)
	}
	for _, c := range d.Changed {
		fmt.Fprintf(out, "      ~ %s\n        now: %s\n", c.Before, c.After)
	}
}

// printLessonsDue says which pages have enough new cards to be redone.
func printLessonsDue(w io.Writer, due []app.LessonsDue) {
	for _, d := range due {
		fmt.Fprintf(w, "The lessons page of %s can be redone: %d card(s) delivered since it was written — 'cerne dream --lessons %s'.\n", d.Component, d.Cards, d.Component)
	}
}

// showLessons is cerne show wiki:lessons/<component>.
func showLessons(cmd *cobra.Command, ctx projCtx, component string, asJSON bool) error {
	page, ok := app.LessonsPageOf(ctx.repoDir, component)
	if !ok {
		return fmt.Errorf("lessons page of %q: %w — 'cerne dream --lessons %s' proposes one", component, store.ErrNotFound, component)
	}
	out := cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(page)
	}
	fmt.Fprintf(out, "wiki:lessons/%s  written %s from %d cards\n\n%s", page.Component, page.WrittenAt.Format("2006-01-02"), page.Cards, page.Text)
	return nil
}
