package app

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/store"
)

// dreamKindCheck is the proposal that turns a rule a machine could confirm,
// today only written in a note, into a card for the check (F-0736).
const dreamKindCheck = "check"

// Why the ingestion drops a "check" proposal.
const (
	DreamDropNoField      = "check-missing-a-field"
	DreamDropHow          = "not-test-lint-or-hook"
	DreamDropPlace        = "place-not-versioned"
	DreamDropSameExamples = "same-example-twice"
)

// dreamCheckDrop is why k cannot be asked for, "" when it can. The ingestion
// and the accept ask the same: the place may be gone since the pass.
func dreamCheckDrop(projDir string, versioned map[string]bool, k store.DreamCheck) string {
	for _, v := range []string{k.Rule, k.How, k.Where, k.Message, k.Passes, k.Fails} {
		if strings.TrimSpace(v) == "" {
			return DreamDropNoField
		}
	}
	switch {
	case !slices.Contains([]string{"test", "lint", "hook"}, k.How):
		return DreamDropHow
	case !dreamCheckPlace(projDir, versioned, k.Where):
		return DreamDropPlace
	case flatSpaces(k.Passes) == flatSpaces(k.Fails):
		return DreamDropSameExamples
	}
	return ""
}

// dreamCheckPlace reports whether where is a versioned file of the project, or
// a folder that holds some, with no link on the way. The root is no place.
func dreamCheckPlace(projDir string, versioned map[string]bool, where string) bool {
	if strings.HasPrefix(where, ".docs/") || where == ".docs" || !filepath.IsLocal(where) {
		return false
	}
	if versioned[where] {
		_, ok := projectFile(projDir, where)
		return ok
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(versioned)), func(f string) bool { return strings.HasPrefix(f, where+"/") }) {
		return false
	}
	root, err := filepath.EvalSymlinks(projDir)
	if err != nil {
		return false
	}
	path := filepath.Join(root, filepath.FromSlash(where))
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return false
	}
	fi, err := os.Lstat(path)
	return err == nil && fi.IsDir()
}

// check fills a "check" proposal of note id; the reason is "" when it holds.
// The words of the note that state the rule are what tells one check of it
// from another.
func (c dreamNotesCheck) check(p *store.DreamProposal, r RawDreamNote, id string) string {
	clean := func(s string) string {
		return RedactSecrets(strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")))
	}
	k := store.DreamCheck{
		Rule: oneLine(clean(r.Rule)), How: strings.TrimSpace(r.How), Where: strings.TrimRight(strings.TrimSpace(r.Where), "/"),
		Message: oneLine(clean(r.Message)), Passes: clean(r.Passes), Fails: clean(r.Fails),
	}
	if reason := dreamCheckDrop(c.projDir, c.versioned, k); reason != "" {
		return reason
	}
	if len(r.Proof) == 0 {
		return DreamDropNoProof
	}
	for _, e := range r.Proof {
		e, reason := c.proof(e, false)
		switch {
		case reason != "":
			return reason
		case e.Note != id:
			return DreamDropNoProof
		}
		p.Proof = append(p.Proof, e)
	}
	p.Check = &k
	return ""
}

// dreamSameCheck reports whether a and b are about the same words of one note:
// the rule is reworded from pass to pass, the note's sentence is not.
func dreamSameCheck(a, b store.DreamProposal) bool {
	return a.Target == b.Target && slices.ContainsFunc(a.Proof, func(x store.DreamProof) bool {
		return slices.ContainsFunc(b.Proof, func(y store.DreamProof) bool {
			u, v := flatSpaces(x.Text), flatSpaces(y.Text)
			return strings.Contains(u, v) || strings.Contains(v, u)
		})
	})
}
