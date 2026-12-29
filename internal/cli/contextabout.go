package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// errContextArgs refuses a call of cerne context that names neither one card
// nor questions.
var errContextArgs = errors.New("cerne context takes a card id or --about questions")

// aboutFlags are the flags of cerne context that ask questions.
type aboutFlags struct {
	dir       string
	questions []string
	files     []string
	budget    int
	asJSON    bool
}

// checkContextArgs takes exactly one of a card id and questions; --file only
// goes with questions, and no question is empty.
func checkContextArgs(ids []string, asked bool, f aboutFlags) error {
	switch {
	case asked && len(ids) > 0:
		return fmt.Errorf("%w: not both", errContextArgs)
	case !asked && len(f.files) > 0:
		return fmt.Errorf("%w: --file only adds to --about", errContextArgs)
	case !asked && len(ids) == 0:
		return fmt.Errorf("%w: name one of them", errContextArgs)
	case slices.ContainsFunc(f.questions, func(q string) bool { return strings.TrimSpace(q) == "" }):
		return fmt.Errorf("%w: a question is empty", errContextArgs)
	}
	return nil
}

// runContextAbout prints what the base knows about some questions, before a
// card exists (F-0774). Offline as cerne search is, building the index the
// same way.
func runContextAbout(cmd *cobra.Command, f aboutFlags) (err error) {
	ctx, err := resolvePaths(f.dir)
	if err != nil {
		return err
	}
	defer func() { err = unwritableCacheErr(ctx.repoDir, ctx.cfg.Backend, err) }()
	dbPath, err := project.IndexPath(ctx.cfg.ProjectID)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	quiet := io.Discard // --json keeps stdout pure JSON
	if !f.asJSON {
		quiet = out
	}
	if err := ensureIndex(quiet, ctx.repoDir, dbPath); err != nil {
		return err
	}
	p, err := app.AboutContext(app.AboutRequest{RepoDir: ctx.repoDir, DBPath: dbPath, Questions: f.questions})
	if err != nil {
		return err
	}
	if f.asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(p)
	}
	_, err = fmt.Fprint(out, p.Text())
	return err
}
