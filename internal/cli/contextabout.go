package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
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
	all       bool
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
	req, err := aboutRequest(cmd, ctx, dbPath, f)
	if err != nil {
		return err
	}
	p, err := app.AboutContext(req)
	if err != nil {
		return err
	}
	markFailedIndexes(cmd, req.Bases, p.Failed)
	recordAbout(cmd, ctx.repoDir, p)
	if f.asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(p)
	}
	_, err = fmt.Fprint(out, p.Text())
	return err
}

// aboutRequest is what the package is built from: the files refused or made
// relative, the covered notes (none with --all) and the linked bases, read
// from the copies this machine has.
func aboutRequest(cmd *cobra.Command, ctx projCtx, dbPath string, f aboutFlags) (app.AboutRequest, error) {
	files, err := projectPaths(ctx.projDir, f.files)
	if err != nil {
		return app.AboutRequest{}, err
	}
	req := app.AboutRequest{RepoDir: ctx.repoDir, DBPath: dbPath, Questions: f.questions, Files: files, Budget: f.budget}
	if len(files) > 0 && !f.all {
		_, _, writes := caller(cmd)
		req.Covered = app.CoveredNotes(filepath.Dir(ctx.repoDir), ctx.repoDir, ctx.projDir, nil, writes)
	}
	req.Bases, req.Notices = app.OpenBases(ctx.projDir)
	return req, nil
}

// projectPaths is each file relative to the project root, slash-separated,
// with links resolved; a file need not exist, and one outside is refused.
func projectPaths(projDir string, files []string) ([]string, error) {
	var out []string
	for _, f := range files {
		abs := f
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(projDir, abs)
		}
		rel, err := filepath.Rel(realPath(projDir), realPath(abs))
		if f == "" || err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("%w: %q", errOutsideProject, f)
		}
		out = append(out, filepath.ToSlash(rel))
	}
	return out, nil
}

// aboutDelivery is the context the package's notes are logged under.
const aboutDelivery = "about"

// recordAbout logs the notes of the package as delivered to an agent, with no
// card. A person at a terminal logs nothing.
func recordAbout(cmd *cobra.Command, repoDir string, p app.AboutPack) {
	if _, actor, ok := caller(cmd); !ok || actor != "agent" {
		return
	}
	given := slices.Concat(p.Files, p.Linked)
	for _, q := range p.Questions {
		given = append(given, q.Items...)
	}
	var items []app.ContextItem
	contexts := map[string]string{}
	for _, it := range given {
		items = append(items, app.ContextItem{ID: it.ID, Kind: it.Kind})
		contexts[it.ID] = aboutDelivery
	}
	recordContextDeliveries(cmd, repoDir, "", items, contexts)
}

// errOutsideProject refuses a --file that is not a path of this project.
var errOutsideProject = errors.New("--file takes a path inside the project")
