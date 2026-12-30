package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/runtmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// RunbookOutcome reports a runbook transition that was applied and synced.
type RunbookOutcome struct {
	ID   string
	From domain.RunbookState
	To   domain.RunbookState
}

// CreateRunbook mints a new active runbook in the backend clone at repoDir:
// checks the tags (an unknown facet, or a component near one in use without
// force, writes nothing), allocates the next RB- id, persists the entity, writes the runbook document
// (from body when given, else a stub scaffolded from the canonical template),
// appends the runbook.created event, commits+pushes the backend and refreshes
// the docs.lock snapshot in projDir. A non-empty body makes 'runbook new'
// one-shot: the runbook is born with real content, no draft+push needed.
func CreateRunbook(repoDir, projDir, title, body string, facets, components []string, force bool) (store.Runbook, error) {
	facets, err := domain.NormalizeFacets(facets)
	if err != nil {
		return store.Runbook{}, err
	}
	components = domain.NormalizeComponents(components)
	by := docAuthor(projDir) // outside the backend lock: the transcript read stays out of it (F-0621)
	// Id mint and writes run inside the backend lock's critical section
	// (F-0122): concurrent creations serialize instead of minting the same id.
	var rb store.Runbook
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		if err := checkComponents(repoDir, components, force); err != nil {
			return "", err
		}
		var err error
		if rb, err = writeRunbook(repoDir, store.Runbook{Title: title, Facets: facets, Components: components}, body, by); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: create %s (%s)", rb.ID, title), nil
	})
	if err != nil {
		return store.Runbook{}, err
	}
	return rb, nil
}

// writeRunbook mints a new active runbook from rb's title and tags, with its
// document and its event, inside the caller's commit.
func writeRunbook(repoDir string, rb store.Runbook, body string, by DocAuthor) (store.Runbook, error) {
	id, err := store.NextID(repoDir, "RB")
	if err != nil {
		return rb, err
	}
	now := time.Now().UTC()
	rb.ID, rb.State, rb.CreatedAt, rb.UpdatedAt = id, domain.RunbookActive, now, now
	if err := store.SaveRunbook(repoDir, rb); err != nil {
		return rb, err
	}
	if err := writeRunbookBody(repoDir, id, rb.Title, body); err != nil {
		return rb, err
	}
	ev := domain.NewEvent(id, "runbook.created", withAuthor(map[string]string{"title": rb.Title}, by), EventActor())
	return rb, store.AppendEvent(repoDir, ev)
}

// TransitionRunbook supersedes runbook id by runbook `by` in the backend clone at
// repoDir: validates the flags, loads both runbooks (errors when one is missing,
// when by is the runbook itself, or when id is already terminal), applies the
// domain transition, persists state+superseded_by+reason, appends the
// runbook.superseded event and syncs the backend + docs.lock in projDir.
func TransitionRunbook(repoDir, projDir, id, by, reason string) (RunbookOutcome, error) {
	var out RunbookOutcome
	// `by` is OPTIONAL (mirrors TransitionNote): with it, `by` replaces id;
	// without it, id is merely retired (still moved to superseded, no
	// successor). The substituir CLI still requires --by via
	// ValidateTransitionFlags; the retire CLI passes an empty by.
	if strings.TrimSpace(reason) == "" {
		return out, fmt.Errorf("--reason is required")
	}
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		rb, err := store.LoadRunbook(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("runbook %s not found in backend", id)
		}
		if err != nil {
			return "", err
		}
		if by != "" {
			if by == id {
				return "", fmt.Errorf("--by cannot be the runbook itself (%s)", id)
			}
			if _, err := store.LoadRunbook(repoDir, by); errors.Is(err, store.ErrNotFound) {
				return "", fmt.Errorf("runbook %s (--by) not found in backend", by)
			} else if err != nil {
				return "", err
			}
		}

		newState, err := domain.TransitionRunbook(rb.State, domain.ActionSupersede)
		if err != nil {
			return "", err
		}
		oldState := rb.State
		rb.State = newState
		rb.SupersededBy = by
		rb.Reason = reason
		rb.UpdatedAt = time.Now().UTC()
		if err := store.SaveRunbook(repoDir, rb); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "runbook.superseded", map[string]string{"by": by, "reason": reason}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		if by != "" {
			if err := inheritQuestions(repoDir, by, rb.Questions); err != nil {
				return "", err
			}
		}
		out = RunbookOutcome{ID: id, From: oldState, To: newState}
		return fmt.Sprintf("cerne: supersede %s", id), nil
	})
	if err != nil {
		return RunbookOutcome{}, err
	}
	return out, nil
}

// RetagRunbook sets the tag axes of a runbook, in any state, in the backend clone at
// repoDir. Each axis is replaced only when its set flag is true, so a caller can
// update facets without touching components (or clear an axis by passing an empty
// slice with set=true); state, superseded_by, reason and the content doc are
// preserved. Facets are validated against the closed set before any write, so an
// unknown facet aborts leaving the runbook untouched. Appends runbook.retagged and
// syncs the backend + docs.lock in projDir.
func RetagRunbook(repoDir, projDir, id string, facets, components []string, setFacets, setComponents, force bool) (store.Runbook, error) {
	var rb store.Runbook
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		rb, err = store.LoadRunbook(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("runbook %s not found in backend", id)
		}
		if err != nil {
			return "", err
		}
		if setFacets {
			nf, err := domain.NormalizeFacets(facets)
			if err != nil {
				return "", err // unknown facet: runbook untouched
			}
			rb.Facets = nf
		}
		if setComponents {
			rb.Components = domain.NormalizeComponents(components)
			if err := checkComponents(repoDir, rb.Components, force); err != nil {
				return "", err
			}
		}
		rb.UpdatedAt = time.Now().UTC()
		if err := store.SaveRunbook(repoDir, rb); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "runbook.retagged", map[string]string{
			"facets":     strings.Join(rb.Facets, ","),
			"components": strings.Join(rb.Components, ","),
		}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: retag %s", id), nil
	})
	if err != nil {
		return store.Runbook{}, err
	}
	return rb, nil
}

// RunbookDocPath returns the backend path of a runbook's content document.
func RunbookDocPath(repoDir, id string) string {
	return filepath.Join(repoDir, "content", "runbooks", id+".md")
}

// writeRunbookBody writes content/runbooks/<id>.md as cerne's stamped cerne_id
// frontmatter followed by body. An empty body falls back to writeRunbookStub (the
// canonical template scaffold). cerne stamps the frontmatter itself — the body
// supplied for a one-shot runbook never carries cerne_id.
func writeRunbookBody(repoDir, id, title, body string) error {
	if strings.TrimSpace(body) == "" {
		return writeRunbookStub(repoDir, id, title)
	}
	path := RunbookDocPath(repoDir, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content := "---\ncerne_id: " + id + "\n---\n\n" + strings.TrimSpace(body) + "\n"
	return os.WriteFile(path, []byte(content), 0o644)
}

// writeRunbookStub creates content/runbooks/<id>.md scaffolded from the canonical
// runbook template (runtmpl): the section skeleton with inline guidance. doccheck
// treats that scaffold as a stub until the author fills a section.
func writeRunbookStub(repoDir, id, title string) error {
	path := RunbookDocPath(repoDir, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content := "---\ncerne_id: " + id + "\n---\n\n" + runtmpl.StubIn(store.DocsLanguage(repoDir), title)
	return os.WriteFile(path, []byte(content), 0o644)
}

// newReview is the review stamp of entity id of kind as of now (F-0578): the
// event actor, whether that actor is an agent, and the hash of what it read.
func newReview(repoDir, kind, id string, now time.Time) (*store.Review, error) {
	hash, err := store.ReviewContentHash(repoDir, kind, id)
	if err != nil {
		return nil, err
	}
	by := EventActor()
	return &store.Review{At: now, By: by, Agent: strings.HasPrefix(by, "agent"), ContentHash: hash}, nil
}

// KeepRunbook records that active runbook id was reviewed and still holds
// (F-0578): the review stamp is renewed on every call and runbook.kept carries
// the actor. The state never changes.
func KeepRunbook(repoDir, projDir, id string) (store.Runbook, error) {
	var rb store.Runbook
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		rb, err = store.LoadRunbook(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("runbook %s not found in backend", id)
		}
		if err != nil {
			return "", err
		}
		if rb.State != domain.RunbookActive {
			return "", fmt.Errorf("runbook %s is not active (it is %s) — keep only applies to an active runbook", id, rb.State)
		}
		now := time.Now().UTC()
		if rb.Review, err = newReview(repoDir, "runbook", id, now); err != nil {
			return "", err
		}
		rb.UpdatedAt = now
		if err := store.SaveRunbook(repoDir, rb); err != nil {
			return "", err
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, "runbook.kept", map[string]string{}, EventActor())); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: keep %s (reviewed)", id), nil
	})
	if err != nil {
		return store.Runbook{}, err
	}
	return rb, nil
}
