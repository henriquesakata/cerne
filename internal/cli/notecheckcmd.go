package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// newNoteCheckCmd is local: it reads the marks of this checkout (F-0754).
func newNoteCheckCmd(dir *string) *cobra.Command {
	var record string
	cmd := &cobra.Command{
		Use:   "check <note-id>",
		Short: "Have another agent try to break the rule of a note whose check is marked in the code",
		Long: "A test, a lint rule, a hook or a CI job that confirms the rule of a note says so in a comment next to it, " +
			"'cerne:enforces N-NNNN'. The mark has no effect until another agent tries to break the rule and the check catches " +
			"every common mistake tried. One that switches it off in a versioned file is kept apart, for who reviews the diff, and so is a rare hole, with the reason. Without a flag, prints the request for that agent: the rule, the check and how to run it. " +
			"--record keeps what it tried, from a JSON file in the format the request shows; whoever wrote the mark is " +
			"refused. A change in the file of the check or in the note asks for a new check.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			id, cacheDir, w := domain.CanonicalID(args[0]), filepath.Dir(ctx.repoDir), cmd.OutOrStdout()
			if record == "" {
				req, err := app.RuleCheckRequest(ctx.repoDir, ctx.projDir, id)
				if err != nil {
					return err
				}
				fmt.Fprint(w, req)
				return nil
			}
			data, err := os.ReadFile(record)
			if err != nil {
				return err
			}
			var in app.RuleCheckInput
			dec := json.NewDecoder(bytes.NewReader(data))
			dec.DisallowUnknownFields() // a misspelled "caught" would read as false
			if err := dec.Decode(&in); err != nil {
				return fmt.Errorf("%s: %w — 'cerne note check %s' shows the format", record, err, id)
			}
			k, err := app.RecordRuleCheck(ctx.repoDir, ctx.projDir, cacheDir, id, in)
			if err != nil {
				return err
			}
			common, off, rare := 0, 0, 0
			for _, a := range k.Attempts {
				switch {
				case a.Rare != "":
					rare++
				case a.Bypass == "":
					common++
				case !a.Caught:
					off++
				}
			}
			if k.Caught {
				fmt.Fprintf(w, "✓ %s: %s caught the %d common mistake(s) tried — the check counts until the file or the note changes\n", id, k.File, common)
			} else {
				fmt.Fprintf(w, "✗ %s: an attempt went through %s — the note keeps arriving, and the check goes back to who wrote it with the attempt ('cerne show %s')\n", id, k.File, id)
			}
			if off > 0 {
				fmt.Fprintf(w, "%d more switched it off in a versioned file: that is for who reviews the diff to refuse, and does not fail the check\n", off)
			}
			if rare > 0 {
				fmt.Fprintf(w, "%d rare hole(s) kept with the reason, which does not fail the check: 'cerne show %s'\n", rare, id)
			}
			if k.MarkAuthor == store.MarkAuthorUnknown {
				fmt.Fprintln(w, "author of the mark unknown: cerne could not tell that the check is another agent's")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&record, "record", "", "JSON file with the attempts to record")
	return cmd
}
