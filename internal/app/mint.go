package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// newFeature is a creation request already normalized outside the lock;
// mint writes it inside the caller's critical section, so a caller with its
// own mutation (an idea's promotion, F-0312) creates the feature atomically
// with its other writes.
type newFeature struct {
	prefix, title, module, parent, specBody, owner, priority string
	facets, components                                       []string
	capabilities                                             []string // F-0510: validated C- ids a promote links at birth
	links                                                    []string // F-0647: I-/P- ids a creation links at birth, validated before the id is spent
	force                                                    bool
	fromIdea                                                 string      // F-0312: the idea a promote mints it from
	fixes                                                    string      // F-0321: the feature this one corrects
	origin, onBehalf                                         string      // T-0005: who asked for it, and the quote when an agent relays a human
	light                                                    bool        // F-0364: light mode — scaffold without the bar guide
	seeded                                                   bool        // B-0192: specBody is cerne's seed from --context
	hold                                                     store.Hold  // F-0810: the mark it is born with; zero for none
	parentCandidate                                          bool        // F-0804: a task's parent, read by check
	author                                                   DocAuthor   // F-0375: the spec body's writer; zero for a stub
	command                                                  []error     // F-0775: what the command refused on its own; with any, mint writes nothing
	refused                                                  refusalList // F-0775: bad facet and priority values, listed with the rest by mint
}

// prepareFeature normalizes a request. A bad value does not stop it: it is
// kept for mint, which refuses with everything at once (F-0775).
func prepareFeature(prefix, title, module, parent string, facets, components []string, specBody string, force bool, owner, priority string) newFeature {
	if c := domain.CanonicalID(parent); c != "" {
		parent = c // a blank parent stays raw so validateParent refuses it
	}
	n := newFeature{prefix: prefix, title: strings.TrimSpace(title), module: module, parent: parent, specBody: specBody,
		owner: strings.TrimSpace(owner), components: domain.NormalizeComponents(components), force: force}
	for _, raw := range facets {
		ok, err := domain.NormalizeFacets([]string{raw})
		n.refused.add("--facet", err)
		if len(ok) > 0 && !slices.Contains(n.facets, ok[0]) {
			n.facets = append(n.facets, ok[0])
		}
	}
	p, err := domain.NormalizePriority(priority)
	n.priority = p
	n.refused.add("--priority", err)
	return n
}

// known is every refusal found before the backend is read.
func (n newFeature) known() refusalList {
	var l refusalList
	for _, err := range n.command {
		l.add("", err)
	}
	// A command that refused something checked the title itself: an empty one
	// here may only be a --file it could not read.
	if n.title == "" && len(n.command) == 0 {
		l.add("", fmt.Errorf("the feature title cannot be empty"))
	}
	for _, r := range n.refused {
		l.add(r.option, r.err)
	}
	return l
}

// mintCheck is what the checks of a request leave for the write.
type mintCheck struct {
	id     string
	forced bool // --force overrode live similars (F-0147)
}

// mint runs the guards, mints the id and writes entity, spec and event; it
// returns the backend commit message. The caller holds the backend lock.
func (n newFeature) mint(repoDir string) (store.Feature, string, error) {
	c, err := n.check(repoDir)
	if err != nil {
		return store.Feature{}, "", err
	}
	f, err := n.write(repoDir, c)
	if err != nil {
		return store.Feature{}, "", err
	}
	msg := fmt.Sprintf("cerne: create %s (%s)", f.ID, n.title)
	if len(n.links) > 0 {
		msg += "; link " + strings.Join(n.links, ", ")
	}
	return f, msg, nil
}

// check runs every check before anything is written and refuses with all that
// failed. Reading the next id spends nothing. A returned error that is not a
// refusal is a failure to read the backend, and stops at once. It also leaves
// in n the validated capabilities and links, and the tags --fixes lends a bug.
func (n *newFeature) check(repoDir string) (mintCheck, error) {
	var c mintCheck
	proj, err := store.LoadProject(repoDir)
	if err != nil {
		return c, err
	}
	refused := n.known()
	refused.add("--module", ValidateModule(n.module, proj.Modules))
	if c.forced, err = n.checkTitle(repoDir, &refused); err != nil {
		return c, err
	}
	if err := n.checkBirthIDs(repoDir, &refused); err != nil {
		return c, err
	}
	if c.id, err = store.NextID(repoDir, n.prefix); err != nil {
		return c, err
	}
	parentOK, err := n.checkParent(repoDir, c.id, &refused)
	if err != nil {
		return c, err
	}
	if err := n.checkFixes(repoDir, c.id, &refused); err != nil {
		return c, err
	}
	if err := n.checkNewComponents(repoDir, &refused); err != nil {
		return c, err
	}
	if n.prefix == "T" && parentOK {
		if err := n.checkTaskParent(repoDir, &refused); err != nil {
			return c, err
		}
	}
	return c, refused.err()
}

// checkTitle refuses a title a live card has, or one near it. An exact
// duplicate does not also list itself as similar.
func (n *newFeature) checkTitle(repoDir string, refused *refusalList) (forced bool, err error) {
	if n.title == "" {
		return false, nil
	}
	err = checkDuplicateTitle(repoDir, n.title)
	if errors.Is(err, ErrDuplicateTitle) {
		refused.add("", err)
		return false, nil
	}
	if err != nil {
		return false, err
	}
	forced, err = guardRegistration(repoDir, n.title, n.force)
	if errors.Is(err, ErrSimilarExists) {
		refused.add("", err)
		return false, nil
	}
	return forced, err
}

// checkBirthIDs refuses each bad --capability and --link, and keeps the good
// ones canonical.
func (n *newFeature) checkBirthIDs(repoDir string, refused *refusalList) error {
	var caps, links []string
	for _, raw := range n.capabilities {
		ok, err := activeCapabilities(repoDir, []string{raw})
		if errors.Is(err, ErrUnknownCapability) {
			refused.add("--capability", err)
		} else if err != nil {
			return err
		}
		caps = appendNew(caps, ok)
	}
	for _, raw := range n.links {
		ok, err := linkableAtBirth(repoDir, []string{raw})
		if errors.Is(err, ErrBirthLink) {
			refused.add("--link", err)
		} else if err != nil {
			return err
		}
		links = appendNew(links, ok)
	}
	n.capabilities, n.links = caps, links
	return nil
}

// appendNew appends the values list does not hold yet.
func appendNew(list, values []string) []string {
	for _, v := range values {
		if !slices.Contains(list, v) {
			list = append(list, v)
		}
	}
	return list
}

// checkParent reports whether there is a parent and it is usable.
func (n *newFeature) checkParent(repoDir, id string, refused *refusalList) (bool, error) {
	if n.parent == "" {
		return false, nil
	}
	err := validateParent(repoDir, id, n.parent)
	for _, is := range []error{ErrParentNotFound, ErrParentTerminal, domain.ErrParentSelf, domain.ErrParentCycle} {
		if errors.Is(err, is) {
			refused.add("--parent", err)
			return false, nil
		}
	}
	return err == nil, err
}

// checkFixes validates --fixes and, for a bug, lends it the target's tags
// where the caller gave none (T-0006). A bad target lends nothing to check.
func (n *newFeature) checkFixes(repoDir, id string, refused *refusalList) error {
	if n.fixes == "" {
		return nil
	}
	err := validateFixes(repoDir, id, n.fixes)
	if errors.Is(err, ErrFixesNotFound) || errors.Is(err, ErrFixesCycle) {
		refused.add("--fixes", err)
		return nil
	}
	if err != nil || n.prefix != "B" {
		return err
	}
	tgt, err := store.LoadFeature(repoDir, n.fixes)
	if err != nil {
		return err
	}
	if len(n.facets) == 0 {
		n.facets = tgt.Facets
	}
	if len(n.components) == 0 {
		n.components = tgt.Components
	}
	if len(n.capabilities) == 0 {
		n.capabilities = tgt.Capabilities
	}
	return nil
}

// checkNewComponents refuses every component near an existing one.
func (n *newFeature) checkNewComponents(repoDir string, refused *refusalList) error {
	if n.force || len(n.components) == 0 {
		return nil
	}
	use, err := ComponentUsage(repoDir)
	if err != nil {
		return err
	}
	for _, near := range nearComponents(n.components, use) {
		refused.add("--component", near)
	}
	return nil
}

// checkTaskParent reads, in the birth's critical section, whether the task's
// parent is still a candidate, so the task is born one (F-0804). A candidate
// bug is refused: its check carries no child (F-0789).
func (n *newFeature) checkTaskParent(repoDir string, refused *refusalList) error {
	p, err := store.LoadFeature(repoDir, n.parent)
	if err != nil {
		return err
	}
	n.parentCandidate = p.State == domain.StateCandidate
	if n.parentCandidate && domain.IsBugID(p.ID) {
		refused.add("--parent", fmt.Errorf("%w: %s — a person approves the bug first ('cerne feature approve %s'), or register a feature with --parent", errCandidateBugParent, p.ID, p.ID))
	}
	return nil
}

// birthState is candidate, except for a task under a parent past candidacy and
// for a bug a human reported, which are their own approval (T-0006: a bug the
// agent found waits).
func (n newFeature) birthState() domain.FeatureState {
	if (n.prefix == "T" && !n.parentCandidate) || (n.prefix == "B" && n.origin == "human") {
		return domain.StateApproved
	}
	return domain.StateCandidate
}

// write saves the entity, its spec, the parent's plan slot, the event and the
// links of a request that passed every check.
func (n newFeature) write(repoDir string, c mintCheck) (store.Feature, error) {
	now := time.Now().UTC()
	f := store.Feature{
		ID:           c.id,
		Title:        n.title,
		Module:       n.module,
		Parent:       n.parent,
		Fixes:        n.fixes,
		State:        n.birthState(),
		Facets:       n.facets,
		Components:   n.components,
		Capabilities: n.capabilities,
		Owner:        n.owner,
		Priority:     n.priority,
		FromIdea:     n.fromIdea,
		Origin:       n.origin,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if n.prefix != "T" { // a task follows its parent (F-0810)
		h := n.hold
		if h.By == "" {
			h = store.Hold{By: EventActor(), At: now}
		}
		f.Hold = &h
	}
	if err := store.SaveFeature(repoDir, f); err != nil {
		return f, err
	}
	if err := n.writeDocs(repoDir, c.id); err != nil {
		return f, err
	}
	if f.State == domain.StateApproved {
		if err := markBornApproved(repoDir, f.ID, n.seeded && n.prefix == "T"); err != nil {
			return f, err
		}
	}
	if err := store.AppendEvent(repoDir, n.createdEvent(f, c.forced)); err != nil {
		return f, err
	}
	if f.Hold != nil && f.Hold.On { // the history says since when and why (F-0811)
		if err := appendHold(repoDir, f.ID, *f.Hold, ""); err != nil {
			return f, err
		}
	}
	if err := linkAtBirth(repoDir, &f, n.links); err != nil {
		return f, err
	}
	if n.author == (DocAuthor{}) {
		return f, nil
	}
	return f, n.author.recordDocEdited(repoDir, c.id, "spec", f.State, nil)
}

// writeDocs writes the spec and, under a parent, the parent's plan stub.
func (n newFeature) writeDocs(repoDir, id string) error {
	if body := n.specBody; strings.TrimSpace(body) != "" {
		if n.light {
			body = spectmpl.WithoutGauntlet(body)
		}
		if _, err := writeSpecBody(repoDir, id, body, true); err != nil {
			return err
		}
	} else if err := writeSpecStub(repoDir, id, n.title, n.light); err != nil {
		return err
	}
	// F-0235: a parent gaining its first (or another) child is decomposition —
	// scaffold its plan-with-execution-map now, not only at approve (F-0213),
	// so the epic is never registered without a plan slot. No-op if a real
	// plan already exists; fires in any parent state, candidate included.
	if n.parent == "" {
		return nil
	}
	p, err := store.LoadFeature(repoDir, n.parent)
	if err != nil {
		return err
	}
	return writePlanStub(repoDir, n.parent, p.Title)
}

func (n newFeature) createdEvent(f store.Feature, forced bool) domain.Event {
	payload := map[string]string{"title": n.title, "module": n.module}
	if n.parent != "" {
		payload["parent"] = n.parent
	}
	if n.fixes != "" {
		payload["fixes"] = n.fixes
	}
	if n.onBehalf != "" {
		payload["on_behalf"] = n.onBehalf
	}
	if n.prefix == "B" && f.State == domain.StateApproved {
		payload["approved"] = "by report"
	}
	if forced {
		// The guard saw live similars and --force overrode it (F-0147) —
		// leave the audit trail on the creation event.
		payload["guard"] = "forced"
	}
	return domain.NewEvent(f.ID, "feature.created", payload, EventActor())
}
