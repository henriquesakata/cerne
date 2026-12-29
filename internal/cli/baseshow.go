package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// show of a linked base's document (F-0763).

type showOpts struct {
	doc                       string
	asJSON, all, consolidated bool
	rev                       int
}

// showBaseJSON names the base a shown document comes from.
type showBaseJSON struct {
	Name     string    `json:"name"`
	SyncedAt time.Time `json:"synced_at"`
}

// runShowQualified is show of an id with a name before it: one of the project a
// promoted note came from (F-0791) opens nowhere; any other is a linked base's.
func runShowQualified(cmd *cobra.Command, dir, name, id string, opts showOpts) (handled bool, err error) {
	switch {
	case name == domain.OriginName && !linksBase(dir, name):
		return true, originIDError(name+":"+id, "not to this one")
	case name != domain.OriginName && strings.HasPrefix(id, domain.OriginName+":"):
		return true, originIDError(name+":"+id, "not to "+name)
	}
	return runShowLinked(cmd, dir, name, id, opts)
}

func originIDError(cited, notWhose string) error {
	return fmt.Errorf("%s: that document belongs to the project the note came from, %s: origin: marks an id of that project, and it does not open from here (the note's \"origin:\" line has its address)", cited, notWhose)
}

// linksBase reports whether the project links a base of that name: a list
// written before "origin" was reserved is still read.
func linksBase(dir, name string) bool {
	ctx, err := resolvePaths(dir)
	if err != nil {
		return false
	}
	bases, _ := app.OpenBases(ctx.projDir)
	return slices.ContainsFunc(bases, func(b app.Base) bool { return b.Name == name })
}

// runShowLinked shows name:id from the copy of the linked base, every id of
// the output carrying the name. handled is false for a project that links no
// base: show then answers as it always did.
func runShowLinked(cmd *cobra.Command, dir, name, id string, opts showOpts) (handled bool, err error) {
	ctx, err := resolvePaths(dir)
	if err != nil {
		return true, err
	}
	bases, notices := app.OpenBases(ctx.projDir)
	if len(bases) == 0 && len(notices) == 0 {
		return false, nil
	}
	if ctx, err = resolveProject(dir); err != nil {
		return true, err
	}
	i := slices.IndexFunc(bases, func(b app.Base) bool { return b.Name == name })
	switch {
	case i < 0 && len(bases) == 0:
		return true, errors.New(strings.Join(notices, "; "))
	case i < 0:
		var names []string
		for _, b := range bases {
			names = append(names, b.Name)
		}
		return true, fmt.Errorf("%s:%s: %w: %s (linked: %s)", name, id, app.ErrNoSuchBase, name, strings.Join(names, ", "))
	case strings.Contains(id, ":"):
		return true, fmt.Errorf("%s:%s is not read: a base linked by a linked base does not come in", name, id)
	}
	kind, ok := kindForID(id)
	if !ok {
		return true, fmt.Errorf("%q: %w", id, ErrUnknownIDPrefix)
	}
	if !slices.Contains(app.BaseKinds, kind) {
		return true, fmt.Errorf("%s:%s is not read here: of another project's base only notes, decisions, runbooks, references and research open; its cards, works, ideas and pendings are read in that project", name, id)
	}
	b := bases[i]
	if b.RepoDir == "" {
		return true, errors.New(b.Notice)
	}
	if b.Notice != "" {
		printNotices(cmd.ErrOrStderr(), []string{b.Notice})
	}
	if opts.rev == 0 { // a past revision is not the agent opening what a search returned
		recordRead(cmd, ctx.repoDir, name+":"+id)
		if kind == "note" {
			recordNoteUse(cmd, ctx.repoDir, name+":"+id)
		}
	}
	w := cmd.OutOrStdout()
	var out bytes.Buffer
	cmd.SetOut(&out)
	defer cmd.SetOut(w)
	ctx.repoDir = b.RepoDir
	switch {
	case opts.consolidated || opts.rev != 0:
		if kind != "runbook" || opts.asJSON || opts.doc != "" {
			return true, errors.New("--consolidated and --rev print a runbook body as text: they do not apply here")
		}
		if _, err = store.LoadRunbook(ctx.repoDir, id); err == nil {
			err = printRunbookView(cmd, ctx.repoDir, id, opts.consolidated, opts.rev)
		}
	default:
		err = showEntity(cmd, ctx, id, opts.doc, opts.asJSON, opts.all, &showBaseJSON{name, b.SyncedAt.UTC()})
	}
	if err != nil {
		return true, fmt.Errorf("base %s (copy from %s): %w", name, app.CopyDate(b.SyncedAt), baseError{name, err})
	}
	if !opts.asJSON {
		fmt.Fprintf(w, "base: %s — copy of %s, read only\n", name, app.CopyDate(b.SyncedAt))
	}
	_, err = io.WriteString(w, strings.ReplaceAll(domain.QualifyIDs(name, out.String()), otherBackendDash, "-"))
	return true, err
}

// otherBackendDash stands for the dash of an id of a third backend while a
// base's note is rendered, so QualifyIDs does not give it the base's name: the
// base has another note of that number (B-0178). A Unicode noncharacter, which
// no document holds.
const otherBackendDash = "\uFDD0"

// markOtherBackends does it to where a base's note came from and went to.
func markOtherBackends(n store.Note) {
	for _, r := range []*store.BaseRef{n.Origin, n.PromotedTo} {
		if r != nil {
			r.ID = strings.Replace(r.ID, "-", otherBackendDash, 1)
		}
	}
}

// baseError is a failure of reading a base: its ids carry the base's name, its
// sentinels still match.
type baseError struct {
	base string
	err  error
}

func (e baseError) Error() string { return domain.QualifyIDs(e.base, e.err.Error()) }

func (e baseError) Unwrap() error { return e.err }
