package app

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/slug"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrIdeaTitleRequired is returned by CreateIdea with a blank title.
var ErrIdeaTitleRequired = errors.New("the idea title cannot be empty")

// ErrIdeaTitleMultiline is returned by CreateIdea for a title with a line break.
var ErrIdeaTitleMultiline = errors.New("the idea title must be a single line")

// ErrIdeaNotActive: drop/promote on a dropped or promoted idea; the wrap
// names the state and the feature (promoted) or the reason (dropped).
var ErrIdeaNotActive = errors.New("the idea is not active")

// ErrNotIdeaID is returned for an id that is not I-NNNN, before it reaches
// any path: an idea has no FSM to refuse another kind's "active" entity.
var ErrNotIdeaID = errors.New("not an idea id")

var ideaIDRx = regexp.MustCompile(`^I-\d{4,}$`)

// CanonicalIdeaID upper-cases id and checks it is I-NNNN (ErrNotIdeaID).
func CanonicalIdeaID(id string) (string, error) {
	c := strings.ToUpper(strings.TrimSpace(id))
	if !ideaIDRx.MatchString(c) {
		return "", fmt.Errorf("%w (I-NNNN): %q", ErrNotIdeaID, id)
	}
	return c, nil
}

// checkIdeaTitle trims title and refuses an empty or multi-line one.
func checkIdeaTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", ErrIdeaTitleRequired
	}
	if strings.ContainsAny(title, "\r\n") {
		return "", ErrIdeaTitleMultiline
	}
	return title, nil
}

// CreateIdea captures an active idea (I-, F-0312): text and optional tags,
// nothing else — no project, module, work or duplicate guard is read, so the
// capture costs nothing (crit. 1). Tags are validated before any write; a
// component is checked against the vocabulary (E-0005), and a near one is
// written only with force.
// token is the submission's idempotency key (C2, the F-0121 retry parity):
// checked inside the lock, a token already in the backend returns that idea
// and writes nothing — so retrying a capture whose push landed but whose tail
// failed never mints a twin. An empty token always mints.
func CreateIdea(repoDir, projDir, title, body string, facets, components []string, token string, force bool) (store.Idea, error) {
	body = strings.TrimSpace(body)
	title, err := checkIdeaTitle(title)
	if err != nil {
		return store.Idea{}, err
	}
	normFacets, err := domain.NormalizeFacets(facets)
	if err != nil {
		return store.Idea{}, err
	}
	token = strings.TrimSpace(token)
	var i store.Idea
	existing := false
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		if token != "" {
			all, err := store.LoadAllIdeas(repoDir)
			if err != nil {
				return "", err
			}
			if k := slices.IndexFunc(all, func(x store.Idea) bool { return x.Token == token }); k >= 0 {
				i, existing = all[k], true
				return "", nil // a retry: writes nothing, surfaces as ErrNothingToCommit
			}
		}
		normComponents := domain.NormalizeComponents(components)
		if err := checkComponents(repoDir, normComponents, force); err != nil {
			return "", err
		}
		var err error
		i, err = saveNewIdea(repoDir, store.Idea{
			Title:      title,
			Body:       body,
			Facets:     normFacets,
			Components: normComponents,
			Token:      token,
		})
		if err != nil {
			return "", err
		}
		return "cerne: capture " + i.ID, nil
	})
	if existing && errors.Is(err, gitback.ErrNothingToCommit) {
		return i, nil
	}
	if err != nil {
		return store.Idea{}, err
	}
	return i, nil
}

// saveNewIdea mints the next I- id for i, saves it active and appends its
// idea.created event. It runs inside the caller's MutateAndSnapshot.
func saveNewIdea(repoDir string, i store.Idea) (store.Idea, error) {
	id, err := store.NextID(repoDir, "I")
	if err != nil {
		return store.Idea{}, err
	}
	now := time.Now().UTC()
	i.ID, i.State, i.CreatedAt, i.UpdatedAt = id, domain.IdeaActive, now, now
	if err := store.SaveIdea(repoDir, i); err != nil {
		return store.Idea{}, err
	}
	if err := store.AppendEvent(repoDir, domain.NewEvent(id, "idea.created", nil, EventActor())); err != nil {
		return store.Idea{}, err
	}
	return i, nil
}

// saveImportedIdeas saves, in one commit, each idea whose issue (Mirror.URL)
// no card or idea is linked to on the backend's tip, checked inside the lock
// so a racing sync never imports an issue twice, and returns their ids
// (F-0449). Nothing new is no commit and no error.
func saveImportedIdeas(repoDir, projDir string, ideas []store.Idea) ([]string, error) {
	var ids []string
	err := mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
		ids = nil // mutate may run again on a re-mint
		linked, err := linkedURLs(repoDir)
		if err != nil {
			return "", err
		}
		for _, i := range ideas {
			if linked[i.Mirror.URL] {
				continue
			}
			saved, err := saveNewIdea(repoDir, i)
			if err != nil {
				return "", err
			}
			ids = append(ids, saved.ID)
		}
		if len(ids) == 0 {
			return "", nil
		}
		return "cerne: mirror sync imports " + strings.Join(ids, ", "), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return nil, nil
	}
	return ids, err
}

// IdeaFilter selects ideas for ListIdeas: State "" means active and all keeps
// every state; Component is slugged; Search keeps the ideas whose id, title
// and body contain every word of it, in any order, case- and accent-insensitively.
// Empty fields do not filter.
type IdeaFilter struct{ State, Component, Search string }

// ErrIdeaStateInvalid is a state filter that is not an idea state nor all; its
// text lists the accepted values, for the caller to prefix with the value.
var ErrIdeaStateInvalid = errors.New("want one of " + strings.Join(ideaStateFilters, ", "))

var ideaStateFilters = []string{"active", "resolved", "dropped", "promoted", "all"}

// ValidIdeaState reports whether state is an idea state or all. Empty is not:
// ListIdeas reads it as active, the CLI refuses it.
func ValidIdeaState(state string) bool { return slices.Contains(ideaStateFilters, state) }

// ListIdeas is the one idea selection the CLI list and the ui route share
// (F-0419), newest first (ties: higher id first) and never nil (the JSON's []).
func ListIdeas(repoDir string, f IdeaFilter) ([]store.Idea, error) {
	state := f.State
	if state == "" {
		state = string(domain.IdeaActive)
	}
	if !ValidIdeaState(state) {
		return nil, fmt.Errorf("invalid idea state %q: %w", state, ErrIdeaStateInvalid)
	}
	ideas, err := store.LoadAllIdeas(repoDir)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(slug.Fold(f.Search))
	comp := slug.Make(f.Component)
	out := []store.Idea{}
	for _, i := range ideas {
		text := slug.Fold(i.ID + " " + i.Title + " " + i.Body)
		if (state == "all" || string(i.State) == state) && (comp == "" || slices.Contains(i.Components, comp)) && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			out = append(out, i)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if !out[a].CreatedAt.Equal(out[b].CreatedAt) {
			return out[a].CreatedAt.After(out[b].CreatedAt)
		}
		return out[a].ID > out[b].ID
	})
	return out, nil
}

// DropIdea discards an active idea without deleting it: active -> dropped,
// the reason (optional) persisted, the state re-read inside the backend lock.
func DropIdea(repoDir, projDir, id, reason string) (store.Idea, error) {
	id, err := CanonicalIdeaID(id)
	if err != nil {
		return store.Idea{}, err
	}
	var i store.Idea
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if i, err = loadActiveIdea(repoDir, id); err != nil {
			return "", err
		}
		if err := moveIdea(repoDir, &i, domain.ActionDrop, "", reasonPayload(reason)); err != nil {
			return "", err
		}
		return "cerne: drop " + id, nil
	})
	if err != nil {
		return store.Idea{}, err
	}
	return i, nil
}

// PromoteOptions are the caller's choices on a promote: Title replaces the
// derived title; Module and Force go to the feature core. Facets/Components
// replace the idea's axis when their Set flag is on, the other axis is
// inherited (F-0510, retag semantics); Capabilities link the new card in the
// same write. RequireComplete refuses a card the approve check would call
// untagged or capability-missing (the CLI's default; the server route leaves
// it off, as the UI approve does).
type PromoteOptions struct {
	Title, Module            string
	Force                    bool
	Facets, Components       []string
	SetFacets, SetComponents bool
	Capabilities             []string
	RequireComplete          bool
	Hold                     HoldAsk // F-0810: the card is born on hold
	OnBehalf                 string // the person's words, when an agent promotes for them
}

// tags are the card's: the idea's, unless a promote flag replaces them.
func (o PromoteOptions) tags(i store.Idea) (facets, components []string) {
	facets, components = i.Facets, i.Components
	if o.SetFacets {
		facets = o.Facets
	}
	if o.SetComponents {
		components = o.Components
	}
	return facets, components
}

// refuseIncompleteCard asks cardImpediments — the approve check's own
// predicate — about the card n would mint, and names what it lacks and the
// promote flags that complete it.
func refuseIncompleteCard(repoDir, ideaID string, n newFeature) error {
	imps, err := cardImpediments(repoDir, store.Feature{Facets: n.facets, Components: n.components, Capabilities: n.capabilities})
	if err != nil || len(imps) == 0 {
		return err
	}
	var lacks, fixes []string
	for _, im := range imps {
		switch im.Code {
		case ImpedimentUntagged:
			lacks = append(lacks, "no tag")
			fixes = append(fixes, "--facet <f> --component <c> (see 'cerne tags')")
		case ImpedimentCapabilityMissing:
			lacks = append(lacks, "no capability")
			fixes = append(fixes, "--capability C-… (see 'cerne capability list --tree')")
		}
	}
	if len(lacks) == 0 { // an impediment this message does not know is not one the promote refuses
		return nil
	}
	return fmt.Errorf("%w: %s would become a candidate with %s — pass %s, or --allow-incomplete to classify it later",
		ErrIncompleteCard, ideaID, strings.Join(lacks, " and "), strings.Join(fixes, " and "))
}

// PromoteIdea turns an active idea into a candidate feature: the idea's
// title is the card's title, whole (B-0108), the body the spec's context
// under "**Origem:** ideia [[I-NNNN]] (capturada em AAAA-MM-DD)", and the
// idea's tags are inherited. The idea then records promoted_to. Checking the
// idea, minting the feature and marking the idea are ONE mutation under the
// backend lock (C1): a racing drop either closes the idea first — the promote
// is refused, nothing created — or finds it already promoted. A non-blank
// title replaces the derived one (C9: an idea whose first line is a live
// feature's exact title). Module and Force go to the feature core
// (ValidateModule, the F-0147 guard). The zero PromoteOptions is the plain
// promote the server route runs.
func PromoteIdea(repoDir, projDir, id string, o PromoteOptions) (store.Idea, store.Feature, error) {
	if err := RequireFeatureFlow(projDir); err != nil { // F-0589
		return store.Idea{}, store.Feature{}, err
	}
	id, err := CanonicalIdeaID(id)
	if err != nil {
		return store.Idea{}, store.Feature{}, err
	}
	var i store.Idea
	var f store.Feature
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if i, err = loadActiveIdea(repoDir, id); err != nil {
			return "", err
		}
		// The context carries the body; when a --title replaces the idea's own,
		// the idea's title goes there too, so nothing the capture said is lost
		// (critic F-0419 #2).
		title := strings.TrimSpace(o.Title)
		if title == "" {
			title = i.Title
		}
		text := i.Body
		if title != i.Title {
			text = strings.TrimSpace(i.Title + "\n\n" + i.Body)
		}
		context := fmt.Sprintf("**Origem:** ideia [[%s]] (capturada em %s)\n\n%s", i.ID, i.CreatedAt.Format(time.DateOnly), text)
		facets, components := o.tags(i)
		n := prepareFeature("F", title, o.Module, "", facets, components, spectmpl.StubWithContextIn(store.DocsLanguage(repoDir), title, context), o.Force, "", "")
		if n.capabilities, err = knownCapabilities(repoDir, o.Capabilities); err != nil {
			return "", err
		}
		if o.RequireComplete && len(n.refused) == 0 { // a bad value is mint's to list
			if err := refuseIncompleteCard(repoDir, i.ID, n); err != nil {
				return "", err
			}
		}
		n.fromIdea = i.ID
		if n.origin, n.onBehalf, err = resolveOrigin(o.OnBehalf); err != nil {
			return "", err
		}
		if n.hold, err = o.Hold.birth(n.onBehalf); err != nil {
			return "", err
		}
		n.light = !projectGates(projDir).GauntletEnabled()
		if f, _, err = n.mint(repoDir); err != nil {
			return "", err
		}
		if i.Mirror != nil { // the outside issue follows the card (F-0449): its accept closes it
			m := *i.Mirror
			f.Mirror, f.ApprovalHeld = &m, o.Hold.On // a hold holds the sync too (F-0810)
			if err := store.SaveFeature(repoDir, f); err != nil {
				return "", err
			}
		}
		if err := moveIdea(repoDir, &i, domain.ActionPromote, f.ID, map[string]string{"promoted_to": f.ID}); err != nil {
			return "", err
		}
		if err := carryReferenceLinks(repoDir, i.ID, f.ID); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: promote %s to %s (%s)", id, f.ID, f.Title), nil
	})
	if err != nil {
		return store.Idea{}, store.Feature{}, err
	}
	return i, f, nil
}

// loadActiveIdea re-reads the idea inside the lock; ErrIdeaNotActive unless
// it is still active.
func loadActiveIdea(repoDir, id string) (store.Idea, error) {
	i, err := store.LoadIdea(repoDir, id)
	if err != nil {
		return store.Idea{}, err
	}
	if i.State != domain.IdeaActive {
		return store.Idea{}, notActive(i)
	}
	return i, nil
}

// ideaEventTypes names the event each idea move appends.
var ideaEventTypes = map[domain.Action]string{
	domain.ActionDrop:     "idea.dropped",
	domain.ActionPromote:  "idea.promoted",
	domain.ActionResolve:  "idea.resolved",
	domain.ActionReopen:   "idea.reopened",
	domain.ActionTransfer: "idea.transferred",
}

// reasonPayload is the event payload of a manual close: the trimmed reason,
// when there is one.
func reasonPayload(reason string) map[string]string {
	if reason = strings.TrimSpace(reason); reason == "" {
		return map[string]string{}
	}
	return map[string]string{"reason": reason}
}

// moveIdea applies action to i inside the caller's open backend critical
// section (it never takes the lock itself, so a feature transition can move
// the ideas it carries in its own commit): promote and transfer point it at
// target; promote, resolve and drop stamp closed_at; reopen clears the link
// and closed_at; drop and resolve keep payload["reason"]. It saves the idea
// and appends the action's event with payload.
func moveIdea(repoDir string, i *store.Idea, action domain.Action, target string, payload map[string]string) error {
	to, err := domain.TransitionIdea(i.State, action)
	if err != nil {
		return fmt.Errorf("%s: %w", i.ID, err)
	}
	now := time.Now().UTC()
	from := i.State
	i.State, i.UpdatedAt = to, now
	switch action {
	case domain.ActionPromote:
		i.PromotedTo, i.Reason, i.ClosedAt, i.PromotionHeld = target, "", &now, false
	case domain.ActionTransfer:
		i.PromotedTo = target
	case domain.ActionReopen:
		// F-0570: a promotion a person undid holds until the mirror sync sees
		// the issue leave the approval statuses (unlink, unpromote and the
		// card's reject or supersede all reopen here).
		i.PromotedTo, i.ClosedAt, i.PromotionHeld = "", nil, from == domain.IdeaPromoted && i.Mirror != nil
	case domain.ActionDrop, domain.ActionResolve:
		i.Reason, i.ClosedAt = payload["reason"], &now
	}
	if err := store.SaveIdea(repoDir, *i); err != nil {
		return err
	}
	return store.AppendEvent(repoDir, domain.NewEvent(i.ID, ideaEventTypes[action], payload, EventActor()))
}

// notActive names the idea's state and where it went: the feature it was
// promoted to, or why it was dropped.
func notActive(i store.Idea) error {
	switch {
	case i.PromotedTo != "":
		return fmt.Errorf("%w: %s is %s (promoted to %s)", ErrIdeaNotActive, i.ID, i.State, i.PromotedTo)
	case i.Reason != "":
		return fmt.Errorf("%w: %s is %s (reason: %s)", ErrIdeaNotActive, i.ID, i.State, i.Reason)
	}
	return fmt.Errorf("%w: %s is %s", ErrIdeaNotActive, i.ID, i.State)
}

// carryReferenceLinks adds feature fID to every live reference, and every
// active decision, informing the idea, keeping the idea (F-0389): the source
// stays tied to where it went.
func carryReferenceLinks(repoDir, ideaID, fID string) error {
	refs, err := ReferencesInforming(repoDir, ideaID)
	if err != nil {
		return err
	}
	for _, r := range refs {
		if r.State != domain.ReferenceCurrent || slices.Contains(r.Informs, fID) {
			continue
		}
		r.Informs = append(r.Informs, fID)
		r.UpdatedAt = time.Now().UTC()
		if err := store.SaveReference(repoDir, r); err != nil {
			return err
		}
		if err := appendLinkEvents(repoDir, "reference", r.ID, []string{fID}, nil, "promote"); err != nil {
			return err
		}
	}
	// The active decisions informing the idea follow it too (T-0018 critic
	// L3): a decision linked to an idea reaches the package of its feature.
	decs, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return err
	}
	for _, d := range decs {
		if d.State != domain.DecisionActive || !slices.Contains(d.Informs, ideaID) || slices.Contains(d.Informs, fID) {
			continue
		}
		d.Informs = append(d.Informs, fID)
		d.UpdatedAt = time.Now().UTC()
		if err := store.SaveDecision(repoDir, d); err != nil {
			return err
		}
		if err := appendLinkEvents(repoDir, "decision", d.ID, []string{fID}, nil, "promote"); err != nil {
			return err
		}
	}
	return nil
}

// legacyIdeas lists the ideas still stored in the pre-F-0419 text-only
// format, in ascending id order.
func legacyIdeas(repoDir string) ([]store.Idea, error) {
	all, err := store.LoadAllIdeas(repoDir)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(i store.Idea) bool { return !i.Legacy() }), nil
}

// strandedIdeas are the promoted ideas whose feature already went through a
// transition they must follow (done, rejected, superseded) without them:
// promoted before F-0419, they never saw it (critic F-0419 #1).
func strandedIdeas(repoDir string) ([]store.Idea, error) {
	all, err := store.LoadAllIdeas(repoDir)
	if err != nil {
		return nil, err
	}
	var out []store.Idea
	for _, i := range all {
		if i.State != domain.IdeaPromoted || i.PromotedTo == "" {
			continue
		}
		f, err := store.LoadFeature(repoDir, i.PromotedTo)
		if err != nil {
			return nil, err
		}
		if _, _, _, ok, err := followFeature(repoDir, f, ""); err != nil {
			return nil, err
		} else if ok {
			out = append(out, i)
		}
	}
	return out, nil
}

// toMigrate is what MigrateIdeas touches: the legacy ideas, then the stranded
// ones not already in that set, by id.
func toMigrate(repoDir string) (legacy, stranded []store.Idea, err error) {
	if legacy, err = legacyIdeas(repoDir); err != nil {
		return nil, nil, err
	}
	if stranded, err = strandedIdeas(repoDir); err != nil {
		return nil, nil, err
	}
	return legacy, stranded, nil
}

func unionIDs(a, b []store.Idea) []string {
	ids := append(ideaIDs(a), ideaIDs(b)...)
	slices.Sort(ids)
	return slices.Compact(ids)
}

// MigrateIdeas rewrites every idea stored as text only into title + body, in
// one commit with an idea.migrated event each (F-0419). It returns the ids it
// migrated — or, with dryRun, the ones it would — and nothing when none is
// left, so a second run writes nothing.
func MigrateIdeas(repoDir, projDir string, dryRun bool) ([]string, error) {
	legacy, stranded, err := toMigrate(repoDir)
	if err != nil || len(legacy)+len(stranded) == 0 || dryRun {
		return unionIDs(legacy, stranded), err
	}
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if legacy, stranded, err = toMigrate(repoDir); err != nil { // re-read under the lock
			return "", err
		}
		if len(legacy)+len(stranded) == 0 {
			return "", nil
		}
		for _, i := range legacy {
			if err := store.SaveIdea(repoDir, i); err != nil {
				return "", err
			}
			if err := store.AppendEvent(repoDir, domain.NewEvent(i.ID, "idea.migrated", nil, EventActor())); err != nil {
				return "", err
			}
		}
		// A stranded idea follows its feature now, as the transition would have
		// moved it (the same followFeature switch), with via=migrate on the event.
		for _, i := range stranded {
			f, err := store.LoadFeature(repoDir, i.PromotedTo)
			if err != nil {
				return "", err
			}
			action, target, payload, _, err := followFeature(repoDir, f, "")
			if err != nil {
				return "", err
			}
			payload["via"] = "migrate"
			if err := moveIdea(repoDir, &i, action, target, payload); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("cerne: migrate %d ideas to title and body, %d to their feature's state", len(legacy), len(stranded)), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		err = nil // someone migrated them between the read and the lock
	}
	return unionIDs(legacy, stranded), err
}

func ideaIDs(ideas []store.Idea) []string {
	ids := make([]string, len(ideas))
	for k, i := range ideas {
		ids[k] = i.ID
	}
	return ids
}

// ResolveIdea closes an active idea as taken care of: active -> resolved,
// closed_at stamped, the reason (optional) persisted. A promoted idea is not
// resolved by hand — it follows its feature.
func ResolveIdea(repoDir, projDir, id, reason string) (store.Idea, error) {
	id, err := CanonicalIdeaID(id)
	if err != nil {
		return store.Idea{}, err
	}
	var i store.Idea
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if i, err = loadActiveIdea(repoDir, id); err != nil {
			return "", err
		}
		if err := moveIdea(repoDir, &i, domain.ActionResolve, "", reasonPayload(reason)); err != nil {
			return "", err
		}
		return "cerne: resolve " + id, nil
	})
	if err != nil {
		return store.Idea{}, err
	}
	return i, nil
}

// ErrIdeaTargetClosed refuses linking an idea to a feature that is not live
// (candidate, approved or in_development): its lifecycle already decided the
// idea's fate.
var ErrIdeaTargetClosed = errors.New("the feature is not live (candidate, approved or in_development)")

// ErrIdeaLinked refuses unlinking an idea whose feature is implemented: the
// accept resolved it and a reject reopens it.
var ErrIdeaLinked = errors.New("the idea is carried by an implemented feature")

// LinkIdea points an active idea at the live feature that carries it: active
// -> promoted with promoted_to = featureID, the event carrying via=link, and
// the feature's from_idea set when it has none. From then on the idea follows
// that feature (moveLinkedIdeas). A feature that is not live refuses with
// nothing written.
func LinkIdea(repoDir, projDir, id, featureID string) (store.Idea, error) {
	id, err := CanonicalIdeaID(id)
	if err != nil {
		return store.Idea{}, err
	}
	featureID = strings.ToUpper(strings.TrimSpace(featureID))
	if !store.ValidFeatureID(featureID) { // every card kind on the board (F-0203), not only F- (B-0029)
		return store.Idea{}, fmt.Errorf("%q is not a card id (%s)", featureID, domain.FeaturePrefixesText())
	}
	var i store.Idea
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		f, err := store.LoadFeature(repoDir, featureID)
		if err != nil {
			return "", err
		}
		if !featureLive(f.State) {
			return "", fmt.Errorf("%w: %s is %s", ErrIdeaTargetClosed, f.ID, f.State)
		}
		if i, err = loadActiveIdea(repoDir, id); err != nil { // the sentinel resolve/drop/promote use (critic #6)
			return "", err
		}
		if err := linkIdeaLocked(repoDir, &f, &i); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: link %s -> %s", id, f.ID), nil
	})
	if err != nil {
		return store.Idea{}, err
	}
	return i, nil
}

// linkIdeaLocked is the body of LinkIdea, for a caller already holding the
// backend lock (a card's creation links at birth, F-0647): the idea moves to
// promoted via the link, the feature takes from_idea when it has none, and
// the idea's references follow it.
func linkIdeaLocked(repoDir string, f *store.Feature, i *store.Idea) error {
	if err := moveIdea(repoDir, i, domain.ActionPromote, f.ID, map[string]string{"promoted_to": f.ID, "via": "link"}); err != nil {
		return err
	}
	if f.FromIdea == "" {
		f.FromIdea = i.ID
		if err := store.SaveFeature(repoDir, *f); err != nil {
			return err
		}
	}
	return carryReferenceLinks(repoDir, i.ID, f.ID)
}

// UnlinkIdea hands a promoted idea back to active: promoted_to and closed_at
// cleared, idea.reopened carrying the feature, and the feature's from_idea
// cleared when it points at this idea. An idea that is not promoted refuses,
// and so does one whose feature is implemented: its accept resolves it and a
// reject reopens it.
func UnlinkIdea(repoDir, projDir, id string) (store.Idea, error) {
	id, err := CanonicalIdeaID(id)
	if err != nil {
		return store.Idea{}, err
	}
	var i store.Idea
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if i, err = store.LoadIdea(repoDir, id); err != nil {
			return "", err
		}
		if _, err := domain.TransitionIdea(i.State, domain.ActionReopen); err != nil {
			return "", fmt.Errorf("%s: %w", id, err)
		}
		f, err := store.LoadFeature(repoDir, i.PromotedTo)
		if err != nil {
			return "", err
		}
		// Implemented: its accept resolves the idea; done: it already accepted the
		// work the idea asked for (critic F-0419 #1) — unlinking reopens neither.
		if f.State == domain.StateImplemented || f.State == domain.StateDone {
			return "", fmt.Errorf("%w: %s is promoted to %s, which is %s — the accept resolves it and a reject reopens it", ErrIdeaLinked, id, f.ID, f.State)
		}
		if err := moveIdea(repoDir, &i, domain.ActionReopen, "", map[string]string{"feature": f.ID, "via": "unlink"}); err != nil {
			return "", err
		}
		if f.FromIdea == id || borrowsMirror(f, i) {
			if f.FromIdea == id {
				f.FromIdea = ""
			}
			if borrowsMirror(f, i) { // the issue link goes back with the idea (B-0076)
				f.Mirror = nil
			}
			if err := store.SaveFeature(repoDir, f); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("cerne: unlink %s from %s", id, f.ID), nil
	})
	if err != nil {
		return store.Idea{}, err
	}
	return i, nil
}

// borrowsMirror reports whether f holds the issue link of idea i, lent by the
// promote (F-0449). It goes back with the idea whenever the idea returns to
// active, so the card stops driving an issue whose request is live again
// (B-0076). A card with an issue of its own has another URL.
func borrowsMirror(f store.Feature, i store.Idea) bool {
	return f.Mirror != nil && i.Mirror != nil && f.Mirror.URL == i.Mirror.URL
}

// ErrPromotionNotUndoable is an unpromote refused: the idea is not promoted,
// it was linked to a card it did not create, or the card left candidate.
var ErrPromotionNotUndoable = errors.New("the promotion cannot be undone")

// UnpromoteIdea undoes a promotion (B-0076): the candidate the promote minted
// is rejected with an automatic reason, and that reject hands the idea back to
// active with its issue link (moveLinkedIdeas), in one commit that never
// reaches the tracker. An idea linked to a card it did not create, or a card
// past candidate, is refused with nothing written.
// ponytail: the checks run before the reject takes the lock; a card approved
// in between is rejected anyway. Move them into the transition if that race
// ever shows up.
func UnpromoteIdea(repoDir, projDir, id string) (store.Idea, store.Feature, error) {
	id, err := CanonicalIdeaID(id)
	if err != nil {
		return store.Idea{}, store.Feature{}, err
	}
	i, err := store.LoadIdea(repoDir, id)
	if err != nil {
		return store.Idea{}, store.Feature{}, err
	}
	if i.State != domain.IdeaPromoted {
		return store.Idea{}, store.Feature{}, fmt.Errorf("%w: %s is %s, not promoted", ErrPromotionNotUndoable, id, i.State)
	}
	f, err := store.LoadFeature(repoDir, i.PromotedTo)
	if err != nil {
		return store.Idea{}, store.Feature{}, err
	}
	linked, err := ideaLinked(repoDir, id)
	if err != nil {
		return store.Idea{}, store.Feature{}, err
	}
	if linked || f.FromIdea != id {
		return store.Idea{}, store.Feature{}, fmt.Errorf("%w: %s points at %s, which its promotion did not create — use 'cerne idea unlink %s'", ErrPromotionNotUndoable, id, f.ID, id)
	}
	if f.State != domain.StateCandidate {
		return store.Idea{}, store.Feature{}, fmt.Errorf("%w: %s is %s — reject it with 'cerne feature reject %s'", ErrPromotionNotUndoable, f.ID, f.State, f.ID)
	}
	if _, err := TransitionFeature(repoDir, projDir, f.ID, domain.ActionReject, "", "promotion of "+id+" undone", nil); err != nil {
		return store.Idea{}, store.Feature{}, err
	}
	if i, err = store.LoadIdea(repoDir, id); err != nil {
		return store.Idea{}, store.Feature{}, err
	}
	if f, err = store.LoadFeature(repoDir, f.ID); err != nil {
		return store.Idea{}, store.Feature{}, err
	}
	return i, f, nil
}

// ideaLinked reports whether the last promotion of idea id was an 'idea link'
// to an existing card rather than a promote that minted one.
func ideaLinked(repoDir, id string) (bool, error) {
	evs, err := store.ReadAllEvents(repoDir) // ReadEvents leaves the idea events out
	if err != nil {
		return false, err
	}
	linked := false
	for _, ev := range evs {
		if ev.EntityID == id && ev.Type == ideaEventTypes[domain.ActionPromote] {
			linked = ev.Payload["via"] == "link"
		}
	}
	return linked, nil
}

// RetagIdea sets the tag axes of an idea, in any state, in the backend clone at
// repoDir (F-0482). Each axis is replaced only when its set flag is true (an
// empty slice with set=true clears it); everything else is preserved. An
// unknown facet aborts with nothing written. Appends idea.retagged.
func RetagIdea(repoDir, projDir, id string, facets, components []string, setFacets, setComponents, force bool) (store.Idea, error) {
	id, err := CanonicalIdeaID(id)
	if err != nil {
		return store.Idea{}, err
	}
	var i store.Idea
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if i, err = store.LoadIdea(repoDir, id); err != nil {
			return "", err
		}
		if setFacets {
			nf, err := domain.NormalizeFacets(facets)
			if err != nil {
				return "", err // unknown facet: idea untouched
			}
			i.Facets = nf
		}
		if setComponents {
			i.Components = domain.NormalizeComponents(components)
			if err := checkComponents(repoDir, i.Components, force); err != nil {
				return "", err
			}
		}
		i.UpdatedAt = time.Now().UTC()
		if err := store.SaveIdea(repoDir, i); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "idea.retagged", map[string]string{
			"facets":     strings.Join(i.Facets, ","),
			"components": strings.Join(i.Components, ","),
		}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return "cerne: retag " + id, nil
	})
	if err != nil {
		return store.Idea{}, err
	}
	return i, nil
}

// ErrIdeaUnchanged: EditIdea was given the text the idea already has.
var ErrIdeaUnchanged = errors.New("nothing changed")

// ErrIdeaStale: the idea changed after the caller read it.
var ErrIdeaStale = errors.New("the idea changed since you read it")

// ErrIdeaNotDropped: RestoreIdea on an idea that is not dropped.
var ErrIdeaNotDropped = errors.New("the idea is not dropped")

// EditIdea replaces the title and/or body of an active idea (F-0620); nil
// leaves a field alone. The title follows CreateIdea's rules. A non-nil
// expect is the updated_at the caller read: a different one is ErrIdeaStale,
// compared inside the lock. The same text is ErrIdeaUnchanged, no commit.
// Appends idea.edited. The Mirror of an imported issue is kept as is: the
// issue on the other side does not change.
func EditIdea(repoDir, projDir, id string, title, body *string, expect *time.Time) (store.Idea, error) {
	id, err := CanonicalIdeaID(id)
	if err != nil {
		return store.Idea{}, err
	}
	if title != nil {
		t, err := checkIdeaTitle(*title)
		if err != nil {
			return store.Idea{}, err
		}
		title = &t
	}
	var i store.Idea
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if i, err = store.LoadIdea(repoDir, id); err != nil {
			return "", err
		}
		if i.State != domain.IdeaActive {
			err := notActive(i)
			if i.PromotedTo != "" {
				err = fmt.Errorf("%w; its text now lives in the spec of %s", err, i.PromotedTo)
			}
			return "", err
		}
		if expect != nil && !expect.Equal(i.UpdatedAt) {
			return "", fmt.Errorf("%w: %s", ErrIdeaStale, id)
		}
		oldTitle := i.Title
		bodyChanged := false
		if title != nil {
			i.Title = *title
		}
		if body != nil {
			nb := strings.TrimSpace(*body)
			bodyChanged = nb != i.Body
			i.Body = nb
		}
		if i.Title == oldTitle && !bodyChanged {
			return "", fmt.Errorf("%w: %s", ErrIdeaUnchanged, id)
		}
		i.UpdatedAt = time.Now().UTC()
		if err := store.SaveIdea(repoDir, i); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "idea.edited", map[string]string{
			"old_title":    oldTitle,
			"new_title":    i.Title,
			"body_changed": strconv.FormatBool(bodyChanged),
		}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return "cerne: edit " + id, nil
	})
	if err != nil {
		return store.Idea{}, err
	}
	return i, nil
}

// RestoreIdea brings a dropped idea back to active, clearing its reason and
// closing date (F-0620). Appends idea.reopened.
func RestoreIdea(repoDir, projDir, id string) (store.Idea, error) {
	id, err := CanonicalIdeaID(id)
	if err != nil {
		return store.Idea{}, err
	}
	var i store.Idea
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if i, err = store.LoadIdea(repoDir, id); err != nil {
			return "", err
		}
		if i.State != domain.IdeaDropped {
			return "", fmt.Errorf("%w: %s is %s", ErrIdeaNotDropped, id, i.State)
		}
		i.Reason = ""
		if err := moveIdea(repoDir, &i, domain.ActionReopen, "", nil); err != nil {
			return "", err
		}
		return "cerne: restore " + id, nil
	})
	if err != nil {
		return store.Idea{}, err
	}
	return i, nil
}
