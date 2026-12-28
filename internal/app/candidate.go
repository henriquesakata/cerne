package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitaddr"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// Candidates for a linked base (F-0767): a note marked here waits for a person
// to promote it there.

// baseRef is the address of lb as a note keeps it: normalized, no credential.
func baseRef(projDir string, lb project.LinkedBase) store.BaseRef {
	return store.BaseRef{Backend: baseRefOf(projDir, lb.Backend), Branch: lb.Branch}
}

func baseRefOf(projDir, url string) string {
	return gitaddr.Normalize(gitaddr.Redact(url), projectRoot(projDir))
}

// sameBackend reports whether the stored address of ref is the address url,
// written in the project at projDir. A stored address is already normalized and
// is never normalized again: host/path would read as a folder.
func sameBackend(ref store.BaseRef, url, branch, projDir string) bool {
	root := projectRoot(projDir)
	url = gitaddr.Redact(url)
	return ref.Branch == branch &&
		(ref.Backend == gitaddr.Normalize(url, root) || filepath.IsAbs(ref.Backend) && gitaddr.Same(ref.Backend, url, root))
}

// linkedBase is the base of that name the project at projDir links.
func linkedBase(projDir, name string) (project.LinkedBase, error) {
	list, err := project.LinkedBases(projectRoot(projDir))
	if err != nil {
		return project.LinkedBase{}, err
	}
	if i := slices.IndexFunc(list, func(b project.LinkedBase) bool { return b.Name == name }); i >= 0 {
		return list[i], nil
	}
	var names []string
	for _, b := range list {
		names = append(names, b.Name)
	}
	if len(names) == 0 {
		return project.LinkedBase{}, fmt.Errorf("%w: %s (this project links none; 'cerne backend link' is a person's act)", ErrNoSuchBase, name)
	}
	return project.LinkedBase{}, fmt.Errorf("%w: %s (linked: %s)", ErrNoSuchBase, name, strings.Join(names, ", "))
}

// BaseName is today's name, in the project at projDir, of the base at ref's
// address; "" when no linked base has it.
func BaseName(projDir string, ref store.BaseRef) string {
	list, err := project.LinkedBases(projectRoot(projDir))
	if err != nil {
		return ""
	}
	for _, b := range list {
		if sameBackend(ref, b.Backend, b.Branch, projDir) {
			return b.Name
		}
	}
	return ""
}

// BaseRefLabel is how ref is shown: plat or plat:N-0136 under today's name,
// else the address itself.
func BaseRefLabel(projDir string, ref store.BaseRef) string {
	name := BaseName(projDir, ref)
	switch {
	case name != "" && ref.ID != "":
		return name + ":" + ref.ID
	case name != "":
		return name
	}
	at := fmt.Sprintf("%s, branch %s (no linked base has that address)", ref.Backend, ref.Branch)
	if ref.ID != "" {
		return ref.ID + " of " + at
	}
	return at
}

// CandidateRef is the mark 'note new --candidate-for' and 'note candidate
// --for' give: the address of the linked base of that name.
func CandidateRef(projDir, name string) (*store.BaseRef, error) {
	lb, err := linkedBase(projDir, name)
	if err != nil {
		return nil, err
	}
	ref := baseRef(projDir, lb)
	return &ref, nil
}

// MarkCandidate marks the active note id as a candidate for the linked base of
// that name; "" takes the mark away. An agent may do it.
func MarkCandidate(repoDir, projDir, id, base string) (store.Note, error) {
	var ref *store.BaseRef
	if base != "" {
		var err error
		if ref, err = CandidateRef(projDir, base); err != nil {
			return store.Note{}, err
		}
	}
	id = domain.CanonicalID(id)
	var n store.Note
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		n, err = store.LoadNote(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("note %s not found in backend: %w", id, store.ErrNotFound)
		}
		if err != nil {
			return "", err
		}
		if n.State != domain.NoteActive {
			return "", fmt.Errorf("%w: note %s is %s — only an active note is a candidate", ErrNoteNotActive, id, n.State)
		}
		if n.PromotedTo != nil {
			return "", fmt.Errorf("%w: %s is already %s", ErrAlreadyPromoted, id, BaseRefLabel(projDir, *n.PromotedTo))
		}
		if n.CandidateFor == nil && ref == nil || n.CandidateFor != nil && ref != nil && *n.CandidateFor == *ref {
			return "", nil // unchanged
		}
		n.CandidateFor, n.UpdatedAt = ref, time.Now().UTC()
		if err := store.SaveNote(repoDir, n); err != nil {
			return "", err
		}
		if err := store.AppendEvent(repoDir, candidateEvent(n)); err != nil {
			return "", err
		}
		return "cerne: candidate " + id, nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return n, nil
	}
	if err != nil {
		return store.Note{}, err
	}
	return n, nil
}

// ErrAlreadyPromoted: the rule of the note already lives in a linked base.
var ErrAlreadyPromoted = errors.New("the note was already promoted")

func candidateEvent(n store.Note) domain.Event {
	p := map[string]string{}
	if r := n.CandidateFor; r != nil {
		p["backend"], p["branch"] = r.Backend, r.Branch
	}
	return domain.NewEvent(n.ID, "note.candidate", p, EventActor())
}

// Candidates is, for each active note of notes marked for a linked base, the
// label of that base in the project at projDir.
func Candidates(projDir string, notes []store.Note) map[string]string {
	out := map[string]string{}
	for _, n := range notes {
		if n.State == domain.NoteActive && n.CandidateFor != nil {
			out[n.ID] = BaseRefLabel(projDir, *n.CandidateFor)
		}
	}
	return out
}

// LinkedBaseNames are the names of the bases the project at projDir links, in
// order; none for a list that is not read.
func LinkedBaseNames(projDir string) []string {
	if projDir == "" {
		return nil
	}
	list, err := project.LinkedBases(projectRoot(projDir))
	if err != nil {
		return nil
	}
	var names []string
	for _, b := range list {
		names = append(names, b.Name)
	}
	return names
}
