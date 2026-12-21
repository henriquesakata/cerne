package app

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/dupmatch"
	"github.com/henriquesakata/cerne/internal/store"
)

// Caveats (CV-, F-0699): a temporary project-wide warning with a mandatory
// review date, delivered at session start and on the tool calls its triggers
// match, until someone closes it by hand.

var (
	// ErrCaveatTitleRequired is a caveat with a blank title.
	ErrCaveatTitleRequired = errors.New("the caveat title cannot be empty")
	// ErrCaveatUntilRequired is a caveat without its review date.
	ErrCaveatUntilRequired = fmt.Errorf("--until is required: the date (YYYY-MM-DD, at most %d days from today) by which someone checks whether the caveat still holds", domain.MaxCaveatDays)
	// ErrCaveatReasonRequired is a drop or an extend with a blank reason.
	ErrCaveatReasonRequired = errors.New("--reason is required")
	// ErrCaveatIDInvalid is an id that is not CV-NNNN, refused before the
	// store is read.
	ErrCaveatIDInvalid = errors.New("not a caveat id (CV-NNNN)")
)

var caveatIDRx = regexp.MustCompile(`^CV-\d{4,}$`)

var kindCaveat = entityKind{"caveat", `close it with 'cerne caveat done %[1]s', or extend it with 'cerne caveat extend %[1]s --until <date> --reason "…"'`}

// CaveatInput is what a new caveat is made of, as the caller passed it.
type CaveatInput struct {
	Title, Gist, Body, Until          string
	When, Informs, Facets, Components []string
	Force                             bool
}

// CreateCaveat mints an active caveat. Title, gist (domain.NormalizeGist) and
// the review date (today up to today + MaxCaveatDays) are required; the
// triggers go through domain.NormalizeTriggers. A similar title on an active
// caveat refuses (the F-0324 guard); Force overrides it and records
// guard=forced on caveat.created. Every check runs before any write.
func CreateCaveat(repoDir, projDir string, in CaveatInput, today time.Time) (store.Caveat, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return store.Caveat{}, ErrCaveatTitleRequired
	}
	if strings.TrimSpace(in.Gist) == "" {
		return store.Caveat{}, fmt.Errorf("%w: --gist is required — the one line every agent reads, what to do or avoid", domain.ErrEmptyGist)
	}
	gist, err := domain.NormalizeGist(in.Gist)
	if err != nil {
		return store.Caveat{}, err
	}
	if strings.TrimSpace(in.Until) == "" {
		return store.Caveat{}, ErrCaveatUntilRequired
	}
	until, err := domain.ValidateCaveatUntil(strings.TrimSpace(in.Until), today)
	if err != nil {
		return store.Caveat{}, err
	}
	when, err := domain.NormalizeTriggers(in.When)
	if err != nil {
		return store.Caveat{}, err
	}
	facets, err := domain.NormalizeFacets(in.Facets)
	if err != nil {
		return store.Caveat{}, err
	}
	components := domain.NormalizeComponents(in.Components)
	var c store.Caveat
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		informs, err := validateInforms(repoDir, in.Informs)
		if err != nil {
			return "", err
		}
		forced, err := guardCaveat(repoDir, title, in.Force)
		if err != nil {
			return "", err
		}
		if err := checkComponents(repoDir, components, in.Force); err != nil {
			return "", err
		}
		id, err := store.NextID(repoDir, "CV")
		if err != nil {
			return "", err
		}
		now := time.Now().UTC()
		c = store.Caveat{
			ID: id, Title: title, Gist: gist, Body: strings.TrimSpace(in.Body), When: when, Until: until,
			Informs: informs, Facets: facets, Components: components, State: domain.CaveatActive,
			Actor: EventActor(), CreatedAt: now, UpdatedAt: now,
		}
		if err := store.SaveCaveat(repoDir, c); err != nil {
			return "", err
		}
		payload := map[string]string{"title": title, "until": until}
		if forced {
			payload["guard"] = "forced"
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, "caveat.created", payload, c.Actor)); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: create %s (%s)", id, title), nil
	})
	if err != nil {
		return store.Caveat{}, err
	}
	return c, nil
}

// guardCaveat scopes the duplicate guard to the active caveats.
func guardCaveat(repoDir, title string, force bool) (bool, error) {
	all, err := store.LoadAllCaveats(repoDir)
	if err != nil {
		return false, err
	}
	var matches []SimilarMatch
	for _, c := range all {
		if c.State == domain.CaveatActive && dupmatch.SimilarTitles(title, c.Title) {
			matches = append(matches, SimilarMatch{ID: c.ID, State: string(c.State), Title: c.Title})
		}
	}
	return guardEntity(kindCaveat, matches, "", force)
}

// ResolveCaveat closes an active caveat whose condition ended (done):
// active -> resolved, with an optional note.
func ResolveCaveat(repoDir, projDir, id, note string) (store.Caveat, error) {
	return moveCaveat(repoDir, projDir, id, domain.ActionResolve, strings.TrimSpace(note), "")
}

// DropCaveat discards an active caveat: active -> dropped, reason required.
func DropCaveat(repoDir, projDir, id, reason string) (store.Caveat, error) {
	if reason = strings.TrimSpace(reason); reason == "" {
		return store.Caveat{}, fmt.Errorf("%w to drop a caveat", ErrCaveatReasonRequired)
	}
	return moveCaveat(repoDir, projDir, id, domain.ActionDrop, reason, "")
}

// ExtendCaveat moves an active caveat's review date, reason required, within
// the same window as the creation, counted from today.
func ExtendCaveat(repoDir, projDir, id, until, reason string, today time.Time) (store.Caveat, error) {
	if reason = strings.TrimSpace(reason); reason == "" {
		return store.Caveat{}, fmt.Errorf("%w to extend a caveat", ErrCaveatReasonRequired)
	}
	if strings.TrimSpace(until) == "" {
		return store.Caveat{}, ErrCaveatUntilRequired
	}
	u, err := domain.ValidateCaveatUntil(strings.TrimSpace(until), today)
	if err != nil {
		return store.Caveat{}, err
	}
	return moveCaveat(repoDir, projDir, id, domain.ActionExtend, reason, u)
}

// moveCaveat applies action to caveat id inside the backend lock and records
// caveat.<resolved|dropped|extended>.
func moveCaveat(repoDir, projDir, typed string, action domain.Action, text, until string) (store.Caveat, error) {
	id := strings.ToUpper(strings.TrimSpace(typed))
	if !caveatIDRx.MatchString(id) {
		return store.Caveat{}, fmt.Errorf("%w: %q", ErrCaveatIDInvalid, typed)
	}
	var c store.Caveat
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if c, err = store.LoadCaveat(repoDir, id); err != nil {
			return "", err
		}
		to, err := domain.TransitionCaveat(c.State, action)
		if err != nil {
			return "", fmt.Errorf("%s: %w", id, err)
		}
		now := time.Now().UTC()
		payload := map[string]string{}
		event := "caveat." + string(to)
		switch action {
		case domain.ActionExtend:
			event = "caveat.extended"
			payload["from"], payload["until"], payload["reason"] = c.Until, until, text
			c.Until = until
		case domain.ActionResolve:
			if text != "" {
				payload["note"] = text
			}
			c.Reason, c.ClosedAt = text, &now
		default:
			payload["reason"] = text
			c.Reason, c.ClosedAt = text, &now
		}
		c.State, c.UpdatedAt = to, now
		if err := store.SaveCaveat(repoDir, c); err != nil {
			return "", err
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, event, payload, EventActor())); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: %s %s", action, id), nil
	})
	if err != nil {
		return store.Caveat{}, err
	}
	return c, nil
}

// ListCaveats is the active caveats, or every one with all, in id order and
// never nil.
func ListCaveats(repoDir string, all bool) ([]store.Caveat, error) {
	cs, err := store.LoadAllCaveats(repoDir)
	if err != nil {
		return nil, err
	}
	out := []store.Caveat{}
	for _, c := range cs {
		if all || c.State == domain.CaveatActive {
			out = append(out, c)
		}
	}
	return out, nil
}
