package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/store"
)

func newGauntletCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gauntlet",
		Short: "Tools for the Gauntlet protocol",
	}
	cmd.AddCommand(newGauntletArtifactCmd())
	cmd.AddCommand(newGauntletRecordCmd())
	return cmd
}

func newGauntletArtifactCmd() *cobra.Command {
	var dir, base, notes, out, ref string
	var commits bool
	var excludes, evidence []string
	cmd := &cobra.Command{
		Use:   "artifact <id>",
		Short: "Build the critic's bundle: spec criteria, plan contracts and the diff without noise",
		Long: "Writes one file with two fenced parts: the spec's acceptance criteria plus the plan's contracts " +
			"(and, with --notes, the builder's declared deviations), then the diff of the current branch against the base. " +
			"The base defaults to the merge-base with origin/<pin_branch>, origin/HEAD or main, in that order. " +
			"ui/dist and docs.lock are left out of the diff; --exclude adds paths. Read-only: nothing is written to the backend. " +
			"The spec and plan are read from the backend: push .docs/ edits first. " +
			"For a feature already merged, --commits swaps the branch diff for the diff of each non-merge commit on the base that cites the id, " +
			"and --evidence <file> (repeatable) adds runtime output, whole, in its own fence before the diff. " +
			"--ref <branch> reads that branch instead of HEAD, so the bundle is built from any checkout.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGauntletArtifact(cmd, dir, args[0], base, notes, out, ref, excludes, evidence, commits)
		},
	}
	cmd.Flags().StringVar(&base, "base", "", "diff base ref (default: origin/<pin_branch>, origin/HEAD or main)")
	cmd.Flags().StringArrayVar(&excludes, "exclude", nil, "path glob to leave out of the diff (repeatable; ui/dist and docs.lock always are)")
	cmd.Flags().StringArrayVar(&evidence, "evidence", nil, "file of runtime output to include whole in its own fence before the diff (repeatable)")
	cmd.Flags().BoolVar(&commits, "commits", false, "for a feature already merged: replace the branch diff with the diff of each non-merge commit on the base whose message cites the id")
	cmd.Flags().StringVar(&ref, "ref", "", "branch or commit to diff instead of HEAD, read without a checkout (default: HEAD)")
	cmd.Flags().StringVar(&notes, "notes", "", "file with the builder's declared deviations")
	cmd.Flags().StringVar(&out, "out", "", "write the bundle to this path instead of stdout")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

func runGauntletArtifact(cmd *cobra.Command, dir, id, base, notesPath, outPath, ref string, excludes, evidencePaths []string, byCommits bool) error {
	if ref != "" && byCommits {
		return errGauntletRefCommits
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	if ref != "" {
		if _, err := gauntlet.ResolveRef(ctx.projDir, ref); err != nil {
			return err
		}
	}
	if _, err := store.LoadFeature(ctx.repoDir, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("feature %s not found in the backend: %w", id, err)
		}
		return err
	}
	var notes string
	if notesPath != "" {
		b, err := os.ReadFile(notesPath)
		if err != nil {
			return fmt.Errorf("reading --notes: %w", err)
		}
		notes = string(b)
	}
	var evidence []gauntlet.Evidence
	for _, p := range evidencePaths {
		b, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("reading --evidence: %w", err)
		}
		name := filepath.Base(p)
		for i, e := range evidence {
			if e.Name == name {
				return fmt.Errorf("%w: %s and %s", errGauntletEvidenceName, evidencePaths[i], p)
			}
		}
		evidence = append(evidence, gauntlet.Evidence{Name: name, Body: string(b)})
	}
	var diff, usedBase string
	mode := ""
	if byCommits {
		var found []gauntlet.Commit
		var skipped []gauntlet.Commit
		diff, found, skipped, usedBase, err = gauntlet.FeatureCommits(ctx.projDir, base, ctx.cfg.PinBranch, id, excludes)
		if err != nil {
			return err
		}
		for _, c := range found {
			fmt.Fprintf(cmd.ErrOrStderr(), "%s %s\n", c.Sha, c.Subject)
		}
		for _, c := range skipped {
			fmt.Fprintf(cmd.ErrOrStderr(), "skipped %s %s (subject cites %s)\n", c.Sha, c.Subject, c.Other)
		}
		mode = fmt.Sprintf("%d commits citing %s on %s", len(found), id, usedBase)
	} else {
		diff, usedBase, err = gauntlet.DiffAt(ctx.projDir, base, ctx.cfg.PinBranch, excludes, ref)
		if err != nil {
			return err
		}
		head := cmp.Or(ref, "HEAD")
		mode = "diff " + usedBase + ".." + head
		if strings.TrimSpace(diff) == "" {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: empty diff against %s; for a feature already merged pass --commits, and add runtime output with --evidence\n", usedBase)
		} else if cites, err := gauntlet.CitesID(ctx.projDir, usedBase, head, id); err == nil && !cites {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: no commit from %s to %s cites %s: this checkout may not be its delivery; pass --ref <branch>\n", usedBase, head, id)
		}
	}
	text, err := gauntlet.Assemble(gauntlet.Input{
		Lang:     store.DocsLanguage(ctx.repoDir),
		Spec:     readFeatureDoc(ctx.repoDir, id, "spec.md"),
		Plan:     readFeatureDoc(ctx.repoDir, id, "plan.md"),
		Notes:    notes,
		Diff:     diff,
		Evidence: evidence,
	})
	if err != nil {
		return fmt.Errorf("%s: %w", id, err)
	}
	if outPath == "" {
		fmt.Fprint(cmd.OutOrStdout(), text)
		return nil
	}
	if err := os.WriteFile(outPath, []byte(text), 0o644); err != nil {
		return err
	}
	var evSizes []string
	for _, e := range evidence {
		evSizes = append(evSizes, fmt.Sprintf("%s %d bytes", e.Name, len(e.Body)))
	}
	evNote := ""
	if len(evSizes) > 0 {
		evNote = "; evidence: " + strings.Join(evSizes, ", ")
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "cerne: gauntlet artifact for %s → %s (%d bytes; %s, excluded: %s%s)\n",
		id, outPath, len(text), mode, strings.Join(append([]string{"ui/dist", "docs.lock"}, excludes...), ", "), evNote)
	return nil
}

var errGauntletRefCommits = errors.New("--ref and --commits do not combine: --commits reads the commits on the base")

var errGauntletEvidenceName = errors.New("--evidence files must have distinct names")

var (
	errGauntletRecordMode      = errors.New("pass either --verdict <file> --ours A|B, or --critic \"<line>\" (not both)")
	errGauntletBadID           = errors.New("not a feature id (want F-, E-, T- or B-NNNN)")
	errGauntletNotMaterialized = errors.New("the feature's result is not in .docs/ (only active features are materialized)")
)

func newGauntletRecordCmd() *cobra.Command {
	var dir, verdict, ours, quote, critic string
	cmd := &cobra.Command{
		Use:   "record <id>",
		Short: "Record a Gauntlet round, or the critic's findings, in the result",
		Long: "Writes one line into the '## Gauntlet' of the feature's result in .docs/ (run 'cerne push' to send it). " +
			"--verdict <file> --ours A|B reads the judge's reply: its last non-empty line must be VEREDITO: A|B|EMPATE " +
			"(or VERDICT: A|B|TIE); the line recorded is the next round, as win, loss or tie for our side. " +
			"The quote defaults to the last fully quoted line before the verdict, else the reply's first sentence; --quote overrides it. " +
			"--critic \"<line>\" appends the critic's findings line instead. Words follow the project's documentation language.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGauntletRecord(cmd, dir, args[0], verdict, ours, quote, critic)
		},
	}
	cmd.Flags().StringVar(&verdict, "verdict", "", "file with the judge's reply, ending in the verdict line")
	cmd.Flags().StringVar(&ours, "ours", "", "which side is ours: A or B")
	cmd.Flags().StringVar(&quote, "quote", "", "citation to record (default: from the verdict file)")
	cmd.Flags().StringVar(&critic, "critic", "", "record the critic's findings line instead of a round")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

var gauntletIDRe = regexp.MustCompile(`^` + domain.FeatureIDPrefix() + `-\d+$`)

func runGauntletRecord(cmd *cobra.Command, dir, id, verdictPath, ours, quote, critic string) error {
	if !gauntletIDRe.MatchString(id) {
		return fmt.Errorf("%q: %w", id, errGauntletBadID)
	}
	round := verdictPath != ""
	if round == (critic != "") || (round && ours == "") || (!round && (ours != "" || quote != "")) {
		return errGauntletRecordMode
	}
	var verdict []byte
	if round {
		var err error
		if verdict, err = os.ReadFile(verdictPath); err != nil {
			return fmt.Errorf("reading --verdict: %w", err)
		}
	}
	ctx, err := resolvePaths(dir) // local edit: the clone is not refreshed, push does the sending
	if err != nil {
		return err
	}
	slots, _ := filepath.Glob(filepath.Join(ctx.projDir, ".docs", "current", "features", id+"-*", "result.md"))
	if len(slots) != 1 {
		return fmt.Errorf("%s: %w — run 'cerne pull' (and 'cerne result draft %s' if there is no result yet)", id, errGauntletNotMaterialized, id)
	}
	cur, err := os.ReadFile(slots[0])
	if err != nil {
		return err
	}
	lang := store.DocsLanguage(ctx.repoDir)
	var out, what string
	if round {
		var n int
		var outcome string
		if out, n, outcome, err = gauntlet.AddRound(string(cur), lang, string(verdict), ours, quote); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		what = fmt.Sprintf("round %d — %s", n, outcome)
	} else {
		if out, err = gauntlet.AddCritic(string(cur), lang, critic); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		what = "critic findings"
	}
	if err := os.WriteFile(slots[0], []byte(out), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "cerne: recorded %s in %s result; run 'cerne push' to send it\n", what, id)
	return nil
}
