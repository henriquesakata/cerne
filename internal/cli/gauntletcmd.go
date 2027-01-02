package cli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/models"
	"github.com/henriquesakata/cerne/internal/store"
)

func newGauntletCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gauntlet",
		Short: "Tools for the Gauntlet protocol",
	}
	cmd.AddCommand(newGauntletArtifactCmd())
	cmd.AddCommand(newGauntletRecordCmd())
	cmd.AddCommand(newGauntletCriticCmd())
	cmd.AddCommand(newGauntletJudgePackCmd())
	cmd.AddCommand(newGauntletUsageCmd())
	cmd.AddCommand(newGauntletPassCmd())
	cmd.AddCommand(newGauntletLogCmd())
	return cmd
}

func newGauntletArtifactCmd() *cobra.Command {
	var dir, base, notes, out, ref, since string
	var commits bool
	var excludes, evidence []string
	cmd := &cobra.Command{
		Use:   "artifact <id>",
		Short: "Build the critic's bundle: spec criteria, plan contracts and the diff without noise",
		Long: "Writes one file with two fenced parts: the spec's acceptance criteria plus the plan's contracts " +
			"(and, with --notes, the builder's declared deviations), then the diff of the current branch against the base. " +
			"Before the diff, a rules block lists the active notes that apply to the files of the diff (as 'cerne note list --path <file>' " +
			"does, plus the 'always' ones), at most 20 and without the ones a check enforces (with --ref or --commits those stay); they are logged as sent to the critic. " +
			"The base defaults to the merge-base with origin/<pin_branch>, origin/HEAD or main, in that order. " +
			"ui/dist and docs.lock are left out of the diff; --exclude adds paths. Read-only: nothing is written to the backend. " +
			"The spec and plan are read from the backend: push .docs/ edits first. " +
			"For a feature already merged, --commits swaps the branch diff for the diff of each non-merge commit on the base that cites the id, " +
			"and --evidence <file> (repeatable) adds runtime output, whole, in its own fence before the diff. " +
			"--ref <branch> reads that branch instead of HEAD, so the bundle is built from any checkout. " +
			"With passes recorded by 'cerne gauntlet pass', the criteria fence carries the notes of every pass in place of the deviations, " +
			"and from two passes on a DELTA fence (the diff since the head of the pass before the last, or since --since) comes before the full diff. " +
			"Every fix recorded by 'cerne gauntlet critic' is listed in its own fence, for the critic to confirm the whole scenario is gone.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGauntletArtifact(cmd, dir, args[0], base, notes, out, ref, since, excludes, evidence, commits)
		},
	}
	cmd.Flags().StringVar(&base, "base", "", "diff base ref (default: origin/<pin_branch>, origin/HEAD or main)")
	cmd.Flags().StringArrayVar(&excludes, "exclude", nil, "path glob to leave out of the diff (repeatable; ui/dist and docs.lock always are)")
	cmd.Flags().StringArrayVar(&evidence, "evidence", nil, "file of runtime output to include whole in its own fence before the diff (repeatable)")
	cmd.Flags().BoolVar(&commits, "commits", false, "for a feature already merged: replace the branch diff with the diff of each non-merge commit on the base whose message cites the id")
	cmd.Flags().StringVar(&ref, "ref", "", "branch or commit to diff instead of HEAD, read without a checkout (default: HEAD)")
	cmd.Flags().StringVar(&since, "since", "", "start the DELTA fence at this ref (default: the head of the pass before the last recorded one)")
	cmd.Flags().StringVar(&notes, "notes", "", "file with the builder's declared deviations (refused once passes are recorded: see 'gauntlet pass')")
	cmd.Flags().StringVar(&out, "out", "", "write the bundle to this path instead of stdout")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

func runGauntletArtifact(cmd *cobra.Command, dir, id, base, notesPath, outPath, ref, since string, excludes, evidencePaths []string, byCommits bool) error {
	if ref != "" && byCommits {
		return errGauntletRefCommits
	}
	if since != "" && byCommits {
		return errGauntletSinceCommits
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
	hist, err := store.LoadGauntlet(ctx.repoDir, id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if len(hist.Passes) > 0 && notesPath != "" {
		return fmt.Errorf("%w: use 'cerne gauntlet pass %s --notes <file>'", errGauntletNotesStored, id)
	}
	var notes string
	if notesPath != "" {
		b, err := os.ReadFile(notesPath)
		if err != nil {
			return fmt.Errorf("reading --notes: %w", err)
		}
		notes = string(b)
	}
	evidence, err := readEvidence(evidencePaths)
	if err != nil {
		return err
	}
	passes, err := app.CriticPasses(ctx.repoDir, id)
	if err != nil {
		return err
	}
	diff, err := readArtifactDiff(cmd, ctx, id, base, ref, excludes, byCommits)
	if err != nil {
		return err
	}
	var history []gauntlet.Pass
	for _, p := range hist.Passes {
		history = append(history, gauntlet.Pass{N: p.N, Head: short(p.Head), Notes: p.Notes})
	}
	deltaFrom, shown := since, since
	if n := len(hist.Passes); n >= 2 && since == "" {
		deltaFrom, shown = hist.Passes[n-2].Head, short(hist.Passes[n-2].Head)
		if _, err := gauntlet.ResolveRef(ctx.projDir, deltaFrom); err != nil { // rebased, squashed or never fetched
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: pass %d was recorded at %s, which this repository does not have: no DELTA fence; pass --since <ref> to start one\n", hist.Passes[n-2].N, shown)
			deltaFrom = ""
		}
	}
	var delta, deltaTo string
	if ref != "" {
		if deltaTo, err = gauntlet.Head(ctx.projDir, ref); err != nil {
			return err
		}
		deltaTo = short(deltaTo)
	}
	if deltaFrom != "" && !byCommits {
		if delta, err = gauntlet.DeltaDiff(ctx.projDir, deltaFrom, ref, excludes); err != nil {
			return err
		}
	}
	if n := len(hist.Passes); n > 0 {
		if head, err := gauntlet.Head(ctx.projDir, ref); err == nil && head != hist.Passes[n-1].Head {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: HEAD moved since pass %d (%s); record the next pass with 'cerne gauntlet pass %s --notes <file>' (or --amend) before handing the bundle to the critic\n",
				hist.Passes[n-1].N, short(hist.Passes[n-1].Head), id)
		}
	}
	rules, sent, err := bundleRules(ctx, diff)
	if err != nil {
		return err
	}
	text, err := gauntlet.Assemble(gauntlet.Input{
		History:   history,
		Passes:    passes,
		Delta:     delta,
		DeltaFrom: shown,
		DeltaTo:   deltaTo,
		Lang:      store.DocsLanguage(ctx.repoDir),
		Spec:      readFeatureDoc(ctx.repoDir, id, "spec.md"),
		Plan:      readFeatureDoc(ctx.repoDir, id, "plan.md"),
		Notes:     notes,
		Diff:      diff.text,
		Files:     diff.files,
		Rules:     rules,
		Evidence:  evidence,

		TestPatterns: ctx.cfg.TestPatterns,
	})
	if err != nil {
		return fmt.Errorf("%s: %w", id, err)
	}
	return deliverBundle(cmd, ctx, id, sent, outPath, text, diff.mode, excludes, evidence)
}

// deliverBundle writes the bundle and, once it is written, logs the notes it
// sent to the critic (F-0780).
func deliverBundle(cmd *cobra.Command, ctx projCtx, id string, sent []string, outPath, text, mode string, excludes []string, evidence []gauntlet.Evidence) error {
	if err := writeBundle(cmd, id, outPath, text, mode, excludes, evidence); err != nil {
		return err
	}
	app.RecordCriticNotes(filepath.Dir(ctx.repoDir), time.Now(), id, sent)
	return nil
}

// writeBundle writes the bundle to outPath, with the closing line on stderr, or
// to stdout.
func writeBundle(cmd *cobra.Command, id, outPath, text, mode string, excludes []string, evidence []gauntlet.Evidence) error {
	if outPath == "" {
		fmt.Fprint(cmd.OutOrStdout(), text)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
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

// readEvidence reads each --evidence file; two of one name would share a fence.
func readEvidence(paths []string) ([]gauntlet.Evidence, error) {
	var evidence []gauntlet.Evidence
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("reading --evidence: %w", err)
		}
		name := filepath.Base(p)
		for i, e := range evidence {
			if e.Name == name {
				return nil, fmt.Errorf("%w: %s and %s", errGauntletEvidenceName, paths[i], p)
			}
		}
		evidence = append(evidence, gauntlet.Evidence{Name: name, Body: string(b)})
	}
	return evidence, nil
}

// artifactDiff is what the bundle reads of the delivery: the diff, the files it
// created or enlarged, every file it touched and how the diff was taken, for the
// closing line.
type artifactDiff struct {
	text, mode string
	files      []gauntlet.FileLines
	paths      [][]string // each file of the diff, as its names
	// tree is the ref the delivery was read at; "" is the checkout.
	tree string
}

// readArtifactDiff reads the card's commits or the branch's diff. What the reader should know about it goes to stderr.
func readArtifactDiff(cmd *cobra.Command, ctx projCtx, id, base, ref string, excludes []string, byCommits bool) (artifactDiff, error) {
	if byCommits {
		return readCommitsDiff(cmd, ctx, id, base, excludes)
	}
	diff, usedBase, err := gauntlet.DiffAt(ctx.projDir, base, ctx.cfg.PinBranch, excludes, ref)
	if err != nil {
		return artifactDiff{}, err
	}
	files, err := gauntlet.DiffSizes(ctx.projDir, usedBase, ctx.cfg.PinBranch, excludes, ref)
	if err != nil {
		return artifactDiff{}, err
	}
	paths, err := gauntlet.ChangedFiles(ctx.projDir, usedBase, ref, nil, excludes)
	if err != nil {
		return artifactDiff{}, err
	}
	head := cmp.Or(ref, "HEAD")
	if strings.TrimSpace(diff) == "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: empty diff against %s; for a feature already merged pass --commits, and add runtime output with --evidence\n", usedBase)
	} else if cites, err := gauntlet.CitesID(ctx.projDir, usedBase, head, id); err == nil && !cites {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: no commit from %s to %s cites %s: this checkout may not be its delivery; pass --ref <branch>\n", usedBase, head, id)
	}
	return artifactDiff{diff, "diff " + usedBase + ".." + head, files, paths, ref}, nil
}

func readCommitsDiff(cmd *cobra.Command, ctx projCtx, id, base string, excludes []string) (artifactDiff, error) {
	diff, found, skipped, usedBase, err := gauntlet.FeatureCommits(ctx.projDir, base, ctx.cfg.PinBranch, id, excludes)
	if err != nil {
		return artifactDiff{}, err
	}
	for _, c := range found {
		fmt.Fprintf(cmd.ErrOrStderr(), "%s %s\n", c.Sha, c.Subject)
	}
	for _, c := range skipped {
		fmt.Fprintf(cmd.ErrOrStderr(), "skipped %s %s (subject cites %s)\n", c.Sha, c.Subject, c.Other)
	}
	files, err := gauntlet.CommitSizes(ctx.projDir, found, excludes)
	if err != nil {
		return artifactDiff{}, err
	}
	paths, err := gauntlet.ChangedFiles(ctx.projDir, "", "", found, excludes)
	if err != nil {
		return artifactDiff{}, err
	}
	return artifactDiff{diff, fmt.Sprintf("%d commits citing %s on %s", len(found), id, usedBase), files, paths, usedBase}, nil
}

// The backend writes of a round, vars so a test can fail them.
var (
	recordJudgePack = app.RecordJudgePack
	closeJudgePack  = app.CloseJudgePack

	gauntletPush = func(cmd *cobra.Command, dir string, dryRun, force bool, reason, only string) error {
		return runPush(cmd, dir, dryRun, force, reason, only)
	}
)

var errGauntletRefCommits = errors.New("--ref and --commits do not combine: --commits reads the commits on the base")

var (
	errGauntletSinceCommits = errors.New("--since does not combine with --commits")
	errGauntletNotesStored  = errors.New("notes are stored per pass")
)

var errGauntletEvidenceName = errors.New("--evidence files must have distinct names")

var (
	errGauntletRecordMode      = errors.New("pass either --verdict <file> --ours A|B, or --critic \"<line>\" (not both)")
	errGauntletOursContradicts = errors.New("contradicts the judge pack")
	errGauntletPackAmbiguous   = errors.New("several judge packs are open")
	errGauntletPairNotOpen     = errors.New("no open judge pack has that label")
	errGauntletBadID           = errors.New("not a feature id (want F-, E-, T- or B-NNNN)")
	errGauntletNotMaterialized = errors.New("the feature's result is not in .docs/ (only active features are materialized)")
)

func newGauntletRecordCmd() *cobra.Command {
	var dir, verdict, ours, quote, critic, pair string
	var noPush bool
	cmd := &cobra.Command{
		Use:   "record <id>",
		Short: "Record a Gauntlet round, or the critic's findings, in the result",
		Long: "Pulls the backend, writes one line into the '## Gauntlet' of the feature's result in .docs/ and sends that result (only it) to the backend; " +
			"a pull conflict stops it before anything is written. --no-push skips the pull and the send: the line stays in .docs/ until 'cerne push'. " +
			"--verdict <file> --ours A|B reads the judge's reply: its last non-empty line must be VEREDITO: A|B|EMPATE " +
			"(or VERDICT: A|B|TIE); the line recorded is the next round, as win, loss or tie for our side. " +
			"The quote defaults to the last line before the verdict that is only a quote, alone or after a label that only names the deciding line ('Quote:', 'Deciding sentence:'; also in a '>' block), " +
			"else the reply's first sentence, with a warning; --quote overrides it. " +
			"--pair <label> resolves the reply against the pack opened with that label by 'judge-pack --pair' and closes only it; " +
			"without it, one open pack is closed and several are refused, listing their labels. " +
			"--critic \"<line>\" appends the critic's findings line instead. Words follow the project's documentation language.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGauntletRecord(cmd, dir, args[0], verdict, ours, quote, critic, pair, noPush)
		},
	}
	cmd.Flags().StringVar(&verdict, "verdict", "", "file with the judge's reply, ending in the verdict line")
	cmd.Flags().StringVar(&ours, "ours", "", "which side is ours: A or B")
	cmd.Flags().StringVar(&quote, "quote", "", "citation to record (default: from the verdict file)")
	cmd.Flags().StringVar(&critic, "critic", "", "record the critic's findings line instead of a round")
	cmd.Flags().StringVar(&pair, "pair", "", "the label of the pair whose judge pack this reply resolves (required when several packs are open)")
	cmd.Flags().BoolVar(&noPush, "no-push", false, "write the line in .docs/ only: no pull before, no send after")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

var gauntletIDRe = regexp.MustCompile(`^` + domain.FeatureIDPrefix() + `-\d+$`)

// noPackError is the refusal of a record --verdict with neither --ours nor an
// open judge pack: a record-mode refusal that says how to get one.
type noPackError struct{ id string }

func (e noPackError) Error() string {
	return fmt.Sprintf("no open judge pack for %s: build one with 'cerne gauntlet judge-pack', or pass --ours A|B", e.id)
}

func (noPackError) Is(target error) bool { return target == errGauntletRecordMode }

func runGauntletRecord(cmd *cobra.Command, dir, id, verdictPath, ours, quote, critic, pair string, noPush bool) error {
	if !gauntletIDRe.MatchString(id) {
		return fmt.Errorf("%q: %w", id, errGauntletBadID)
	}
	round := verdictPath != ""
	pair = strings.TrimSpace(pair)
	if round == (critic != "") || (!round && (ours != "" || quote != "" || pair != "")) {
		return errGauntletRecordMode
	}
	var verdict []byte
	if round {
		var err error
		if verdict, err = os.ReadFile(verdictPath); err != nil {
			return fmt.Errorf("reading --verdict: %w", err)
		}
	}
	if !noPush { // F-0610: the line goes on the backend's result, not on a stale copy
		if err := runPull(cmd, dir, "", false, false, false); err != nil {
			return fmt.Errorf("nothing recorded: %w", err)
		}
	}
	ctx, err := resolvePaths(dir)
	if err != nil {
		return err
	}
	slot, err := gauntletResultSlot(ctx.projDir, id)
	if err != nil {
		return err
	}
	cur, err := os.ReadFile(slot)
	if err != nil {
		return err
	}
	lang := store.DocsLanguage(ctx.repoDir)
	var out, what, fromPack, reason string
	var closePack func() error
	if round {
		packs, err := app.OpenJudgePacks(ctx.repoDir, id)
		if err != nil {
			return err
		}
		pack, open, err := pickJudgePack(packs, id, pair)
		if err != nil {
			return err
		}
		switch {
		case !open && ours == "":
			return noPackError{id}
		case open && ours != "" && strings.ToUpper(strings.TrimSpace(ours)) != pack.Ours:
			return fmt.Errorf("--ours %s %w of %s drawn at %s; drop --ours", ours, errGauntletOursContradicts, id, pack.At)
		case open:
			ours = pack.Ours
		}
		var n int
		var outcome string
		if out, n, outcome, err = gauntlet.AddRound(string(cur), lang, string(verdict), ours, quote); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		if open { // closed after the result is written, so a failed write loses no round
			winner, _ := gauntlet.VerdictLine(string(verdict))
			closePack = func() error { return closeJudgePack(ctx.repoDir, ctx.projDir, id, pack.ID, n, winner, outcome) }
			fromPack = fmt.Sprintf("cerne: ours was %s, from the judge pack of %s\n", pack.Ours, pack.At)
		}
		what = fmt.Sprintf("round %d — %s", n, outcome)
		reason = fmt.Sprintf("Gauntlet round %d recorded", n)
	} else {
		if out, err = gauntlet.AddCritic(string(cur), lang, critic); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		what = "critic findings"
		reason = "Gauntlet critic findings recorded"
	}
	if err := os.WriteFile(slot, []byte(out), 0o644); err != nil {
		return err
	}
	if closePack != nil {
		if err := closePack(); err != nil {
			// Undo the write: the pack is still open, and a retry must not write the round twice.
			if rb := os.WriteFile(slot, cur, 0o644); rb != nil {
				err = errors.Join(err, rb)
			}
			return fmt.Errorf("the judge pack of %s could not be closed in the backend, the result is unchanged; run the same command again: %w", id, err)
		}
	}
	fmt.Fprint(cmd.OutOrStdout(), firstSentenceWarning(round, quote, string(verdict))) // before the send, which may fail
	tail := "; run 'cerne push' to send it"
	if !noPush {
		if err := sendGauntletResult(cmd, dir, ctx.projDir, slot, reason); err != nil {
			return fmt.Errorf("the line is in .docs/ but was not sent: run 'cerne push': %w", err)
		}
		tail = " and sent it"
	}
	fmt.Fprintf(cmd.OutOrStdout(), "cerne: recorded %s in %s result%s\n", what, id, tail)
	fmt.Fprint(cmd.OutOrStdout(), fromPack)
	return nil
}

// sendGauntletResult sends the result at slot, and only it, to the backend.
func sendGauntletResult(cmd *cobra.Command, dir, projDir, slot, reason string) error {
	rel, err := filepath.Rel(filepath.Join(projDir, ".docs"), slot)
	if err != nil {
		return err
	}
	return gauntletPush(cmd, dir, false, false, reason, filepath.ToSlash(rel))
}

// firstSentenceWarning tells that no line of the reply served as the quote, so
// the round just written holds its first sentence; "" otherwise.
func firstSentenceWarning(round bool, quote, verdict string) string {
	if !round || strings.TrimSpace(quote) != "" || gauntlet.HasQuoteLine(verdict) {
		return ""
	}
	return "cerne: warning: no line of the reply is a quote, so its first sentence was recorded; " +
		"--quote \"<sentence>\" chooses it (this round is written already: correct its line in .docs/ and run 'cerne push')\n"
}

// pickJudgePack is the pack a reply resolves against: the one labelled pair,
// else the only open one. Several open packs with no label to choose refuse,
// listing the labels.
func pickJudgePack(packs []app.JudgePack, id, pair string) (app.JudgePack, bool, error) {
	if pair == "" && len(packs) <= 1 {
		if len(packs) == 0 {
			return app.JudgePack{}, false, nil
		}
		return packs[0], true, nil
	}
	if pair != "" && len(packs) == 0 {
		return app.JudgePack{}, false, nil
	}
	var labels []string
	unlabelled := false
	for _, p := range packs {
		if p.Pair == pair && pair != "" {
			return p, true, nil
		}
		unlabelled = unlabelled || p.Pair == ""
		labels = append(labels, cmp.Or(p.Pair, "(no label)"))
	}
	slices.Sort(labels)
	open := strings.Join(labels, ", ")
	if pair != "" {
		return app.JudgePack{}, false, fmt.Errorf("%s: %w: %q (open: %s)", id, errGauntletPairNotOpen, pair, open)
	}
	hint := "pass --pair <label> to say which one the reply is for"
	if unlabelled {
		hint = "record the labelled ones with --pair first; the last one closes without --pair"
	}
	return app.JudgePack{}, false, fmt.Errorf("%s: %w (%s): %s", id, errGauntletPackAmbiguous, open, hint)
}

// gauntletResultSlot is the path of id's result in .docs/, where the
// Gauntlet lines are written.
func gauntletResultSlot(projDir, id string) (string, error) {
	slots, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", id+"-*", "result.md"))
	if len(slots) != 1 {
		return "", fmt.Errorf("%s: %w — run 'cerne pull' (and 'cerne result draft %s' if there is no result yet)", id, errGauntletNotMaterialized, id)
	}
	return slots[0], nil
}

var (
	errGauntletCriticFlags  = errors.New("--fixed, --refuted, --limit and their --minor- forms describe a pass: give --pass, --majors and --minors too")
	errGauntletNoCriticPass = errors.New("no critic pass recorded")
)

func newGauntletCriticCmd() *cobra.Command {
	var dir string
	var noPush bool
	var p gauntlet.CriticPass
	var minors int
	cmd := &cobra.Command{
		Use:   "critic <id>",
		Short: "Record a pass of the critic and rewrite the critic line of the result",
		Long: "Pulls the backend, records one pass of the critic (a gauntlet.critic_pass event of the feature) and rewrites " +
			"the critic findings line under '## Gauntlet' of the result in .docs/ from every pass recorded and sends that result (only it), the pass and the line in one commit: a refused send records neither; " +
			"a pull conflict stops it before anything is recorded. --no-push skips the pull and the send: the line stays in .docs/ until 'cerne push'. " +
			"--pass N --majors M --minors K takes one --fixed, --refuted or --limit per major and one --minor-fixed, --minor-refuted " +
			"or --minor-limit per minor (blocker and important findings are majors, low ones are minors), each with its text; " +
			"a count that does not add up is refused. A fix reads '<the finding's whole scenario>; <the fix> | proof: <proof>', " +
			"the proof a file:line or 'ran: <command> -> <what it showed>'; only the form is checked. A refutation names the file:line " +
			"that refutes it, a limit what still happens. " +
			"Recording a pass number again replaces it. Without --pass, the line is rewritten from the passes already recorded. " +
			"Words follow the project's documentation language.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			record := cmd.Flags().Changed("pass")
			if !record && len(p.Fixed)+len(p.Refuted)+len(p.Limits)+len(p.MinorFixed)+len(p.MinorRefuted)+len(p.MinorLimits) > 0 {
				return errGauntletCriticFlags
			}
			if record {
				p.Minors = &minors
			}
			return runGauntletCritic(cmd, dir, args[0], record, noPush, p)
		},
	}
	cmd.Flags().IntVar(&p.N, "pass", 0, "the pass number (the round it belongs to); without it, only rewrite the line")
	cmd.Flags().IntVar(&p.Majors, "majors", 0, "the majors the critic found in the pass")
	cmd.Flags().StringArrayVar(&p.Fixed, "fixed", nil, "a major fixed: '<scenario>; <fix> | proof: <proof>' (repeatable, one per major)")
	cmd.Flags().StringArrayVar(&p.Refuted, "refuted", nil, "a major refuted, with the file:line that refutes it (repeatable)")
	cmd.Flags().StringArrayVar(&p.Limits, "limit", nil, "a major accepted as a documented limit, and where (repeatable)")
	cmd.Flags().IntVar(&minors, "minors", 0, "the minors the critic found in the pass (0 when none)")
	cmd.Flags().StringArrayVar(&p.MinorFixed, "minor-fixed", nil, "a minor fixed, in the form of --fixed (repeatable, one per minor)")
	cmd.Flags().StringArrayVar(&p.MinorRefuted, "minor-refuted", nil, "a minor refuted, with the file:line that refutes it (repeatable)")
	cmd.Flags().StringArrayVar(&p.MinorLimits, "minor-limit", nil, "a minor accepted as a limit, in one line with the reason (repeatable)")
	cmd.MarkFlagsRequiredTogether("pass", "majors", "minors")
	cmd.Flags().BoolVar(&noPush, "no-push", false, "write the line in .docs/ only: no pull before, no send after")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

func runGauntletCritic(cmd *cobra.Command, dir, id string, record, noPush bool, p gauntlet.CriticPass) error {
	if !gauntletIDRe.MatchString(id) {
		return fmt.Errorf("%q: %w", id, errGauntletBadID)
	}
	if record {
		if err := p.Check(); err != nil {
			return err
		}
	}
	if !noPush { // F-0694: the line goes on the backend's result, not on a stale copy
		if err := runPull(cmd, dir, "", false, false, false); err != nil {
			return fmt.Errorf("nothing recorded: %w", err)
		}
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	slot, err := gauntletResultSlot(ctx.projDir, id)
	if err != nil {
		return err
	}
	write := criticWrite{ctx: ctx, dir: dir, id: id, slot: slot, record: record, pass: p}
	passes, replaced, err := write.run(cmd, noPush)
	if err != nil {
		return err
	}
	majors := 0
	for _, q := range passes {
		majors += q.Majors
	}
	passWord := "passes"
	if len(passes) == 1 {
		passWord = "pass"
	}
	count := fmt.Sprintf("%s in %d %s", plural(majors, "major"), len(passes), passWord)
	tail := " — run 'cerne push' to send it"
	if !noPush {
		tail = " and sent it"
	}
	w := cmd.OutOrStdout()
	if !record {
		fmt.Fprintf(w, "cerne: critic line rewritten in the result from the passes of %s (%s)%s\n", id, count, tail)
		return nil
	}
	if replaced {
		fmt.Fprintf(w, "cerne: replaced pass %d of %s (the latest pass of each number counts)\n", p.N, id)
	}
	fmt.Fprintf(w, "cerne: critic pass %d of %s recorded in the backend (%s); critic line rewritten in the result%s\n", p.N, id, count, tail)
	return nil
}

// criticPassesWith is the passes of id as they stand once p, when record, is
// among them; replaced tells that its number was already there.
func criticPassesWith(repoDir, id string, record bool, p gauntlet.CriticPass) (passes []gauntlet.CriticPass, replaced bool, err error) {
	passes, err = app.CriticPasses(repoDir, id)
	if err != nil || !record {
		return passes, false, err
	}
	i, replaced := slices.BinarySearchFunc(passes, p.N, func(q gauntlet.CriticPass, n int) int { return cmp.Compare(q.N, n) })
	if replaced {
		passes[i] = p
		return passes, true, nil
	}
	return slices.Insert(passes, i, p), false, nil
}

// criticWrite is what 'gauntlet critic' writes: the critic line of the result
// and, when record, the pass.
type criticWrite struct {
	ctx     projCtx
	dir, id string
	slot    string
	record  bool
	pass    gauntlet.CriticPass

	cur, line []byte // the result in .docs/ before and with the critic line
}

// run writes the critic line in .docs/ and sends it with the pass in one commit
// (F-0805): a refused send leaves neither. noPush records the pass first, which
// brings in the passes of others, and keeps the line local. It returns the
// passes the line counts and whether the number of this one was already there.
func (c *criticWrite) run(cmd *cobra.Command, noPush bool) (passes []gauntlet.CriticPass, replaced bool, err error) {
	alone := c.record && noPush
	if alone {
		if replaced, err = app.RecordCriticPass(c.ctx.repoDir, c.ctx.projDir, c.id, c.pass); err != nil {
			return nil, false, err
		}
	}
	passes, known, err := criticPassesWith(c.ctx.repoDir, c.id, c.record && !alone, c.pass)
	if err != nil {
		return nil, false, err
	}
	if len(passes) == 0 {
		return nil, false, fmt.Errorf("%w for %s", errGauntletNoCriticPass, c.id)
	}
	if c.cur, err = os.ReadFile(c.slot); err != nil {
		return nil, false, err
	}
	lang := store.DocsLanguage(c.ctx.repoDir)
	c.line = []byte(gauntlet.SetCritic(string(c.cur), lang, gauntlet.RenderCritic(passes, lang)))
	if noPush {
		return passes, replaced, os.WriteFile(c.slot, c.line, 0o644)
	}
	return passes, known, c.writeAndSend(cmd)
}

func (c *criticWrite) writeAndSend(cmd *cobra.Command) error {
	before, err := app.CriticPassRecords(c.ctx.repoDir, c.id, c.pass)
	if err != nil {
		return err
	}
	if err := os.WriteFile(c.slot, c.line, 0o644); err != nil {
		return err
	}
	tried := false // the pass went into a write that reached its commit
	err = c.send(cmd, &tried)
	if c.record {
		return c.settle(err, tried, before)
	}
	if err != nil && !errors.Is(err, errPushOnlyNotChanged) { // unchanged: the backend has the line
		return fmt.Errorf("the line is in .docs/ but was not sent: run 'cerne push': %w", err)
	}
	return nil
}

// settle answers for what the send of a pass left, whatever it returned: the
// clone, or the remote, says whether the pass is recorded (before counts it
// ahead of the send). The result in .docs/ goes back to what it was unless the
// pass is known to be in, so the next pull gives the backend's line.
func (c *criticWrite) settle(sent error, tried bool, before int) error {
	recorded := func() (bool, error) {
		after, err := app.CriticPassRecords(c.ctx.repoDir, c.id, c.pass)
		return after > before, err
	}
	in, err := recorded()
	switch {
	case err != nil:
		return errors.Join(sent, err)
	case in && sent == nil:
		return nil
	case !in && (sent == nil || errors.Is(sent, errPushOnlyNotChanged)): // the send had nothing of its own to write
		_, err := app.RecordCriticPass(c.ctx.repoDir, c.ctx.projDir, c.id, c.pass)
		return err
	case !in && tried: // a push whose answer was lost resets the clone: ask the remote
		if !pulledClone(c.ctx.repoDir) {
			return fmt.Errorf("the outcome is not known: run 'cerne pull' before running this again: %w", errors.Join(sent, c.restore()))
		}
		if in, err = recorded(); err != nil {
			return errors.Join(sent, err)
		}
	}
	if in {
		return fmt.Errorf("the pass and the line were sent, but the command did not finish: run 'cerne pull'; it reported: %w", sent)
	}
	return fmt.Errorf("nothing recorded: %w", errors.Join(sent, c.restore()))
}

// restore puts the result in .docs/ back as it was before the line, unless it
// was saved again while the send ran.
func (c *criticWrite) restore() error {
	now, err := os.ReadFile(c.slot)
	if err != nil {
		return err
	}
	if !bytes.Equal(now, c.line) {
		return errors.New("the result in .docs/ was saved meanwhile and stays as it is: its critic line may count a pass not recorded, and running this again fixes it")
	}
	return os.WriteFile(c.slot, c.cur, 0o644)
}

// pulledClone brings the clone to what the remote holds now; false when the
// remote does not answer or the clone cannot follow it.
func pulledClone(repoDir string) bool {
	if gitback.SafePullNow(repoDir) != nil {
		return false
	}
	head, err := gitback.HeadSHA(repoDir)
	theirs, terr := gitback.TrackingHeadSHA(repoDir)
	return err == nil && terr == nil && head == theirs
}

func (c *criticWrite) send(cmd *cobra.Command, tried *bool) error {
	rel, err := filepath.Rel(filepath.Join(c.ctx.projDir, ".docs"), c.slot)
	if err != nil {
		return err
	}
	const reason = "Gauntlet critic findings recorded"
	if !c.record {
		return gauntletPush(cmd, c.dir, false, false, reason, filepath.ToSlash(rel))
	}
	return runPush(cmd, c.dir, false, false, reason, filepath.ToSlash(rel), func() error {
		*tried = true
		return app.AppendCriticPass(c.ctx.repoDir, c.id, c.pass)
	})
}

func newGauntletJudgePackCmd() *cobra.Command {
	var dir, out, mask, pair string
	var ours, bar, oursUsage, barUsage []string
	cmd := &cobra.Command{
		Use:   "judge-pack <id>",
		Short: "Build the blind judge's folder: draw which side holds the delivery and keep the draw",
		Long: "Draws the side of the delivery (A or B) and copies the i-th --ours file to <side>-<i><ext> and the i-th --bar file " +
			"to the other side in --out, byte for byte, with a request.md that holds the question for the judge from the spec " +
			"(the parent's, for a task that inherits the bar), the pairs and the fixed last line, in the project's documentation language. " +
			"The draw is recorded in the backend at once (a gauntlet.judge_pack event of the feature) and is not printed: " +
			"'cerne gauntlet record <id> --verdict <reply>' reads it, so --ours is no longer needed. " +
			"--pair <label> opens the pack next to the packs of other labels (one judge folder per pair, each closed by 'record --pair <label>'); " +
			"without it, any open pack refuses a new one. " +
			"Refuses, writing nothing, when the counts differ, a file cannot be read, --out is not empty or the spec has no question for the judge. " +
			"--mask <file> applies a list of literal 'from==>to' lines (one per line, in order, exact case) to every file and to the question, " +
			"then refuses, writing nothing, when a 'from' term or a side label ('lado A', 'Side-B') is left in any of them, or the project_id in one file of a pair and not the other (case-insensitive, whole words), " +
			"naming '<source file>:<line>: <term>'; every file must then be text. Without --mask the files are copied as they are and neutralizing them stays with you. " +
			"--ours-usage/--bar-usage <transcript> (repeatable, one per --ours/--bar file, same order) put a table of the weighted tokens and the four counters of each record in request.md, labelled like the files and drawn with them; " +
			"only the numbers enter the pack, never the transcript (what 'cerne gauntlet usage' reads: a claude -p result, a Claude Code session JSONL or a folder of them). " +
			"A transcript with no readable usage, or a count of them that is not one per file, refuses before the draw, writing nothing.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGauntletJudgePack(cmd, dir, args[0], out, mask, pair, ours, bar, oursUsage, barUsage)
		},
	}
	cmd.Flags().StringArrayVar(&ours, "ours", nil, "a file of the delivery (repeatable, pairs with --bar by position)")
	cmd.Flags().StringArrayVar(&bar, "bar", nil, "a file of the bar's reference (repeatable)")
	cmd.Flags().StringArrayVar(&oursUsage, "ours-usage", nil, "transcript of the session that made an --ours file (repeatable, same order); only its token counts enter the pack")
	cmd.Flags().StringArrayVar(&barUsage, "bar-usage", nil, "transcript of the session that made a --bar file (repeatable, same order)")
	cmd.Flags().StringVar(&out, "out", "", "folder for the judge (new or empty)")
	cmd.Flags().StringVar(&mask, "mask", "", "file of 'from==>to' lines applied to both sides and the question; refuses the pack when a revealing term is left")
	cmd.Flags().StringVar(&pair, "pair", "", "label of the pair: opens a pack alongside the packs of other labels, closed by 'record --pair <label>'")
	_ = cmd.MarkFlagRequired("out")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

func runGauntletJudgePack(cmd *cobra.Command, dir, id, out, maskFile, pair string, ours, bar, oursUsage, barUsage []string) error {
	pair = strings.TrimSpace(pair)
	if !gauntletIDRe.MatchString(id) {
		return fmt.Errorf("%q: %w", id, errGauntletBadID)
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	question, err := app.JudgeQuestion(ctx.repoDir, id)
	if err != nil {
		return err
	}
	var mask *gauntlet.Mask
	if maskFile != "" {
		b, err := os.ReadFile(maskFile)
		if err != nil {
			return err
		}
		if mask, err = gauntlet.ParseMask(b, ctx.cfg.ProjectID); err != nil {
			return fmt.Errorf("%s: %w", maskFile, err)
		}
	}
	usage, flat, err := packUsage(oursUsage, barUsage, len(ours), len(bar))
	if err != nil {
		return err
	}
	side, err := gauntlet.DrawSide()
	if err != nil {
		return err
	}
	_, statErr := os.Stat(out)
	if err := gauntlet.BuildPack(out, ours, bar, side, question, store.DocsLanguage(ctx.repoDir), mask, usage); err != nil {
		return err
	}
	if err := recordJudgePack(ctx.repoDir, ctx.projDir, id, side, len(ours), pair); err != nil {
		if statErr != nil {
			_ = os.RemoveAll(out) // the folder was ours to make: no draw, no pack
		} else if es, _ := os.ReadDir(out); len(es) > 0 { // it was empty when we found it
			for _, e := range es {
				_ = os.RemoveAll(filepath.Join(out, e.Name()))
			}
		}
		return err
	}
	masked := ""
	if mask != nil {
		masked = ", masked with " + plural(mask.Len(), "pair")
	}
	flag, label := "", ""
	if pair != "" {
		flag, label = " --pair "+pair, ", pair "+pair
	}
	fmt.Fprintf(cmd.OutOrStdout(), "cerne: judge pack of %s built in %s (%s%s%s); the draw is in the backend — give the judge that folder, then run 'cerne gauntlet record %s%s --verdict <reply>'\n",
		id, out, plural(len(ours), "pair"), masked, label, id, flag)
	if flat != "" {
		fmt.Fprintln(cmd.OutOrStdout(), "cerne: in the record costs, "+flat)
	}
	return nil
}

// packUsage is the usage of the records judge-pack was given, one transcript
// per file, and what their sums took by the flat weights: one note for both
// sides, which says nothing of which record is which. nil with no transcript.
func packUsage(oursUsage, barUsage []string, ours, bar int) (*gauntlet.PackUsage, string, error) {
	if len(oursUsage)+len(barUsage) == 0 {
		return nil, "", nil
	}
	if len(oursUsage) != ours || len(barUsage) != bar {
		return nil, "", fmt.Errorf("%w (got %d and %d for %d and %d files)", gauntlet.ErrPackUsage, len(oursUsage), len(barUsage), ours, bar)
	}
	rows, note, err := usageRows(slices.Concat(oursUsage, barUsage))
	if err != nil {
		return nil, "", err
	}
	return &gauntlet.PackUsage{Ours: rows[:ours], Bar: rows[ours:]}, note, nil
}

// transcriptSum is one transcript's usage and what it came to.
type transcriptSum struct {
	usage    cost.Usage
	weighted float64
	pricer   *cost.Pricer // priced every model of the transcript
}

// transcriptSums reads each transcript and sums them all in one sum, so a table
// of them compares (F-0776): the flat one (old) when the split of any leaves
// tokens over. The first with no usage refuses, naming it.
func transcriptSums(paths []string) (sums []transcriptSum, old bool, err error) {
	for _, p := range paths {
		c, err := cost.ReadUsage(p)
		if err != nil {
			return nil, false, err
		}
		pricer := app.NewPricer()
		weighted := pricer.Sum(c.Counters, c.ByModel)
		old = old || !pricer.Covers(c.Counters, c.ByModel)
		sums = append(sums, transcriptSum{c, weighted, pricer})
	}
	for i := range sums {
		if old {
			sums[i].weighted = cost.OldWeighted(sums[i].usage.Counters)
		}
	}
	return sums, old, nil
}

// usageRows are the judge's rows of the transcripts, in order, and what their
// sums took by the flat weights.
func usageRows(paths []string) (rows []gauntlet.UsageRow, note string, err error) {
	sums, old, err := transcriptSums(paths)
	if err != nil {
		return nil, "", err
	}
	var flat []string
	for _, s := range sums {
		c := s.usage
		rows = append(rows, gauntlet.UsageRow{Weighted: s.weighted, Weights: ratesOf(s.pricer, old), Input: c.Input, CacheCreation: c.CacheCreation, CacheRead: c.CacheRead, Output: c.Output})
		flat = append(flat, s.pricer.Unpriced()...)
	}
	slices.Sort(flat)
	return rows, flatNote(slices.Compact(flat), old), nil
}

func newGauntletUsageCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "usage <path>...",
		Short: "Print the token counters and the weighted tokens of agent transcripts",
		Long: "Reads each <path> and prints its four counters (input, cache write, cache read, output) and the weighted tokens, " +
			"by the weights of 'cerne cost'. A path is a 'claude -p --output-format stream-json|json' output (the usage of its result line), " +
			"a Claude Code session JSONL (each message counted once) or a folder, whose *.jsonl files at any depth are summed (a session and its subagents). " +
			"For a judge's file built by hand; 'judge-pack --ours-usage/--bar-usage' does the same inside the pack. " +
			"A path with no readable usage exits non-zero and is named; it never counts as zero. --json prints an array of objects.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			type row struct {
				Weights       []models.ModelWeights `json:"model_weights"`
				OldSum        bool                  `json:"old_sum,omitempty"` // flat: a record has tokens no model is named for
				Path          string                `json:"path"`
				Weighted      float64               `json:"weighted"`
				Input         int64                 `json:"input"`
				CacheCreation int64                 `json:"cache_creation"`
				CacheRead     int64                 `json:"cache_read"`
				Output        int64                 `json:"output"`
			}
			sums, old, err := transcriptSums(args)
			if err != nil {
				return err
			}
			rows := make([]row, 0, len(args))
			for i, s := range sums {
				c := s.usage
				rows = append(rows, row{s.pricer.Applied(old), old, args[i], s.weighted, c.Input, c.CacheCreation, c.CacheRead, c.Output})
			}
			w := cmd.OutOrStdout()
			if asJSON {
				enc := json.NewEncoder(w)
				enc.SetIndent("", "  ")
				return enc.Encode(rows)
			}
			for _, r := range rows {
				note := flatNote(flatModels(r.Weights), r.OldSum)
				if note != "" {
					note = " (" + note + ")"
				}
				fmt.Fprintf(w, "%s  weighted=%s input=%d cache_write=%d cache_read=%d output=%d%s\n", r.Path, gauntlet.FormatWeighted(r.Weighted, doclang.EN), r.Input, r.CacheCreation, r.CacheRead, r.Output, note)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func newGauntletPassCmd() *cobra.Command {
	var dir, notes, ref string
	var amend bool
	cmd := &cobra.Command{
		Use:   "pass <id>",
		Short: "Record the next critic pass of a feature: the notes and HEAD, in the backend",
		Long: "Records the next pass of the critic in the backend at once: its number (the last plus one, from 1), " +
			"the whole text of --notes (the declared deviations and the disposition of each finding of the previous pass, " +
			"for this pass alone), the HEAD of the project repository and the time. " +
			"'cerne gauntlet artifact' then puts every pass's notes in the bundle and the diff since the previous pass in a DELTA fence. " +
			"--amend replaces the notes and HEAD of the last pass instead of opening another. " +
			"Refuses, writing nothing, for an unknown or finished feature and for a missing or empty notes file.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGauntletPass(cmd, dir, args[0], notes, ref, amend)
		},
	}
	cmd.Flags().StringVar(&notes, "notes", "", "file with the notes of this pass")
	_ = cmd.MarkFlagRequired("notes")
	cmd.Flags().StringVar(&ref, "ref", "", "branch or commit to record instead of HEAD, read without a checkout (default: HEAD)")
	cmd.Flags().BoolVar(&amend, "amend", false, "replace the notes and HEAD of the last pass instead of opening a new one")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

func runGauntletPass(cmd *cobra.Command, dir, id, notesPath, ref string, amend bool) error {
	if !gauntletIDRe.MatchString(id) {
		return fmt.Errorf("%q: %w", id, errGauntletBadID)
	}
	b, err := os.ReadFile(notesPath)
	if err != nil {
		return fmt.Errorf("reading --notes: %w", err)
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	head, err := gauntlet.Head(ctx.projDir, ref)
	if err != nil {
		return err
	}
	p, err := app.RecordPass(ctx.repoDir, ctx.projDir, id, string(b), head, amend, time.Now())
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "cerne: pass %d of %s recorded at %s\n", p.N, id, short(head))
	return nil
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func newGauntletLogCmd() *cobra.Command {
	var dir string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "log <id>",
		Short: "List the critic passes recorded for a feature and the judge's rounds of its result",
		Long: "Lists each pass recorded by 'cerne gauntlet pass' (number, date, short sha and its notes, indented; " +
			"with the counts of 'cerne gauntlet critic' when that pass number has them, majors and minors), then the rounds read from the result. " +
			"--json prints the same. Read-only; a finished feature is accepted.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGauntletLog(cmd, dir, args[0], asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

type gauntletLogCritic struct {
	Majors  int `json:"majors"`
	Fixed   int `json:"fixed"`
	Refuted int `json:"refuted"`
	Limits  int `json:"limits"`
	// nil for a pass recorded without minors: null, never zero.
	Minors       *int `json:"minors"`
	MinorFixed   *int `json:"minor_fixed"`
	MinorRefuted *int `json:"minor_refuted"`
	MinorLimits  *int `json:"minor_limits"`
}

func logCritic(p gauntlet.CriticPass) *gauntletLogCritic {
	c := &gauntletLogCritic{Majors: p.Majors, Fixed: len(p.Fixed), Refuted: len(p.Refuted), Limits: len(p.Limits), Minors: p.Minors}
	if p.Minors != nil {
		fixed, refuted, limits := len(p.MinorFixed), len(p.MinorRefuted), len(p.MinorLimits)
		c.MinorFixed, c.MinorRefuted, c.MinorLimits = &fixed, &refuted, &limits
	}
	return c
}

func (c gauntletLogCritic) String() string {
	severity := func(n int, noun string, fixed, refuted, limits int) string {
		return fmt.Sprintf("%s (%d fixed, %d refuted, %d limits)", plural(n, noun), fixed, refuted, limits)
	}
	minors := "minors: no record"
	if c.Minors != nil {
		minors = severity(*c.Minors, "minor", *c.MinorFixed, *c.MinorRefuted, *c.MinorLimits)
	}
	return severity(c.Majors, "major", c.Fixed, c.Refuted, c.Limits) + "; " + minors
}

type gauntletLogPass struct {
	store.GauntletPass
	Critic *gauntletLogCritic `json:"critic,omitempty"`
}

// emptyLog says which passes the log lists, so that a card with only critic
// passes does not read as if they were lost.
func emptyLog(id string, criticPasses int) string {
	s := id + " has no pass of 'cerne gauntlet pass' recorded and no round in its result"
	if criticPasses > 0 {
		s += fmt.Sprintf("; 'cerne gauntlet critic' recorded %d, listed here only with the notes of 'cerne gauntlet pass'", criticPasses)
	}
	return s
}

func runGauntletLog(cmd *cobra.Command, dir, id string, asJSON bool) error {
	if !gauntletIDRe.MatchString(id) {
		return fmt.Errorf("%q: %w", id, errGauntletBadID)
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	if _, err := store.LoadFeature(ctx.repoDir, id); err != nil {
		return fmt.Errorf("feature %s: %w", id, err)
	}
	hist, err := store.LoadGauntlet(ctx.repoDir, id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	counts, err := app.CriticPasses(ctx.repoDir, id)
	if err != nil {
		return err
	}
	passes := []gauntletLogPass{}
	for _, p := range hist.Passes {
		lp := gauntletLogPass{GauntletPass: p}
		for _, c := range counts {
			if c.N == p.N {
				lp.Critic = logCritic(c)
			}
		}
		passes = append(passes, lp)
	}
	rounds := lint.GauntletRoundList([]byte(readFeatureDoc(ctx.repoDir, id, "result.md")))
	if rounds == nil {
		rounds = []lint.RoundOutcome{}
	}
	w := cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			ID     string              `json:"id"`
			Passes []gauntletLogPass   `json:"passes"`
			Rounds []lint.RoundOutcome `json:"rounds"`
		}{id, passes, rounds})
	}
	if len(passes) == 0 && len(rounds) == 0 {
		fmt.Fprintln(w, emptyLog(id, len(counts)))
	}
	for _, p := range passes {
		fmt.Fprintf(w, "Pass %d  %s  %s\n", p.N, p.At, short(p.Head))
		if c := p.Critic; c != nil {
			fmt.Fprintf(w, "  critic: %s\n", c)
		}
		for _, l := range strings.Split(strings.TrimRight(p.Notes, "\n"), "\n") {
			fmt.Fprintf(w, "    %s\n", l)
		}
	}
	for _, r := range rounds {
		fmt.Fprintf(w, "Round %d: %s\n", r.N, cmp.Or(r.Outcome, "unread"))
	}
	return nil
}

// ratesOf are the rates a record's sum applied: each model's, or the flat ones.
func ratesOf(p *cost.Pricer, old bool) []models.Weights {
	if old {
		return []models.Weights{models.OldWeights()}
	}
	var out []models.Weights
	for _, w := range p.Weights() {
		out = append(out, w.Weights)
	}
	return out
}

// noWeightsNote says which models were summed by the flat weights for want of
// their own; "" when none was.
func noWeightsNote(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "flat weights for " + strings.Join(names, ", ") + ": no weights in the model catalog"
}

// flatNote says what a transcript's weighted sum took by the flat weights: the
// models with none of their own and the tokens no model is named for.
func flatNote(names []string, old bool) string {
	var notes []string
	if note := noWeightsNote(names); note != "" {
		notes = append(notes, note)
	}
	if old {
		notes = append(notes, "flat weights for every record: one has tokens no model is named for")
	}
	return strings.Join(notes, "; ")
}

// flatModels names the models weighed by the flat weights.
func flatModels(weights []models.ModelWeights) []string {
	var out []string
	for _, w := range weights {
		if w.Old {
			out = append(out, w.Model)
		}
	}
	return out
}
