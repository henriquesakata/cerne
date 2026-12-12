package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// newGapsCmd is `cerne gaps` (F-0604): the queries nobody answered, read from
// this machine's query log, so an agent that knows the answer can record it.
func newGapsCmd() *cobra.Command {
	var dir, days string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "gaps",
		Short: "List the searches that found nothing and have not found anything since",
		Long: "Lists the searches and asks of the last --days days (default 7, 1 to 365) that returned no result, " +
			"grouped by normalized text, with how many times, the first and the last. A query that found results " +
			"after its last miss is dropped and counted. The list comes from this machine's query log only. " +
			"--json for structured output.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := strconv.Atoi(days)
			if err != nil || n < 1 || n > 365 {
				return fmt.Errorf("--days must be a whole number from 1 to 365, got %q", days)
			}
			ctx, err := resolvePaths(dir)
			if err != nil {
				return err
			}
			r := app.Gaps(filepath.Dir(ctx.repoDir), time.Now(), n)
			w := cmd.OutOrStdout()
			if asJSON {
				enc := json.NewEncoder(w)
				enc.SetIndent("", "  ")
				return enc.Encode(r)
			}
			printGaps(w, r)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().StringVar(&days, "days", "7", "window in days, 1 to 365")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return verbs.MarkChat(cmd)
}

func printGaps(w io.Writer, r app.GapsReport) {
	if r.LogSince == nil {
		fmt.Fprintln(w, "No queries recorded on this machine yet: the list comes from this machine's query log, and searches from other machines are not in it.")
		return
	}
	fmt.Fprintf(w, "Searches with no answer in the last %d days. Source: this machine's query log, since %s; searches from other machines are not in it.\n",
		r.Days, r.LogSince.Local().Format("2006-01-02 15:04"))
	if len(r.Gaps) == 0 {
		fmt.Fprintln(w, "None.")
	}
	for _, g := range r.Gaps {
		fmt.Fprintf(w, "  %dx  %s  (first %s, last %s)\n", g.Count, g.Query,
			g.First.Local().Format("2006-01-02 15:04"), g.Last.Local().Format("2006-01-02 15:04"))
	}
	if r.Filled > 0 {
		noun := "queries"
		if r.Filled == 1 {
			noun = "query"
		}
		fmt.Fprintf(w, "%d %s left the list: the same text found results after its last miss.\n", r.Filled, noun)
	}
	fmt.Fprintln(w, `Next: search again before recording (cerne search "<query>"); if it still finds nothing and you know the answer, record it with cerne note new (MCP: note_new).`)
}
