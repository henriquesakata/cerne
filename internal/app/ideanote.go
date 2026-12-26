package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// NoteFromIdeaOptions overrides what the note inherits from the idea: a blank
// Title or Body keeps the idea's, and the tag axes only replace when SetFacets
// or SetComponents is true (as PromoteOptions does).
type NoteFromIdeaOptions struct {
	Title, Body, Gist        string
	Facets, Components       []string
	SetFacets, SetComponents bool
	Informs, When, Forbid    []string
	Questions                []string
	Force                    bool
}

// NoteFromIdea turns an active idea into an active note (F-0571): creating the
// note, resolving the idea (payload note + reason) and carrying the references
// and decisions that informed the idea are ONE mutation under the backend lock,
// so a refusal anywhere writes nothing. The note's informs holds the idea.
func NoteFromIdea(repoDir, projDir, id string, o NoteFromIdeaOptions) (store.Idea, store.Note, error) {
	id, err := CanonicalIdeaID(id)
	if err != nil {
		return store.Idea{}, store.Note{}, err
	}
	by := docAuthor(projDir) // outside the backend lock (F-0621)
	var i store.Idea
	var n store.Note
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if i, err = loadActiveIdea(repoDir, id); err != nil {
			return "", err
		}
		title, text := strings.TrimSpace(o.Title), strings.TrimSpace(o.Body)
		if title == "" {
			title = i.Title
		}
		if text == "" {
			text = i.Body
			if title != i.Title { // nothing the capture said is lost
				text = strings.TrimSpace(i.Title + "\n\n" + i.Body)
			}
		}
		body := fmt.Sprintf("**Origem:** ideia [[%s]] (capturada em %s)\n\n%s", i.ID, i.CreatedAt.Format(time.DateOnly), text)
		in := noteInput{
			title: title, body: body, gist: o.Gist, when: o.When, forbid: o.Forbid, force: o.Force, questions: o.Questions,
			by: by, fromIdea: i.ID, informs: append([]string{i.ID}, o.Informs...), facets: i.Facets, components: i.Components,
		}
		if o.SetFacets {
			in.facets = o.Facets
		}
		if o.SetComponents {
			in.components = o.Components
		}
		if n, err = createNoteLocked(repoDir, in); err != nil {
			return "", err
		}
		i.BecameNote = n.ID
		payload := map[string]string{"reason": "virou nota " + n.ID, "note": n.ID}
		if err := moveIdea(repoDir, &i, domain.ActionResolve, "", payload); err != nil {
			return "", err
		}
		if err := carryReferenceLinks(repoDir, i.ID, n.ID); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: idea %s to note %s", i.ID, n.ID), nil
	})
	if err != nil {
		return store.Idea{}, store.Note{}, err
	}
	return i, n, nil
}
