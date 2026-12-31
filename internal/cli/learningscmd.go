package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/verbs"
)

const (
	// learningsPromptItems caps the items the complete prompt shows (F-0401).
	learningsPromptItems = 10
	learningsItemChars   = 160
)

// learningsTriageSince is the default window's start: learnings triage began
// then, so earlier conclusions are counted apart, not listed (F-0406).
var learningsTriageSince = time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)

// learningsHistoryHint is a date before any feature, for the "lists them" hint.
var learningsHistoryHint = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

const learningsDay = "2006-01-02"

func newFeatureLearningsCmd(dir *string) *cobra.Command {
	var (
		featureID, since, reason string
		skip, coveredBy          []string
		limit                    int
		all, asJSON              bool
	)
	cmd := &cobra.Command{
		Use:   "learnings",
		Short: "List the learnings of concluded features that nobody triaged yet (--skip F-NNNN records that none is durable)",
		Long: "Lists, read-only, the implemented or done features whose result has learnings items " +
			"(\"Aprendizados e desvios\") and that are not triaged yet, newest first. A feature " +
			"is triaged by an active note that informs it and is newer than its conclusion, or that got an erratum or was linked to it ('cerne note link N-x --informs F-NNNN') after it, or by --skip. " +
			"Epics, rejected and superseded features are left out. For each durable item record a note " +
			"('cerne note new --informs F-NNNN'); find the existing note it may complement (cerne note list --path <file>, cerne search) " +
			"and use 'cerne note errata', or replace it with 'cerne note supersede'. --skip F-NNNN[,F-NNNN...] [--reason \"...\"] records that nothing in " +
			"those features' learnings is durable, all in one commit. " +
			"Add --covered-by N-x when a note older than the card already said it: the event keeps the id, and the measurement of what the task package delivers counts a lesson learned twice. " +
			"The note must exist and be older than the start of every card skipped; a note born in the card, or that got an erratum from it, is not one. " +
			"A skip is queued and written in the background ('cerne queue'); --wait writes it before answering. " +
			"Without --since or --feature only features concluded since " + learningsTriageSince.Format(learningsDay) + " are listed and the older ones are counted; --since " + learningsHistoryHint.Format(learningsDay) + " lists them.",
		Example: "  cerne feature learnings                       # the 10 newest pending features\n" +
			"  cerne feature learnings --all --json          # everything pending, machine-readable\n" +
			"  cerne feature learnings --feature F-0123      # one feature\n" +
			"  cerne feature learnings --since 2026-11-01    # concluded since a date\n" +
			"  cerne feature learnings --skip F-0123 --reason \"only provenance\"\n" +
			"  cerne feature learnings --skip F-0123 --covered-by N-0131  # that note already said it",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFeatureLearnings(cmd, *dir, featureID, since, skip, coveredBy, reason, limit, all, asJSON)
		},
	}
	cmd.Flags().StringVar(&featureID, "feature", "", "list only this feature (F-NNNN)")
	cmd.Flags().StringVar(&since, "since", "", "only features concluded on or after this date (YYYY-MM-DD)")
	cmd.Flags().IntVar(&limit, "limit", 10, "how many features to list")
	cmd.Flags().BoolVar(&all, "all", false, "list every pending feature (ignores --limit)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	cmd.Flags().StringSliceVar(&skip, "skip", nil, "record that nothing in these features' learnings is durable (F-NNNN, comma-separated or repeated)")
	cmd.Flags().StringVar(&reason, "reason", "", "why nothing is durable (with --skip)")
	cmd.Flags().StringSliceVar(&coveredBy, "covered-by", nil, "the note, older than the card, that already said it (N-NNNN, comma-separated or repeated; with --skip)")
	cmd.Flags().Bool("wait", false, waitHelp+" (with --skip)")
	return verbs.MarkLocal(cmd)
}

func runFeatureLearnings(cmd *cobra.Command, dir, featureID, since string, skip, coveredBy []string, reason string, limit int, all, asJSON bool) error {
	if reason != "" && len(skip) == 0 {
		return errors.New("--reason only applies with --skip")
	}
	if len(coveredBy) > 0 && len(skip) == 0 {
		return errors.New("--covered-by only applies with --skip")
	}
	if limit < 1 {
		return fmt.Errorf("--limit must be at least 1, got %d", limit)
	}
	opts := app.LearningsOpts{Feature: strings.ToUpper(strings.TrimSpace(featureID)), Limit: limit, All: all}
	if since != "" {
		t, err := time.Parse("2006-01-02", since)
		if err != nil {
			return fmt.Errorf("--since wants a date as YYYY-MM-DD, got %q", since)
		}
		opts.Since = t
	} else if opts.Feature == "" {
		opts.Since, opts.CountOlder = learningsTriageSince, true
	}
	if len(skip) > 0 {
		return skipLearnings(cmd, dir, skip, coveredBy, reason)
	}
	if wait, _ := cmd.Flags().GetBool("wait"); wait {
		return errors.New("--wait only applies with --skip")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	rep, err := app.Learnings(ctx.repoDir, opts)
	if err != nil {
		return err
	}
	if !opts.Since.IsZero() {
		rep.Cutoff = opts.Since.Format(learningsDay)
	}
	out := cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	for _, f := range rep.Features {
		fmt.Fprintf(out, "%s  %s  (concluded %s, %d item(s))\n", f.ID, f.Title, f.CompletedAt.Format("2006-01-02"), len(f.Items))
		printLearningItems(out, f.Items, len(f.Items))
		fmt.Fprintln(out)
	}
	fmt.Fprintf(out, "%d feature(s), %d item(s) pending triage", rep.TotalFeatures, rep.TotalItems)
	if len(rep.Features) < rep.TotalFeatures {
		fmt.Fprintf(out, " (showing %d; --all lists the rest)", len(rep.Features))
	}
	fmt.Fprintln(out)
	if rep.OlderFeatures > 0 {
		fmt.Fprintf(out, "%d older feature(s) not listed (concluded before %s; --since %s lists them)\n", rep.OlderFeatures, rep.Cutoff, learningsHistoryHint.Format(learningsDay))
	}
	if len(rep.Features) > 0 {
		fmt.Fprintln(out, learningsTail(ctx.projDir, "F-NNNN"))
	}
	return nil
}

// printLearningItems prints up to max items cut to learningsItemChars, each
// numbered.
func printLearningItems(w io.Writer, items []app.LearningItem, max int) {
	for i, it := range items {
		if i == max {
			fmt.Fprintf(w, "  (+%d more)\n", len(items)-max)
			break
		}
		fmt.Fprintf(w, "  %d. %s\n", i+1, cutRunes(strings.Join(strings.Fields(it.Text), " "), learningsItemChars))
	}
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// learningsTail is the closing guidance: record it or skip it, and how to find
// the note a learning may complement or replace. It names no note: the agent
// finds it (F-0401).
func learningsTail(projDir, id string) string {
	return fmt.Sprintf("durable for the next agent? record it: cerne note new \"<title>\" --informs %s --component <topic> (add golden-path for a procedure); nothing durable: cerne feature learnings --skip %s\n", id, id) +
		"a rule a machine can confirm becomes a check too (a test, a lint rule or a hook) with the comment '" + lint.EnforceMarkWord + " N-x' next to it, not only a note: cerne guide \"how do I mark a check that enforces a note\"\n" +
		"a note older than the card already said it: cerne feature learnings --skip " + id + " --covered-by N-x\n" +
		"complements or replaces an existing note? find it with 'cerne note list --path <file>' or 'cerne search \"<terms>\"', then 'cerne note errata N-x ...' or record the new note and 'cerne note supersede N-x --by <new id> --reason \"...\"'\n" +
		"an erratum of a note that informs it, or 'cerne note link N-x --informs " + id + "', after the conclusion already takes this card off the list" +
		linkedNoteRule(projDir)
}

// skipLearnings is 'feature learnings --skip', queued when it can be.
func skipLearnings(cmd *cobra.Command, dir string, skip, coveredBy []string, reason string) error {
	var ids []string
	for _, id := range skip {
		if id = strings.ToUpper(strings.TrimSpace(id)); !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	done, refusal := queueWrite(cmd, dir, "learnings skip of "+strings.Join(ids, ", "), func(ctx projCtx) string {
		return app.WaitingLearningsSkip(ctx.repoDir, ids, reason, coveredBy)
	}, func(ctx projCtx) (string, error) {
		return app.EnqueueLearningsSkip(ctx.repoDir, ctx.projDir, ids, reason, coveredBy, time.Now())
	})
	if done {
		return refusal
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	if err := app.SkipLearnings(ctx.repoDir, ctx.projDir, ids, reason, time.Now(), coveredBy...); err != nil {
		return refusedOr(refusal, err)
	}
	for _, id := range ids {
		fmt.Fprintf(cmd.OutOrStdout(), "%s learnings marked as triaged (recorded in the backend)\n", id)
	}
	return nil
}

// printCompleteLearnings is the read-only prompt after a complete (F-0401):
// silent without items, and silent on any failure — it never decides the exit.
// It reports whether it asked; withNotes says the notes question follows, whose
// command takes the "nothing durable" answer too.
func printCompleteLearnings(w io.Writer, repoDir, projDir, id string, withNotes bool) bool {
	rep, err := app.Learnings(repoDir, app.LearningsOpts{Feature: id, All: true})
	if err != nil || len(rep.Features) == 0 {
		return false
	}
	f := rep.Features[0]
	fmt.Fprintf(w, "Learnings in the result of %s:\n", id)
	printLearningItems(w, f.Items, learningsPromptItems)
	tail := learningsTail(projDir, id)
	if withNotes {
		tail = strings.Replace(tail, "nothing durable: cerne feature learnings --skip "+id+"\n",
			"nothing durable: say so in the answer about the notes below (--skip-learnings), or, with no note to name there, run "+app.SkipCommand(id)+"\n", 1)
	}
	fmt.Fprintln(w, tail)
	return true
}
