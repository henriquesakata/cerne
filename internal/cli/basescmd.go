package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// The commands that link, list and unlink a base (F-0763).

func newBackendLinkCmd(dir *string) *cobra.Command {
	var branch string
	cmd := &cobra.Command{
		Use:   "link <name> <url>",
		Short: "Link another project's documentation backend, to read its knowledge",
		Long: "Tests the access to <url>, makes a read-only copy of it with its index and only then records it in " +
			"knowledge.bases of .cernerc; if a step fails nothing is recorded. <name> is what goes before the colon in an " +
			"id: after 'cerne backend link plat <url>', 'cerne show plat:N-0136' opens a note of that base. The name takes " +
			"lower-case letters, digits and hyphens, starting with a letter. A relative path starts at the .cernerc folder. " +
			"The address carries no password: git's own credentials of this machine are used. A person's act: a base puts " +
			"text from outside the project in front of the agent. Commit .cernerc afterwards.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := app.CheckHumanSetting(project.BasesSetting); err != nil {
				return err
			}
			ctx, err := resolvePaths(*dir)
			if err != nil {
				return err
			}
			b, err := app.LinkBase(ctx.projDir, args[0], args[1], branch)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "Linked %s (%s, branch %s): copy from %s with %s.\n", b.Name, backendForDisplay(b.Backend), b.Branch, app.CopyDate(b.SyncedAt), countLine(baseCounts(b.RepoDir)))
			fmt.Fprintf(w, "Open one of its documents with 'cerne show %s:<id>'. Commit .cernerc so the other checkouts link it too.\n", b.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&branch, "branch", "", "backend branch holding the documentation (default main)")
	return cmd
}

func newBackendUnlinkCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "unlink <name>",
		Short: "Unlink a base and say how many of the project's documents cite it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := app.CheckHumanSetting(project.BasesSetting); err != nil {
				return err
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			citing, err := citingDocs(ctx.repoDir, args[0])
			if err != nil {
				return err
			}
			if err := app.UnlinkBase(ctx.projDir, args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Unlinked %s. %d document(s) of this project cite it: their %s:<id> no longer opens. Commit .cernerc.\n", args[0], len(citing), args[0])
			for _, rel := range citing {
				fmt.Fprintf(cmd.OutOrStdout(), "  %s\n", rel)
			}
			return nil
		},
	}
}

// citingDocs lists the project's documents that name an id of the base, by
// their path in the backend.
func citingDocs(repoDir, name string) ([]string, error) {
	var citing []string
	err := filepath.WalkDir(filepath.Join(repoDir, "content"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		data, err := os.ReadFile(p)
		if err == nil && domain.CitesBase(name, string(data)) {
			var rel string
			if rel, err = filepath.Rel(repoDir, p); err == nil {
				citing = append(citing, filepath.ToSlash(rel))
			}
		}
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return citing, err
}

// listedBase is one base of 'cerne backend list --json'.
type listedBase struct {
	Name       string         `json:"name"`
	Backend    string         `json:"backend"`
	Branch     string         `json:"branch"`
	Components []string       `json:"components,omitempty"`
	SyncedAt   *time.Time     `json:"synced_at,omitempty"`
	Counts     map[string]int `json:"counts,omitempty"`
	Notice     string         `json:"notice,omitempty"`
}

func newBackendListCmd(dir *string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the linked bases, the date of each copy and what it holds",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolvePaths(*dir)
			if err != nil {
				return err
			}
			bases, notices := app.OpenBases(ctx.projDir)
			list := []listedBase{}
			for _, b := range bases {
				l := listedBase{Name: b.Name, Backend: backendForDisplay(b.Backend), Branch: b.Branch, Components: b.Components, Notice: b.Notice}
				if b.RepoDir != "" {
					l.SyncedAt, l.Counts = &b.SyncedAt, baseCounts(b.RepoDir)
				}
				list = append(list, l)
			}
			w := cmd.OutOrStdout()
			if len(bases) == 0 {
				printNotices(cmd.ErrOrStderr(), notices)
			}
			if asJSON {
				enc := json.NewEncoder(w)
				enc.SetIndent("", "  ")
				return enc.Encode(list)
			}
			if len(list) == 0 && len(notices) == 0 {
				fmt.Fprintln(w, "No linked bases. A person links one with: cerne backend link <name> <url>")
			}
			for _, l := range list {
				fmt.Fprintf(w, "%s  %s (branch %s)\n", l.Name, l.Backend, l.Branch)
				if len(l.Components) > 0 {
					fmt.Fprintf(w, "  components: %s\n", strings.Join(l.Components, ", "))
				}
				if l.SyncedAt != nil {
					fmt.Fprintf(w, "  copy from %s: %s\n", app.CopyDate(*l.SyncedAt), countLine(l.Counts))
					if len(l.Components) == 0 { // F-0765
						fmt.Fprintf(w, "  all its %d active note(s) compete for the lines of 'cerne context': 'components' in knowledge.bases narrows it\n", l.Counts["note"])
					}
				}
				if l.Notice != "" {
					fmt.Fprintf(w, "  %s\n", l.Notice)
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return cmd
}

// baseCounts is what a copy holds in force, per kind that opens.
func baseCounts(repoDir string) map[string]int {
	counts := map[string]int{}
	notes, _ := store.LoadAllNotes(repoDir)
	for _, n := range notes {
		if n.State == domain.NoteActive {
			counts["note"]++
		}
	}
	decisions, _ := store.LoadAllDecisions(repoDir)
	for _, d := range decisions {
		if d.State == domain.DecisionActive {
			counts["decision"]++
		}
	}
	runbooks, _ := store.LoadAllRunbooks(repoDir)
	for _, r := range runbooks {
		if r.State == domain.RunbookActive {
			counts["runbook"]++
		}
	}
	refs, _ := store.LoadAllReferences(repoDir)
	for _, r := range refs {
		if r.State == domain.ReferenceCurrent {
			counts["reference"]++
		}
	}
	research, _ := store.LoadReadableResearch(repoDir)
	counts["research"] = len(research)
	return counts
}

func countLine(c map[string]int) string {
	return fmt.Sprintf("%d note(s), %d decision(s), %d runbook(s), %d reference(s), %d research",
		c["note"], c["decision"], c["runbook"], c["reference"], c["research"])
}

func printNotices(w io.Writer, notices []string) {
	for _, n := range notices {
		fmt.Fprintf(w, "cerne: %s\n", n)
	}
}
