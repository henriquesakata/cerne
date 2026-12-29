package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
)

func newSkillCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Install cerne's skills into a project (Claude Code, plus Cursor/Codex/Gemini when detected)",
	}
	cmd.AddCommand(newSkillInstallCmd())
	cmd.AddCommand(newSkillSyncCmd())
	cmd.AddCommand(newSkillPromoteCmd())
	cmd.AddCommand(newSkillDemoteCmd())
	cmd.AddCommand(newSkillSyncOptionalCmd())
	return cmd
}

func newSkillSyncOptionalCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "sync-optional",
		Short:  "git-hook plumbing: make the Superpowers-based skills match skills.superpowers (F-0545)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runSkillSyncOptional(cmd.OutOrStdout(), cmd.ErrOrStderr())
			return nil
		},
	}
}

// runSkillSyncOptional is what the post-merge, post-checkout and post-rewrite
// hooks run at the root of the tree git just updated (F-0545): the optional
// skills alone follow the .cernerc there, under the same hooks.auto_refresh
// rule as the session start. One line says what changed, one line on stderr
// what could not be done; nothing is printed when everything already matches,
// and it never fails the git command.
func runSkillSyncOptional(out, errOut io.Writer) {
	if !project.AutoRefresh(".") {
		return
	}
	var changed, failed []string
	for _, r := range skills.SyncOptional(".", hooks.DetectProviders(".")...) {
		switch r.Status {
		case skills.StatusUnchanged:
		case skills.StatusSkipped:
			failed = append(failed, r.Path+": "+r.Note)
		default:
			changed = append(changed, r.Skill+" "+string(r.Status)+" in "+r.Path)
		}
	}
	if len(changed) > 0 {
		fmt.Fprintf(out, "cerne: Superpowers skills synced with skills.superpowers: %s\n", strings.Join(changed, ", "))
	}
	if len(failed) > 0 {
		fmt.Fprintf(errOut, "cerne: Superpowers skills not synced with skills.superpowers: %s\n", strings.Join(failed, "; "))
	}
}

func newSkillInstallCmd() *cobra.Command {
	var dir string
	var providers []string
	var superpowers bool
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install/update the canonical cerne skills under .claude/skills/ and the detected agents' folders",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var choice *bool // nil: the flag was not given, the choice stays as it is
			if cmd.Flags().Changed("superpowers") {
				choice = &superpowers
			}
			return runSkillInstall(cmd, dir, providers, choice)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	cmd.Flags().StringSliceVar(&providers, "provider", nil, "agents to install for (claude|cursor|codex|gemini|copilot|droid); default: every agent whose folder the project has, plus claude when .claude/ exists, claude is on the PATH or no other agent is found. Without claude, nothing is written under .claude/ (F-0527)")
	cmd.Flags().BoolVar(&superpowers, "superpowers", false, "also install cerne-brainstorming and cerne-writing-plans (adapted from obra/superpowers, MIT) and record the choice in .cernerc, so every renewal keeps them; --superpowers=false deletes both and the choice (F-0542)")
	return cmd
}

func newSkillSyncCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Materialize promoted notes/runbooks as generated agent skills",
		Long:  "Reconciles the learned-* namespace under .claude/skills/ against the active notes and runbooks a person promoted with 'cerne skill promote': one generated skill per entity, everything else under learned-* removed. Generated skills are tool-managed — edit the entity in the backend and re-run the sync, never the generated file.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSkillSync(cmd, dir)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	return cmd
}

func runSkillSync(cmd *cobra.Command, dir string) error {
	ctx, err := resolvePaths(dir)
	if err != nil {
		return err
	}
	off := !project.LearnedSkills(ctx.projDir)
	results, err := syncLearned(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	if off {
		printSkillResults(cmd.OutOrStdout(), results)
		fmt.Fprintln(cmd.OutOrStdout(), learnedOffNote)
		return nil
	}
	if len(results) == 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "No promoted entities to materialize (a person runs 'cerne skill promote <id> --name \"<what it does>\"').")
		return nil
	}
	printSkillResults(cmd.OutOrStdout(), results)
	printMigrationNote(cmd.OutOrStdout(), results)
	return nil
}

// learnedOffNote is what a sync says when skills.learned is off.
const learnedOffNote = "Learned skills are turned off (skills.learned = false), so no learned-* folder is written. Turn them back on with 'cerne settings set skills.learned true --scope project'."

// syncLearned reconciles the learned-* folders with the promoted entities, or
// removes them all when skills.learned is off. Two entities on one folder:
// the lower id keeps it and a warning goes to errOut. The folders in skip are
// left as they are.
func syncLearned(ctx projCtx, errOut io.Writer, skip ...string) ([]skills.Result, error) {
	if !project.LearnedSkills(ctx.projDir) {
		// skills.learned is off, in a .cernerc another clone may have committed:
		// the generated folders go and nothing is written (F-0663).
		return skills.RemoveLearned(ctx.projDir, skip...)
	}
	items, err := skills.LoadPromoted(ctx.repoDir)
	if err != nil {
		return nil, err
	}
	for _, w := range skills.LearnedCollisions(items) {
		fmt.Fprintf(errOut, "warning: %s\n", w)
	}
	return skills.SyncLearned(ctx.projDir, items, skip...)
}

func newSkillPromoteCmd() *cobra.Command {
	var dir, name string
	cmd := &cobra.Command{
		Use:   "promote <id>",
		Short: "Turn an active note or runbook into an agent skill under a short name (a person's call)",
		Long:  "Records the short name on the note or runbook and creates its learned-<name> folder at once. The name says what the skill does, in a few words; it becomes the folder and the skill name (64 characters at most with the learned- prefix, no two entities share one). Only a person promotes: an agent is refused and gets the command to hand over. 'cerne skill demote <id>' undoes it.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSkillSet(cmd, dir, args[0], &name)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	cmd.Flags().StringVar(&name, "name", "", "short name of the skill, what it does")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func newSkillDemoteCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "demote <id>",
		Short: "Take a promoted note or runbook out of the agent skills (the note stays)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSkillSet(cmd, dir, args[0], nil)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	return cmd
}

// runSkillSet promotes id under *name, or demotes it when name is nil, and
// reconciles the folders right away.
func runSkillSet(cmd *cobra.Command, dir, id string, name *string) error {
	ctx, err := resolvePaths(dir)
	if err != nil {
		return err
	}
	if name != nil {
		err = app.PromoteEntitySkill(ctx.repoDir, ctx.projDir, id, *name)
	} else {
		err = app.DemoteEntitySkill(ctx.repoDir, ctx.projDir, id)
	}
	if err != nil {
		return err
	}
	if !project.LearnedSkills(ctx.projDir) {
		fmt.Fprintln(cmd.OutOrStdout(), learnedOffNote)
		return nil
	}
	results, err := syncLearned(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	printSkillResults(cmd.OutOrStdout(), results)
	printMigrationNote(cmd.OutOrStdout(), results)
	return nil
}

// printMigrationNote says how many learned-* folders a sync dropped because no
// promoted entity backs them, and how to promote one (F-0663).
func printMigrationNote(out io.Writer, results []skills.Result) {
	seen := map[string]bool{}
	for _, r := range results {
		if r.Status == skills.StatusRemoved {
			seen[r.Skill] = true
		}
	}
	if len(seen) == 0 {
		return
	}
	noun := "skill"
	if len(seen) > 1 {
		noun = "skills"
	}
	fmt.Fprintf(out, "Removed %d learned %s whose note or runbook is no longer promoted; promote one with: cerne skill promote <id> --name \"<what it does>\"\n", len(seen), noun)
}

// skillStatusLabel maps an install outcome to its label.
var skillStatusLabel = map[skills.Status]string{
	skills.StatusCreated:   "created",
	skills.StatusUpdated:   "updated",
	skills.StatusUnchanged: "up to date",
}

func runSkillInstall(cmd *cobra.Command, dir string, providerNames []string, superpowers *bool) error {
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		dir = wd
	}
	// F-0542: the choice is written before the install reads it, through the
	// one path cerne settings and the settings screen take too (F-0544).
	if superpowers != nil {
		removed, err := skills.SetSuperpowers(dir, *superpowers)
		printSkillResults(cmd.OutOrStdout(), removed)
		if err != nil {
			return err
		}
	}
	agents := hooks.DefaultProviders(dir) // F-0630: the agents the project has
	if len(providerNames) > 0 {
		agents = nil
		for _, name := range providerNames {
			agents = append(agents, hooks.Provider(name))
		}
	}
	det := slices.DeleteFunc(slices.Clone(agents), func(p hooks.Provider) bool { return p == hooks.ProviderClaude })
	results, err := skills.InstallAgents(dir, agents...)
	if err != nil {
		return err
	}
	printSkillResults(cmd.OutOrStdout(), results)
	printAgentLines(cmd.OutOrStdout(), dir, results, det)
	return nil
}

// printSkillResults writes one status line per installed asset. Shared by
// `cerne skill install` and `cerne init`. A skipped or kept asset prints its
// manual step, a removed one with a note says why.
func printSkillResults(out io.Writer, results []skills.Result) {
	for _, r := range results {
		label := skillStatusLabel[r.Status]
		if label == "" {
			label = string(r.Status)
		}
		path := r.Path
		if path == "" {
			path = ".claude/skills/" + r.Skill
		}
		if r.Status == skills.StatusSkipped || r.Status == skills.StatusKept {
			fmt.Fprintf(out, "%s: %s (%s) — %s\n", r.Skill, label, path, r.Note)
			continue
		}
		if r.Status == skills.StatusRemoved && r.Note != "" {
			fmt.Fprintf(out, "%s: removed from %s — %s\n", r.Skill, path, r.Note)
			continue
		}
		fmt.Fprintf(out, "%s: %s in %s\n", r.Skill, label, path)
	}
}

// printAgentLines writes the per-agent guide summary (every agent, detected or
// not). Shared by `cerne skill install` and `cerne init`.
func printAgentLines(out io.Writer, projDir string, results []skills.Result, detected []hooks.Provider) {
	for _, l := range skills.AgentLines(projDir, results, detected) {
		fmt.Fprintln(out, l)
	}
}
