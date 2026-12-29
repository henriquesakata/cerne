package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// newSettingsCmd is the CLI face of the settings registry (F-0314): the same
// ResolveSettings/SetSetting/UnsetSetting the ui's /settings endpoint calls.
func newSettingsCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "settings",
		Short: "Read and write cerne settings (project > host > default)",
		Long: "Every key is declared in one registry. Its value resolves project (.cernerc) > host " +
			"(settings.toml in the user config dir) > the declared default, and the winning scope is reported.",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", ".", "project directory")
	cmd.AddCommand(newSettingsListCmd(&dir), newSettingsGetCmd(&dir), newSettingsSetCmd(&dir), newSettingsUnsetCmd(&dir))
	return cmd
}

func newSettingsListCmd(dir *string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List every setting with its value, default and origin scope",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			view := project.ResolveSettings(*dir)
			out := cmd.OutOrStdout()
			if asJSON {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(app.WithGauntletCost(view, *dir))
			}
			w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
			fmt.Fprintln(w, "KEY\tTYPE\tVALUE\tDEFAULT\tORIGIN")
			for _, s := range view.Settings {
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", s.ID, s.Type, settingText(s.Value), settingText(s.Default), s.Origin)
			}
			w.Flush()
			fmt.Fprintln(out)
			printGauntletCost(out, *dir)
			for _, scope := range []string{project.ScopeProject, project.ScopeHost} {
				if f, ok := view.Files[scope]; ok {
					fmt.Fprintf(out, "%s: %s\n", scope, f)
				}
			}
			// The values a higher scope shadows (git config --list --show-scope
			// shows every one): what changes if the winner is unset.
			for _, s := range view.Settings {
				for _, scope := range []string{project.ScopeProject, project.ScopeHost} {
					if v, ok := s.Stored[scope]; ok && scope != s.Origin {
						fmt.Fprintf(out, "overridden: %s = %s in %s scope (%s) — %s wins\n", s.ID, settingText(v), scope, view.Files[scope], s.Origin)
					}
				}
			}
			printSettingProblems(cmd.ErrOrStderr(), view, "")
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the registry with resolved values as JSON")
	return cmd
}

func newSettingsGetCmd(dir *string) *cobra.Command {
	var showOrigin, showScope, all bool
	cmd := &cobra.Command{
		Use:   "get <key>",
		Short: "Print a setting's effective value",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			view := project.ResolveSettings(*dir)
			s, err := findResolved(view, args[0])
			if err != nil {
				return err
			}
			// Fail only when this key's own value is broken in a scope that
			// outranks the one it fell back to: the user's value did not take.
			for _, p := range s.Invalid {
				if scopeRank[p.Scope] < scopeRank[s.Origin] {
					// A scope the key does not take (F-0333) is a scope
					// refusal, not a type mismatch.
					why := fmt.Errorf("%w: want %s", project.ErrInvalidSettingValue, s.Type)
					if !slices.Contains(s.Scopes, p.Scope) {
						why = fmt.Errorf("%w %q (allowed: %s)", project.ErrSettingScope, p.Scope, strings.Join(s.Scopes, ", "))
					}
					return fmt.Errorf("%s = %s in %s scope (%s): %w", s.ID, p.Raw, p.Scope, p.File, why)
				}
			}
			defer printSettingProblems(cmd.ErrOrStderr(), view, s.ID)
			printGetNotes(cmd.ErrOrStderr(), *dir, s.ID)
			// The effective value or, with --all, every scope's in precedence
			// order (git config --get-all); a key no scope sets is its default.
			scopes, values := []string{s.Origin}, []any{s.Value}
			if all && s.Origin != project.OriginDefault {
				scopes, values = nil, nil
				for _, scope := range []string{project.ScopeProject, project.ScopeHost} {
					if v, ok := s.Stored[scope]; ok {
						scopes, values = append(scopes, scope), append(values, v)
					}
				}
			}
			// git config's layout: --show-scope, then --show-origin, then the value.
			out := cmd.OutOrStdout()
			for i, scope := range scopes {
				if showScope {
					fmt.Fprintf(out, "%s\t", scope)
				}
				if showOrigin {
					origin := scope // "default" or "detected" when no file holds the value
					if f, ok := view.Files[scope]; ok {
						origin = "file:" + f
					}
					fmt.Fprintf(out, "%s\t", origin)
				}
				fmt.Fprintln(out, settingText(values[i]))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "print the value of every scope that sets the key, winner first")
	cmd.Flags().BoolVar(&showOrigin, "show-origin", false, `prefix the value with the file it came from ("file:<path>", or "default")`)
	cmd.Flags().BoolVar(&showScope, "show-scope", false, "prefix the value with the scope it came from (project, host or default)")
	return cmd
}

// printGauntletCost writes what the Gauntlet costs, said where a person turns
// it on (F-0772).
func printGauntletCost(w io.Writer, dir string) {
	fmt.Fprintln(w, app.ProjectGauntletCostText(dir)+".")
}

// printGetNotes writes what get says beside the value: stderr only, so stdout
// stays the value.
func printGetNotes(w io.Writer, dir, id string) {
	// F-0728
	if diffs, _ := project.SettingsElsewhere(dir, id); len(diffs[id]) > 0 {
		where := "another worktree"
		if n := len(diffs[id]); n > 1 {
			where = fmt.Sprintf("%d other worktrees", n)
		}
		fmt.Fprintf(w, "note: %s has another value in %s, not in effect here: %s\n", id, where, project.DescribeElsewhere(diffs[id]))
	}
	if id == "gates.gauntlet" {
		printGauntletCost(w, dir)
	}
}

func newSettingsSetCmd(dir *string) *cobra.Command {
	var scope string
	cmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Write a setting in one scope",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := app.CheckHumanSetting(args[0]); err != nil {
				return err
			}
			res, err := app.SetSetting(*dir, args[0], scope, args[1])
			out := cmd.OutOrStdout()
			printSkillResults(out, res) // skills.superpowers moves skill folders (F-0544)
			if err != nil {
				return err
			}
			s, file, warn := writtenSetting(cmd, *dir, args[0], scope)
			defer warn()
			fmt.Fprintf(out, "set %s = %s in %s scope (%s)\n", args[0], args[1], scope, file)
			if s.Origin != scope {
				// Only the project scope outranks another: say why the value did not take.
				fmt.Fprintf(out, "note: overridden by %s scope (effective: %v)\n", s.Origin, s.Value)
			}
			printOnlyThisCopy(out, *dir, scope, file)
			return nil
		},
	}
	cmd.Flags().StringVar(&scope, "scope", "", "where to write: project (.cernerc) or host (settings.toml)")
	cmd.MarkFlagRequired("scope")
	return cmd
}

func newSettingsUnsetCmd(dir *string) *cobra.Command {
	var scope string
	cmd := &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove a setting from one scope",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := app.CheckHumanSetting(args[0]); err != nil {
				return err
			}
			res, err := app.UnsetSetting(*dir, args[0], scope)
			printSkillResults(cmd.OutOrStdout(), res)
			if err != nil {
				return err
			}
			s, file, warn := writtenSetting(cmd, *dir, args[0], scope)
			defer warn()
			fmt.Fprintf(cmd.OutOrStdout(), "unset %s from %s scope (%s)\neffective: %v (%s)\n", args[0], scope, file, s.Value, s.Origin)
			printOnlyThisCopy(cmd.OutOrStdout(), *dir, scope, file)
			return nil
		},
	}
	cmd.Flags().StringVar(&scope, "scope", "", "where to remove it from: project (.cernerc) or host (settings.toml)")
	cmd.MarkFlagRequired("scope")
	return cmd
}

// printOnlyThisCopy says, after a project write in a repository with other
// worktrees, that they do not see it yet (F-0728).
func printOnlyThisCopy(w io.Writer, dir, scope, file string) {
	if scope != project.ScopeProject {
		return
	}
	if _, others := project.SettingsElsewhere(dir); others {
		// A worktree with no .cernerc of its own reads the main checkout's, so
		// only those with one are said to wait for the merge.
		fmt.Fprintf(w, "note: this write changed only %s; worktrees with their own .cernerc get it once it is committed and merged\n", file)
	}
}

// scopeRank orders the origins by precedence.
var scopeRank = map[string]int{project.ScopeProject: 0, project.ScopeHost: 1, project.OriginDefault: 2, project.OriginDetected: 2}

// writtenSetting re-resolves id after a write that landed and returns it with
// the file behind scope, plus warn, which prints what the re-read tripped on
// (an unreadable scope file, a bad value of id) to stderr: the write's own
// result stands.
func writtenSetting(cmd *cobra.Command, dir, id, scope string) (project.ResolvedSetting, string, func()) {
	view := project.ResolveSettings(dir)
	s, _ := findResolved(view, id) // the write already validated id
	return s, view.Files[scope], func() { printSettingProblems(cmd.ErrOrStderr(), view, id) }
}

// printSettingProblems writes one warning per problem the resolution skipped:
// each scope file it could not read, and the bad stored values of key id (of
// every key when id is empty).
func printSettingProblems(w io.Writer, view project.SettingsView, id string) {
	for _, e := range view.Errors {
		fmt.Fprintf(w, "warning: %s scope ignored (%s): %s\n", e.Scope, e.File, e.Error)
	}
	for _, s := range view.Settings {
		if id != "" && s.ID != id {
			continue
		}
		for _, p := range s.Invalid {
			fmt.Fprintf(w, "warning: %s = %s in %s scope ignored (%s): %s\n", s.ID, p.Raw, p.Scope, p.File, p.Error)
		}
	}
}

func findResolved(view project.SettingsView, id string) (project.ResolvedSetting, error) {
	for _, s := range view.Settings {
		if s.ID == id {
			return s, nil
		}
	}
	ids := make([]string, len(view.Settings))
	for i, s := range view.Settings {
		ids[i] = s.ID
	}
	return project.ResolvedSetting{}, fmt.Errorf("%w %q (known: %s)", project.ErrUnknownSetting, id, strings.Join(ids, ", "))
}

// settingText prints a value the way it is typed in: a records or a string
// list as compact JSON (what 'settings set' takes), anything else as is.
func settingText(v any) string {
	switch v.(type) {
	case []map[string]string, []string:
		b, _ := json.Marshal(v)
		return string(b)
	}
	return fmt.Sprint(v)
}
