package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// errUnsentResultEdit refuses a complete --file over a .docs/ copy of the
// result edited, not sent, and different from the file.
var errUnsentResultEdit = errors.New("the .docs/ copy of the result has an edit not sent yet")

// completeFile is the --file of 'feature complete' (F-0770).
type completeFile struct {
	path string
	res  app.ResultFile
	// The .docs/ copy of the result and its text when the command started:
	// finish writes over it only while it still holds that text.
	copyPath, copyText string
}

// addCompleteFileFlags declares --file and its version flags.
func addCompleteFileFlags(cmd *cobra.Command) {
	cmd.Flags().String("file", "", "file with the full result: store it, check, and complete in one command (F-0770)")
	cmd.Flags().String("base", "", baseHelp)
	addMergeFlag(cmd)
}

// readCompleteFile is the file the flags name, nil without --file: then
// nothing is read, stdin included.
func readCompleteFile(cmd *cobra.Command) (*completeFile, error) {
	if !cmd.Flags().Changed("file") {
		if cmd.Flags().Changed("base") || cmd.Flags().Changed("merge") {
			return nil, missingInput("--base and --merge name the version a file started from: pass the file with --file")
		}
		return nil, nil
	}
	path, _ := cmd.Flags().GetString("file")
	body, err := readOptionalBody(cmd, path)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(body) == "" {
		return nil, missingInput("empty result body: pass the full result with --file")
	}
	base, _ := cmd.Flags().GetString("base")
	from, err := draftBase(cmd, base, body)
	if err != nil {
		return nil, err
	}
	return &completeFile{path: path, res: app.ResultFile{Body: body, From: from}}, nil
}

// complete runs the transition with the file, after reading what this machine
// knows of it: the version .docs/ received and an edit not sent.
func (c *completeFile) complete(ctx projCtx, id string, d *app.Delivery, force bool, ref string, stamp *app.CostStamp) (app.TransitionOutcome, error) {
	fromDocs(c.res.From, ctx.projDir, c.path)
	if f, err := store.LoadFeature(ctx.repoDir, id); err == nil {
		f.ID = id
		c.copyPath = filepath.Join(ctx.projDir, filepath.FromSlash(app.DocRef(ctx.projDir, f, "result.md")))
		raw, _ := os.ReadFile(c.copyPath) // none is ""
		c.copyText = string(raw)
		if c.res.Refusal, err = unsentResultRefusal(ctx.projDir, f, c.res.Body); err != nil {
			return app.TransitionOutcome{}, err
		}
	}
	return app.CompleteFeature(ctx.repoDir, ctx.projDir, id, d, force, ref, &c.res, stamp)
}

// unsentResultRefusal is the refusal of an unsent .docs/ edit that body would
// run over, nil when there is none.
func unsentResultRefusal(projDir string, f store.Feature, body string) (refusal, err error) {
	rel, local, unsent, err := resultCopy(projDir, f)
	if err != nil || !unsent || sameText(local, body) {
		return nil, err
	}
	return fmt.Errorf("%w, and it differs from your file: .docs/%s\nfold that edit into your file or pass that path to --file, or send it first with 'cerne push'; nothing was written", errUnsentResultEdit, rel), nil
}

func sameText(a, b string) bool {
	clean := func(s string) string {
		return strings.TrimSpace(app.StripDraftBase(strings.ReplaceAll(s, "\r\n", "\n")))
	}
	return clean(a) == clean(b)
}

// resultCopy is where .docs/ carries f's result, the text there and whether it
// is an edit not sent: a copy on disk the manifest does not hash.
func resultCopy(projDir string, f store.Feature) (rel, local string, unsent bool, err error) {
	rel = strings.TrimPrefix(app.DocRef(projDir, f, "result.md"), ".docs/")
	raw, err := os.ReadFile(filepath.Join(projDir, ".docs", filepath.FromSlash(rel)))
	if errors.Is(err, os.ErrNotExist) {
		return rel, "", false, nil
	}
	if err != nil {
		return rel, "", false, err
	}
	manifest, err := project.LoadManifest(projDir)
	if err != nil {
		return rel, "", false, err
	}
	local = string(raw)
	return rel, local, sha256Hex([]byte(app.StripDraftBase(local))) != manifest[rel], nil
}

// refreshResultCopy writes the result the backend holds over the .docs/ copy,
// as 'cerne pull' would, and drops a conflict copy of it. A project never
// pulled is left alone.
func refreshResultCopy(ctx projCtx, id string) (bool, error) {
	manifest, err := project.LoadManifest(ctx.projDir)
	if err != nil || len(manifest) == 0 {
		return false, err
	}
	f, err := store.LoadFeature(ctx.repoDir, id)
	if err != nil {
		return false, err
	}
	f.ID = id
	body, err := os.ReadFile(app.FeatureDocPath(ctx.repoDir, id, "result.md"))
	if err != nil {
		return false, err
	}
	docsDir := filepath.Join(ctx.projDir, ".docs")
	rel := strings.TrimPrefix(app.DocRef(ctx.projDir, f, "result.md"), ".docs/")
	_, okf := manifest["index.md"]
	if manifest[rel], err = materialize.WriteDocCopy(ctx.repoDir, docsDir, rel, f, "result.md", body, okf, nil); err != nil {
		return false, err
	}
	if err := project.SaveManifest(ctx.projDir, manifest); err != nil {
		return false, err
	}
	if err := os.Remove(conflictCopyPath(docsDir, rel)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return true, nil
}

// finish runs after the cost stamp, so the copy carries the stamp. The card
// already moved: a copy that cannot be written only warns. Nil without --file.
func (c *completeFile) finish(cmd *cobra.Command, ctx projCtx, id string) {
	if c == nil {
		return
	}
	if now, _ := readDocFile(c.copyPath); string(now) != c.copyText {
		fmt.Fprintln(cmd.OutOrStdout(), "warning: the .docs/ copy of the result was edited while the card was completing, so it was left as it is: run 'cerne pull'")
	} else if _, err := refreshResultCopy(ctx, id); err != nil {
		fmt.Fprintf(cmd.OutOrStdout(), "warning: the .docs/ copy of the result was not updated (%v): run 'cerne pull'\n", err)
	}
	printMerge(cmd.OutOrStdout(), c.res.From, id, "result")
	printDraftWarning(cmd.OutOrStdout(), c.res.From)
}

// transitionFunc is the shape of the transitions a lifecycle command calls.
type transitionFunc func(repoDir, projDir, id string, action domain.Action, by, reason string, d *app.Delivery, force bool) (app.TransitionOutcome, error)

// transitionFor picks the transition: the complete with a result file or a
// cost stamp, the one that reads ref, the demo's seed (F-0515: its script
// crosses no gate) or the plain one.
func transitionFor(cmd *cobra.Command, ctx projCtx, ref string, file *completeFile, stamp *app.CostStamp) transitionFunc {
	switch {
	case file != nil:
		return func(_, _, id string, _ domain.Action, _, _ string, d *app.Delivery, force bool) (app.TransitionOutcome, error) {
			return file.complete(ctx, id, d, force, ref, stamp)
		}
	case stamp != nil:
		return func(repoDir, projDir, id string, _ domain.Action, _, _ string, d *app.Delivery, force bool) (app.TransitionOutcome, error) {
			return app.CompleteFeature(repoDir, projDir, id, d, force, ref, nil, stamp)
		}
	case ref != "":
		return func(repoDir, projDir, id string, action domain.Action, by, reason string, d *app.Delivery, force bool) (app.TransitionOutcome, error) {
			return app.TransitionFeatureAt(repoDir, projDir, id, action, by, reason, d, force, ref)
		}
	case demoSeeding(cmd):
		return app.TransitionFeatureSeed
	}
	return app.TransitionFeatureForce
}
