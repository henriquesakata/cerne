package app

import (
	"errors"
	"fmt"
	"github.com/henriquesakata/cerne/internal/materialize"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/plantmpl"
	"github.com/henriquesakata/cerne/internal/restmpl"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrUnknownDoc is returned by SaveFeatureDoc for a doc name outside the
// spec/plan/result lifecycle set.
var ErrUnknownDoc = errors.New("unknown feature document")

// ErrNotCandidate is returned by the Backlog chat's refine path (F-0256) and
// 'cerne feature spec' for a feature past approval: in development the spec is
// the contract being built, not a chat draft; the refusal names the state's
// path (DocFixPhrase). An approved spec stays open to the chat (F-0318, revoking
// F-0262's chat restriction for approved only) — rewriting it stales the
// approval like any other write.
var ErrNotCandidate = errors.New("the feature is past approval")

// ErrParentNotFound is returned when a feature's parent (epic) does not exist.
var ErrParentNotFound = errors.New("parent feature (epic) not found")

// ErrFixesNotFound is returned when --fixes names a feature that does not exist
// (F-0321): the correction link is refused before anything is written.
var ErrFixesNotFound = errors.New("the feature it fixes was not found")

// ErrFixesCycle is returned when --fixes names the feature itself, or the
// feature that already fixes it (F-0321): a correction link never loops.
var ErrFixesCycle = errors.New("a feature cannot fix itself or the feature that fixes it")

// ErrParentTerminal is returned when the parent (epic) is in a terminal state
// (superseded/rejected): new work is not filed under a dead epic.
var ErrParentTerminal = errors.New("the parent feature (epic) is closed")

// ErrOnBehalfEmpty refuses a blank --on-behalf quote (T-0005): the claim that a
// human asked is only auditable with their words.
var ErrOnBehalfEmpty = errors.New("--on-behalf needs the human's words, not a blank quote")

// ErrParentRequired is returned when creating a task without a parent: a task
// is an execution unit of a PRD, never free-floating (F-0203).
var ErrParentRequired = errors.New("a task requires --parent (the F-/E- it decomposes)")

// ErrParentNotCommitted is returned when a task's parent is still a candidate:
// the task is born approved because the human gate was paid on the parent PRD,
// which therefore must be past its own candidacy (F-0203).
var ErrParentNotCommitted = errors.New("the parent feature is not committed yet (still candidate)")

// ErrTitleFrozen is returned when renaming a feature in a terminal state
// (implemented/rejected/superseded): its title is frozen history.
var ErrTitleFrozen = errors.New("the feature's title is frozen")

// ErrFeatureFrozen is returned for a feature past the live states
// (implemented/done/rejected/superseded, domain.TitleEditable's definition of
// terminal): by SetFeature (owner/priority), and by every document write of the
// feature — SaveFeatureDoc and the draft commands (CheckDocWritable) and
// `cerne push` (F-0305), whose refusal names the state's path (DocFixPhrase).
var ErrFeatureFrozen = errors.New("the feature is closed")

// DocFixPhrase renders, in English, how document doc of feature id in state s
// is corrected — the sentence every closed-feature refusal carries (F-0305).
// The path itself comes from lint.Correction, the one table (F-0307).
func DocFixPhrase(id, doc string, s domain.FeatureState) string {
	kind, cmd := lint.Correction(s, id, doc)
	switch kind {
	case lint.CorrectByPush:
		return "edit it under .docs/ ('cerne pull') and run '" + cmd + "'"
	case lint.CorrectByAmend:
		return "correct it with '" + cmd + "'"
	case lint.CorrectByErrata:
		return "append an erratum with '" + cmd + "'"
	}
	return NoCorrectionNote(id)
}

// NoCorrectionNote is the sentence for a document no command changes
// (lint.CorrectNone: rejected, superseded) — terminal history (F-0307).
func NoCorrectionNote(id string) string {
	return fmt.Sprintf("no command changes it: terminal history ('cerne feature errata %s' only annotates)", id)
}

// CheckDocWritable loads feature id and returns it when its document doc may be
// written — only while the feature is live (domain.TitleEditable). Past that it
// returns ErrFeatureFrozen wrapped, naming the state's path (DocFixPhrase). The
// one rule every whole-document write routes through (F-0305): SaveFeatureDoc
// and the draft commands, which call it again inside the backend lock because
// their provider call runs outside it.
func CheckDocWritable(repoDir, id, doc string) (store.Feature, error) {
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return store.Feature{}, err
	}
	if !domain.TitleEditable(f.State) {
		return f, fmt.Errorf("%w: %s (%s) — %s", ErrFeatureFrozen, id, f.State, DocFixPhrase(id, doc, f.State))
	}
	return f, nil
}

// ErrDuplicateTitle is returned when creating a feature whose normalized title
// (domain.NormalizeTitle, the F-0045 rule) matches a live feature: the usual
// cause is a retry of a creation that failed after the entity already reached
// the backend (F-0121). Terminal states never block — history is not a veto.
var ErrDuplicateTitle = errors.New("a live feature with this title already exists")

// featureDocFilenames maps the API doc name to its backend filename.
var featureDocFilenames = map[string]string{
	"spec":   "spec.md",
	"plan":   "plan.md",
	"result": "result.md",
}

// CreateFeature creates a candidate feature with a spec stub, appends the
// feature.created event, commits+pushes the backend and refreshes the
// docs.lock snapshot. The shared core behind `cerne feature new` (CLI) and
// POST /api/features (server). Module rules are enforced (see ValidateModule).
// facets/components tag the feature on the shared D-0002 axes (facet closed-set,
// component curated), extended to features by D-0003 — validated before any side
// effect so an unknown facet aborts without minting an id or writing a file.
func CreateFeature(repoDir, projDir, title, module, parent string, facets, components []string) (store.Feature, error) {
	return CreateFeatureWithSpec(repoDir, projDir, title, module, parent, facets, components, "", false, "", "")
}

// CreateFeatureWithSpec is CreateFeature with the one-shot spec path (F-0120):
// a non-empty specBody is stamped with the cerne_id frontmatter and written as
// the real spec — the feature is born with its context captured, nothing left
// to fill or push. An empty body scaffolds the usual stub. force bypasses the
// duplicate-registration guard (F-0147) for a consciously distinct problem —
// the exact-title guard (F-0121) is never bypassed.
func CreateFeatureWithSpec(repoDir, projDir, title, module, parent string, facets, components []string, specBody string, force bool, owner, priority string) (store.Feature, error) {
	return createFeatureCore(repoDir, projDir, "F", title, module, parent, facets, components, specBody, force, owner, priority, "", DocAuthor{}, "", nil, nil)
}

// CreateFeatureWithSpecBy is the chat's CreateFeatureWithSpec (F-0375): the
// spec's writer is the [llm] config the chat called, named by the caller.
func CreateFeatureWithSpecBy(repoDir, projDir, title, module, parent string, facets, components []string, specBody string, by DocAuthor) (store.Feature, error) {
	return createFeatureCore(repoDir, projDir, "F", title, module, parent, facets, components, specBody, false, "", "", "", by, "", nil, nil)
}

// CreateTaskWithSpec creates a task (T-, F-0203): an execution unit of a
// committed PRD, born approved — the human gate was paid on the parent. The
// parent is mandatory and must be past candidacy; every refusal happens before
// anything is written.
func CreateTaskWithSpec(repoDir, projDir, title, module, parent string, facets, components []string, specBody string, force bool, owner, priority, onBehalf string) (store.Feature, error) {
	if strings.TrimSpace(parent) == "" {
		return store.Feature{}, ErrParentRequired
	}
	return createFeatureCore(repoDir, projDir, "T", title, module, parent, facets, components, specBody, force, owner, priority, "", DocAuthor{}, onBehalf, nil, nil)
}

// createFeatureCore is the shared creation flow behind F-/E-/T- (F-0203). The
// prefix decides only the id sequence and the two task rules: born approved and
// committed-parent required. Everything else — guards, stub, event, sync — is
// identical across the three. A spec body is recorded as written by by — the
// zero DocAuthor resolves this process's (F-0375); cerne's stub by nobody.
func createFeatureCore(repoDir, projDir, prefix, title, module, parent string, facets, components []string, specBody string, force bool, owner, priority, fixes string, by DocAuthor, onBehalf string, capabilities, links []string) (store.Feature, error) {
	origin, quote, err := resolveOrigin(onBehalf)
	if err != nil {
		return store.Feature{}, err
	}
	return createFeatureOrigin(repoDir, projDir, prefix, title, module, parent, facets, components, specBody, force, owner, priority, fixes, by, origin, quote, capabilities, links)
}

// createFeatureOrigin is createFeatureCore with the origin already resolved
// (T-0006: the UI form is human by construction, whatever CERNE_ACTOR says).
func createFeatureOrigin(repoDir, projDir, prefix, title, module, parent string, facets, components []string, specBody string, force bool, owner, priority, fixes string, by DocAuthor, origin, quote string, capabilities, links []string) (store.Feature, error) {
	n, err := prepareFeature(prefix, title, module, parent, facets, components, specBody, force, owner, priority)
	n.fixes = fixes
	if err != nil {
		return store.Feature{}, err
	}
	n.capabilities, n.links = capabilities, links
	n.origin, n.onBehalf = origin, quote
	if strings.TrimSpace(specBody) != "" {
		if by == (DocAuthor{}) {
			by = docAuthor(projDir)
		}
		n.author = by
	}
	n.light = !projectGates(projDir).GauntletEnabled()
	// The whole creation — duplicate guard, id mint, entity+spec+event writes —
	// runs inside ONE critical section of the backend lock (F-0121): a
	// concurrent local process can neither sweep the half-written state into
	// its own commit nor mint the same id.
	var f store.Feature
	err = MutateAndSnapshot(repoDir, projDir, func() (msg string, err error) {
		f, msg, err = n.mint(repoDir)
		return msg, err
	})
	if err != nil {
		return store.Feature{}, err
	}
	return f, nil
}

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
	fromIdea                                                 string    // F-0312: the idea a promote mints it from
	fixes                                                    string    // F-0321: the feature this one corrects
	origin, onBehalf                                         string    // T-0005: who asked for it, and the quote when an agent relays a human
	light                                                    bool      // F-0364: light mode — scaffold without the bar guide
	author                                                   DocAuthor // F-0375: the spec body's writer; zero for a stub
}

func prepareFeature(prefix, title, module, parent string, facets, components []string, specBody string, force bool, owner, priority string) (newFeature, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return newFeature{}, fmt.Errorf("the feature title cannot be empty")
	}
	normFacets, err := domain.NormalizeFacets(facets)
	if err != nil {
		return newFeature{}, err
	}
	normPriority, err := domain.NormalizePriority(priority)
	if err != nil {
		return newFeature{}, err
	}
	if c := domain.CanonicalID(parent); c != "" {
		parent = c // a blank parent stays raw so validateParent refuses it
	}
	return newFeature{prefix: prefix, title: title, module: module, parent: parent, specBody: specBody,
		owner: strings.TrimSpace(owner), priority: normPriority, facets: normFacets,
		components: domain.NormalizeComponents(components), force: force}, nil
}

// mint runs the guards, mints the id and writes entity, spec and event; it
// returns the backend commit message. The caller holds the backend lock.
func (n newFeature) mint(repoDir string) (store.Feature, string, error) {
	prefix, title, module, parent, specBody, force, fixes := n.prefix, n.title, n.module, n.parent, n.specBody, n.force, n.fixes
	var f store.Feature
	err := func() error {
		proj, err := store.LoadProject(repoDir)
		if err != nil {
			return err
		}
		if err := ValidateModule(module, proj.Modules); err != nil {
			return err
		}
		if err := checkDuplicateTitle(repoDir, title); err != nil {
			return err
		}
		forced, err := guardRegistration(repoDir, title, force)
		if err != nil {
			return err
		}
		if n.capabilities, err = activeCapabilities(repoDir, n.capabilities); err != nil {
			return err // before NextID: a bad C- id mints nothing (F-0514)
		}
		if n.links, err = linkableAtBirth(repoDir, n.links); err != nil {
			return err // before NextID too: a bad I-/P- id mints nothing (F-0647)
		}
		id, err := store.NextID(repoDir, prefix)
		if err != nil {
			return err
		}
		if parent != "" {
			if err := validateParent(repoDir, id, parent); err != nil {
				return err
			}
		}
		if fixes != "" {
			if err := validateFixes(repoDir, id, fixes); err != nil {
				return err
			}
		}
		state := domain.StateCandidate
		facets, components := n.facets, n.components
		capabilities := n.capabilities
		if prefix == "B" {
			// T-0006: a human report is its own approval; a bug the agent found
			// waits for the human. --fixes lends the target's tags where the
			// caller gave none.
			if n.origin == "human" {
				state = domain.StateApproved
			}
			if fixes != "" {
				tgt, err := store.LoadFeature(repoDir, fixes)
				if err != nil {
					return err
				}
				if len(facets) == 0 {
					facets = tgt.Facets
				}
				if len(components) == 0 {
					components = tgt.Components
				}
				capabilities = tgt.Capabilities
			}
		}
		if err := checkComponents(repoDir, components, force); err != nil {
			return err
		}
		if prefix == "T" {
			// A task is born approved: its human gate is the parent PRD's, which
			// therefore must be committed (past candidacy) itself.
			p, err := store.LoadFeature(repoDir, parent)
			if err != nil {
				return err
			}
			if p.State == domain.StateCandidate {
				return fmt.Errorf("%w: %s — approve the PRD before decomposing it", ErrParentNotCommitted, parent)
			}
			state = domain.StateApproved
		}
		now := time.Now().UTC()
		f = store.Feature{
			ID:           id,
			Title:        title,
			Module:       module,
			Parent:       parent,
			Fixes:        fixes,
			State:        state,
			Facets:       facets,
			Components:   components,
			Capabilities: capabilities,
			Owner:        n.owner,
			Priority:     n.priority,
			FromIdea:     n.fromIdea,
			Origin:       n.origin,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := store.SaveFeature(repoDir, f); err != nil {
			return err
		}
		if strings.TrimSpace(specBody) != "" {
			if n.light {
				specBody = spectmpl.WithoutGauntlet(specBody)
			}
			if _, err := writeSpecBody(repoDir, id, specBody, true); err != nil {
				return err
			}
		} else if err := writeSpecStub(repoDir, id, title, n.light); err != nil {
			return err
		}
		// F-0235: a parent gaining its first (or another) child is decomposition —
		// scaffold its plan-with-execution-map now, not only at approve (F-0213),
		// so the epic is never registered without a plan slot. No-op if a real
		// plan already exists; fires in any parent state, candidate included.
		if parent != "" {
			p, err := store.LoadFeature(repoDir, parent)
			if err != nil {
				return err
			}
			if err := writePlanStub(repoDir, parent, p.Title); err != nil {
				return err
			}
		}
		payload := map[string]string{"title": title, "module": module}
		if parent != "" {
			payload["parent"] = parent
		}
		if fixes != "" {
			payload["fixes"] = fixes
		}
		if n.onBehalf != "" {
			payload["on_behalf"] = n.onBehalf
		}
		if prefix == "B" && state == domain.StateApproved {
			payload["approved"] = "by report"
		}
		if forced {
			// The guard saw live similars and --force overrode it (F-0147) —
			// leave the audit trail on the creation event.
			payload["guard"] = "forced"
		}
		ev := domain.NewEvent(id, "feature.created", payload, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return err
		}
		if err := linkAtBirth(repoDir, &f, n.links); err != nil {
			return err
		}
		if n.author == (DocAuthor{}) {
			return nil
		}
		return n.author.recordDocEdited(repoDir, id, "spec", f.State, nil)
	}()
	if err != nil {
		return store.Feature{}, "", err
	}
	msg := fmt.Sprintf("cerne: create %s (%s)", f.ID, title)
	if len(n.links) > 0 {
		msg += "; link " + strings.Join(n.links, ", ")
	}
	return f, msg, nil
}

// RetagFeature sets the tag axes of a feature in the backend clone at repoDir.
// Each axis is replaced only when its set flag is true, so a caller can update
// facets without touching components (or clear an axis by passing an empty slice
// with set=true); every other field is preserved. Every state is retaggable,
// the dead-history ones (superseded/rejected) included (F-0482): only the body
// of a closed entity is immutable, its tags are a living index. Facets are validated against the
// closed set before any write. Appends feature.retagged and syncs backend +
// docs.lock.
func RetagFeature(repoDir, projDir, id string, facets, components []string, setFacets, setComponents, force bool) (store.Feature, error) {
	var f store.Feature
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		f, err = store.LoadFeature(repoDir, id)
		if err != nil {
			return "", err
		}
		if setFacets {
			nf, err := domain.NormalizeFacets(facets)
			if err != nil {
				return "", err // unknown facet: feature untouched
			}
			f.Facets = nf
		}
		if setComponents {
			f.Components = domain.NormalizeComponents(components)
			if err := checkComponents(repoDir, f.Components, force); err != nil {
				return "", err
			}
		}
		f.UpdatedAt = time.Now().UTC()
		if err := store.SaveFeature(repoDir, f); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "feature.retagged", map[string]string{
			"facets":     strings.Join(f.Facets, ","),
			"components": strings.Join(f.Components, ","),
		}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: retag %s", id), nil
	})
	if err != nil {
		return store.Feature{}, err
	}
	return f, nil
}

// checkDuplicateTitle refuses a creation whose normalized title collides with
// a live (candidate/approved/in_development) feature — the F-0121 retry guard,
// same identity rule as the F-0045 import guard. Terminal features never block.
func checkDuplicateTitle(repoDir, title string) error {
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return err
	}
	norm := domain.NormalizeTitle(title)
	for _, f := range feats {
		switch f.State {
		case domain.StateCandidate, domain.StateApproved, domain.StateInDevelopment:
			if domain.NormalizeTitle(f.Title) == norm {
				return fmt.Errorf("%w: %s (%s) — if this is a retry of a failed creation, the feature is already in the backend; advance the existing one or use a different title", ErrDuplicateTitle, f.ID, f.State)
			}
		}
	}
	return nil
}

// ValidateModule enforces the project module rules: with 2+ declared modules a
// non-empty module is required; whenever the project declares modules, a
// non-empty module must be one of them.
func ValidateModule(module string, modules []string) error {
	if len(modules) >= 2 && module == "" {
		return fmt.Errorf("--module is required in this project (modules: %s)", strings.Join(modules, ", "))
	}
	if module != "" && len(modules) > 0 && !slices.Contains(modules, module) {
		return fmt.Errorf("module %q does not exist in the project (modules: %s)", module, strings.Join(modules, ", "))
	}
	return nil
}

// validateFixes checks that the feature id corrects, fixes, exists
// (ErrFixesNotFound, wrapped) and closes no loop: neither id itself nor a
// feature that already fixes id (ErrFixesCycle, wrapped). A terminal target is
// accepted: the fixed feature is normally implemented — that is how its defect
// escaped.
func validateFixes(repoDir, id, fixes string) error {
	if fixes == id {
		return fmt.Errorf("%w: %s", ErrFixesCycle, id)
	}
	target, err := store.LoadFeature(repoDir, fixes)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: %s", ErrFixesNotFound, fixes)
	}
	if err != nil {
		return err
	}
	if target.Fixes == id {
		return fmt.Errorf("%w: %s already fixes %s", ErrFixesCycle, fixes, id)
	}
	return nil
}

// validateParent checks that a non-empty parent is a usable epic for childID:
// it exists (ErrParentNotFound), is not terminal (ErrParentTerminal), and the
// link introduces no cycle (domain.ErrParentSelf/ErrParentCycle). childID is the
// feature being (re)parented — pass the freshly minted ID on create, where a
// cycle is impossible but the check stays uniform.
func validateParent(repoDir, childID, parent string) error {
	// The parent is an id, not a path: refuse a non-feature shape before the
	// path-based load, and a value that only resolved as a path ("./F-0001",
	// or "f-0001" on a case-insensitive filesystem) after it.
	if !domain.IsFeatureID(parent) {
		return fmt.Errorf("%w: %s", ErrParentNotFound, parent)
	}
	p, err := store.LoadFeature(repoDir, parent)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.ID != parent) {
		return fmt.Errorf("%w: %s", ErrParentNotFound, parent)
	}
	if err != nil {
		return err
	}
	if p.State == domain.StateSuperseded || p.State == domain.StateRejected {
		return fmt.Errorf("%w: %s (%s)", ErrParentTerminal, parent, p.State)
	}
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return err
	}
	parentOf := make(map[string]string, len(feats))
	for _, f := range feats {
		if f.Parent != "" {
			parentOf[f.ID] = f.Parent
		}
	}
	if err := domain.ValidateParentLink(childID, parent, parentOf); err != nil {
		return fmt.Errorf("invalid epic link: %w", err)
	}
	return nil
}

// SetFeatureParent reparents a feature under the epic parent (or clears it when
// parent is empty), appends a feature.reparented event, then commits, pushes
// and refreshes the docs.lock snapshot. A no-op when the parent is unchanged.
// The parent is stored canonical (domain.CanonicalID). store.ErrNotFound (wrapped) for an unknown feature; the validateParent
// sentinels for an invalid link.
func SetFeatureParent(repoDir, projDir, id, parent string) error {
	id = domain.CanonicalID(id) // the child's event and commit carry the stored id
	if c := domain.CanonicalID(parent); c != "" {
		parent = c // a whitespace-only parent stays raw so validateParent refuses it ("" alone clears)
	}
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			return "", err
		}
		if f.Parent == parent {
			return "", nil // unchanged: writes nothing, surfaces as ErrNothingToCommit
		}
		if parent != "" {
			if err := validateParent(repoDir, id, parent); err != nil {
				return "", err
			}
		}
		from := f.Parent
		f.Parent = parent
		f.UpdatedAt = time.Now().UTC()
		if err := store.SaveFeature(repoDir, f); err != nil {
			return "", err
		}
		// F-0235: reparenting under a new epic is decomposition too — scaffold its
		// plan-with-execution-map the same as creation does (no-op if a real plan
		// already exists).
		if parent != "" {
			p, err := store.LoadFeature(repoDir, parent)
			if err != nil {
				return "", err
			}
			if err := writePlanStub(repoDir, parent, p.Title); err != nil {
				return "", err
			}
		}
		ev := domain.NewEvent(id, "feature.reparented", map[string]string{"from": from, "to": parent}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		msg := fmt.Sprintf("cerne: reparent %s to %s", id, parent)
		if parent == "" {
			msg = fmt.Sprintf("cerne: clear parent of %s", id)
		}
		return msg, nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return nil // unchanged parent: a successful no-op
	}
	return err
}

// RenameFeature changes a live feature's title, appends a feature.renamed event,
// then commits, pushes and refreshes the docs.lock snapshot. A no-op (returns
// nil, nothing committed) when the trimmed title is unchanged. The title is
// data, mutable only while the feature is live: ErrTitleFrozen (wrapped) for a
// terminal state (implemented/rejected/superseded). An empty/whitespace title is
// rejected; store.ErrNotFound (wrapped) for an unknown feature.
func RenameFeature(repoDir, projDir, id, newTitle string) error {
	newTitle = strings.TrimSpace(newTitle)
	if newTitle == "" {
		return fmt.Errorf("the feature title cannot be empty")
	}
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			return "", err
		}
		if f.Title == newTitle {
			return "", nil // unchanged: writes nothing, surfaces as ErrNothingToCommit
		}
		if !domain.TitleEditable(f.State) {
			return "", fmt.Errorf("%w: %s (%s)", ErrTitleFrozen, id, f.State)
		}
		from := f.Title
		f.Title = newTitle
		f.UpdatedAt = time.Now().UTC()
		if err := store.SaveFeature(repoDir, f); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "feature.renamed", map[string]string{"from": from, "to": newTitle}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: rename %s", id), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return nil // unchanged title: a successful no-op
	}
	return err
}

// SetFeature changes a live feature's owner, priority and/or fixes link in place, appends
// a feature.set event, then commits, pushes and refreshes the docs.lock
// snapshot (F-0204). Each field is replaced only when its set flag is true, so
// a caller can update priority without touching owner (mirrors RetagFeature).
// Priority is validated against the closed set before any write
// (ErrInvalidPriority, wrapped); a terminal feature (domain.TitleEditable's
// definition — implemented/done/rejected/superseded) is frozen (ErrFeatureFrozen,
// wrapped); store.ErrNotFound (wrapped) for an unknown feature. A non-empty
// fixes must name an existing feature (ErrFixesNotFound, wrapped, F-0321)
// other than id and not one that fixes id (ErrFixesCycle, wrapped); an empty
// one clears the link.
func SetFeature(repoDir, projDir, id, owner, priority, fixes string, setOwner, setPriority, setFixes bool) (store.Feature, error) {
	var f store.Feature
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		f, err = store.LoadFeature(repoDir, id)
		if err != nil {
			return "", err
		}
		if !domain.TitleEditable(f.State) {
			return "", fmt.Errorf("%w: %s (%s)", ErrFeatureFrozen, id, f.State)
		}
		payload := map[string]string{}
		if setOwner {
			f.Owner = strings.TrimSpace(owner)
			payload["owner"] = f.Owner
		}
		if setPriority {
			np, err := domain.NormalizePriority(priority)
			if err != nil {
				return "", err // invalid priority: feature untouched
			}
			f.Priority = np
			payload["priority"] = f.Priority
		}
		if setFixes {
			fixes = strings.TrimSpace(fixes)
			if fixes != "" {
				if err := validateFixes(repoDir, id, fixes); err != nil {
					return "", err
				}
			}
			f.Fixes = fixes
			payload["fixes"] = fixes
		}
		f.UpdatedAt = time.Now().UTC()
		if err := store.SaveFeature(repoDir, f); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "feature.set", payload, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: set %s", id), nil
	})
	if err != nil {
		return store.Feature{}, err
	}
	return f, nil
}

// SaveFeatureDoc writes the markdown content of a feature lifecycle document
// (doc ∈ spec|plan|result) to content/features/<id>/<doc>.md, then commits,
// pushes and refreshes the docs.lock snapshot. A byte-identical write is a
// successful no-op (like SaveArtifact). ErrUnknownDoc for an invalid doc name;
// store.ErrNotFound (wrapped) when the feature does not exist; ErrFeatureFrozen
// (wrapped, naming the state's path) past the live states — F-0072's boundary,
// moved by F-0305: the result of an implemented feature changes only through
// AmendFeatureResult, which carries a reason; later, only errata. The writer
// is this process's (docAuthor, F-0375).
func SaveFeatureDoc(repoDir, projDir, id, doc, content string) error {
	return SaveFeatureDocBy(repoDir, projDir, id, doc, content, "", docAuthor(projDir))
}

// SaveFeatureDocBy is SaveFeatureDoc with the writer named by the caller
// (F-0375): the UI editor is a human, whatever the server's environment says.
// base, when not empty, is the ContentHash of the document the writer loaded
// (F-0464): the clone is first brought to origin and a document that hashes
// otherwise refuses the write with *ContentConflictError (ErrContentConflict).
func SaveFeatureDocBy(repoDir, projDir, id, doc, content, base string, by DocAuthor) error {
	return saveFeatureDoc(repoDir, projDir, id, doc, content, base, "", by, nil)
}

// ErrSendBackReason refuses a save of a Ready card's spec or plan that carries
// no reason: the save sends the card back to development (F-0612), so the
// writer confirms it and says what did not meet the demand.
var ErrSendBackReason = errors.New("the spec or plan of a Ready card changes only by sending it back to development with a reason: 'cerne feature amend <id> --doc <doc> --file <doc.md> --reason \"<why>\"' (the UI asks for the reason on save)")

// SaveFeatureDocWithReason is SaveFeatureDocBy for a writer that may be
// sending a Ready card back (F-0612): on an implemented card's spec or plan,
// reason is the one-line why on the feature.reverted event; elsewhere it is
// unused.
func SaveFeatureDocWithReason(repoDir, projDir, id, doc, content, base, reason string, by DocAuthor) error {
	return saveFeatureDoc(repoDir, projDir, id, doc, content, base, reason, by, nil)
}

// saveFeatureDoc is SaveFeatureDocBy with also, when not nil, run inside the
// same critical section — after the state check, before the document is
// written — so what it writes lands in the same commit (F-0556); the payload
// it returns rides on the write's feature.doc_edited event.
func saveFeatureDoc(repoDir, projDir, id, doc, content, base, reason string, by DocAuthor, also func(store.Feature) (map[string]string, error)) error {
	filename, ok := featureDocFilenames[doc]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownDoc, doc)
	}
	if err := checkCerneID(id, content); err != nil {
		return err
	}
	content = StripDraftBase(content) // F-0714: the line of 'cerne show --doc' is never stored
	var sentBack bool
	err := mutateAndSnapshot(repoDir, projDir, base != "", func() (string, error) {
		sentBack = false // the closure reruns after a rebase retry
		f, err := CheckDocWritable(repoDir, id, doc)
		// A Ready card's spec or plan is writable: the save sends it back (F-0612).
		if errors.Is(err, ErrFeatureFrozen) && f.State == domain.StateImplemented && doc != "result" {
			sentBack, err = true, nil
			if reason = strings.TrimSpace(reason); reason == "" || strings.ContainsAny(reason, "\r\n") {
				return "", ErrSendBackReason
			}
		}
		if err != nil {
			return "", err
		}
		path := FeatureDocPath(repoDir, id, filename)
		cur, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if err := checkBase(cur, base); err != nil {
			return "", err
		}
		// The event below is itself a change, so the byte-identical no-op has to be
		// detected here — captureChanges would always see the appended event.
		if err == nil && string(cur) == content {
			return "", fmt.Errorf("%w: %s", gitback.ErrNothingToCommit, path)
		}
		extra := planSpecDigest(repoDir, id, doc, []byte(content), nil)
		if also != nil {
			more, err := also(f)
			if err != nil {
				return "", err
			}
			if extra == nil {
				extra = more
			} else {
				maps.Copy(extra, more)
			}
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return "", err
		}
		// The audit trail of the write (F-0262): the backend commit is not
		// queryable by lint or stats. state is the state at write time. Whether an
		// approval went stale is decided by content since F-0318, not by this
		// event (lint.SpecChangedAfterApproval). F-0375: and who wrote it.
		if sentBack {
			rev, err := store.ArchiveDocRevision(repoDir, id, doc, string(cur))
			if err != nil {
				return "", err
			}
			extra = maps.Clone(extra)
			if extra == nil {
				extra = map[string]string{}
			}
			extra["rev"] = strconv.Itoa(rev)
			extra["reason"] = reason
			if err := by.recordDocEdited(repoDir, id, doc, f.State, extra); err != nil {
				return "", err
			}
			if err := sendBack(repoDir, &f, reason, doc, rev); err != nil {
				return "", err
			}
			return fmt.Sprintf("cerne: update %s/%s", id, filename), nil
		}
		if err := by.recordDocEdited(repoDir, id, doc, f.State, extra); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: update %s/%s", id, filename), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return nil // backend already had exactly this content
	}
	if err == nil && sentBack {
		_ = notifySentBack(repoDir, projDir, id) // the notice is best-effort here: the save has no output to carry it
	}
	return err
}

// UpdateCandidateSpec rewrites a candidate's — or an approved feature's (F-0318)
// — spec.md from the body the user confirmed in the Backlog chat (F-0256),
// through the same gated write path as the registration: cerne_id restamped by
// writeSpecBody, commit+push+snapshot by MutateAndSnapshot. It is the ONLY
// chat-driven write to an existing entity, and it deliberately touches nothing
// but the document — no state transition (approve stays a human gate, F-0131),
// no retitle. On an approved feature a different spec stales the approval
// (lint.SpecChangedAfterApproval). Past approval it refuses with
// ErrNotCandidate; the state is re-read inside the lock, so a concurrent start
// cannot be raced. A body whose stored form is already spec.md is a successful
// no-op (changed false: no write, no event, no commit — F-0328), like
// SaveFeatureDoc's byte-identical write — judged against origin, not a clone
// that may trail it (mutateAndSnapshotLatest). Returns the feature as stored.
// The writer is this process's (docAuthor, F-0375).
func UpdateCandidateSpec(repoDir, projDir, id, specBody string, from ...*DraftBase) (f store.Feature, changed bool, err error) {
	return updateSpec(repoDir, projDir, id, specBody, docAuthor(projDir), draftOf(from))
}

// UpdateCandidateSpecBy is UpdateCandidateSpec with the writer named by the
// caller (F-0375): the chat confirmation is the [llm] config it called.
func UpdateCandidateSpecBy(repoDir, projDir, id, specBody string, by DocAuthor) (f store.Feature, changed bool, err error) {
	return updateSpec(repoDir, projDir, id, specBody, by, nil)
}

func updateSpec(repoDir, projDir, id, specBody string, by DocAuthor, from *DraftBase) (f store.Feature, changed bool, err error) {
	if f, err = loadCandidate(repoDir, id); err != nil {
		return store.Feature{}, false, err
	}
	err = mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
		cur, err := loadCandidate(repoDir, id)
		if err != nil {
			return "", err
		}
		f = cur
		content, err := stampedDoc(id, "spec", specBody, false)
		if err != nil {
			return "", err
		}
		// Detected here, not by captureChanges: the event below is itself a change.
		stored, readErr := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
		if readErr == nil && string(stored) == content {
			return "", fmt.Errorf("%w: %s/spec.md", gitback.ErrNothingToCommit, id)
		}
		text, extra, err := from.check(repoDir, f, "spec", stored, content, by)
		if err != nil {
			return "", err
		}
		if readErr == nil && string(stored) == text { // a merge can add up to it
			return "", fmt.Errorf("%w: %s/spec.md", gitback.ErrNothingToCommit, id)
		}
		if _, err := writeSpecBody(repoDir, id, text, false); err != nil {
			return "", err
		}
		// Same trail as the feature-page editor (F-0262): the backend commit is not
		// queryable by lint or by the entity history, so the write announces itself.
		// It matters more here since F-0265 — the writer can be the agent, and the
		// actor is what tells a spec the agent rewrote from one the human did.
		if err := by.recordDocEdited(repoDir, id, "spec", f.State, extra); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: update %s/spec.md", id), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return f, false, nil // the stored spec is already this body
	}
	if err != nil {
		return store.Feature{}, false, err
	}
	return f, true, nil
}

// ErrAmendNotImplemented is returned by AmendFeatureResult for a feature that is
// not implemented; the message names the path of its state (DocFixPhrase).
var ErrAmendNotImplemented = errors.New("only the result of an implemented feature can be amended")

// ErrAmendBaseMoved refuses an amend whose result changed in the backend after
// the copy the caller edited (F-0555): replacing it would lose that update.
var ErrAmendBaseMoved = errors.New("the result changed in the backend after your copy")

// AmendFeatureResult replaces the result.md of an IMPLEMENTED feature, with the
// reason on the event (F-0305): the correction window between `complete` and
// the human `accept`, which then reads the amended result. ErrAmendNotImplemented
// for any other state, re-read inside the lock; ErrResultIncomplete when the new
// result fails the result checks — the mutation's error resets the clone, so
// the previous result stays. A blank reason or body is refused before the
// backend is touched. A body equal to the stored result is a successful no-op
// (changed false: no write, no event, no commit), like SaveFeatureDoc's
// byte-identical write — after the state check, judged against origin
// (mutateAndSnapshotLatest). Returns the feature as stored
// (state unchanged).
func AmendFeatureResult(repoDir, projDir, id, body, reason string) (f store.Feature, changed bool, err error) {
	return amendResult(repoDir, projDir, id, body, reason, false, false, "", nil)
}

// AmendFeatureResultFromDraft is AmendFeatureResult for the command that takes
// a draft (F-0714): from says which version it started from.
func AmendFeatureResultFromDraft(repoDir, projDir, id, body, reason string, from *DraftBase) (store.Feature, bool, error) {
	return amendResult(repoDir, projDir, id, body, reason, false, false, "", from)
}

// AmendFeatureResultOnBase is AmendFeatureResult for a body edited from a copy
// whose hash is baseSum, "" when .docs/ never received one (F-0555, push):
// inside the same locked read that fast-forwards to origin, a stored result
// that is neither that copy nor already the body is ErrAmendBaseMoved, and
// nothing is written. from is the version the body's own cerne_base line names
// (B-0154), nil when it has none.
func AmendFeatureResultOnBase(repoDir, projDir, id, body, reason, baseSum string, from *DraftBase) (store.Feature, bool, error) {
	return amendResult(repoDir, projDir, id, body, reason, false, true, baseSum, from)
}

// AmendCompletedResult is AmendFeatureResult for the card a complete has just
// carried to done through the automatic accept (B-0090): the cost stamp, which
// the complete runs after the transition, writes through it. The caller is the
// complete path alone; a done card a human accepted stays closed to amends.
func AmendCompletedResult(repoDir, projDir, id, body, reason string) (store.Feature, bool, error) {
	return amendResult(repoDir, projDir, id, body, reason, true, false, "", nil)
}

func amendResult(repoDir, projDir, id, body, reason string, allowDone, checkBase bool, baseSum string, from *DraftBase) (f store.Feature, changed bool, err error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return store.Feature{}, false, errors.New("an amend needs a reason: pass --reason \"<why>\"")
	}
	if strings.TrimSpace(body) == "" {
		return store.Feature{}, false, errors.New("empty result body: pass the full result via --file <result.md> or on stdin")
	}
	content, err := stampedDoc(id, "result", body, false)
	if err != nil {
		return store.Feature{}, false, err
	}
	by := docAuthor(projDir)
	err = mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
		var err error
		if f, err = store.LoadFeature(repoDir, id); err != nil {
			return "", err
		}
		if f.State != domain.StateImplemented && !(allowDone && f.State == domain.StateDone) {
			return "", fmt.Errorf("%w: %s is %s — %s", ErrAmendNotImplemented, id, f.State, DocFixPhrase(id, "result", f.State))
		}
		path := FeatureDocPath(repoDir, id, "result.md")
		if cur, err := os.ReadFile(path); err == nil && checkBase && (baseSum == "" || ContentHash(cur) != baseSum) && string(cur) != content {
			return "", fmt.Errorf("%w: %s/result.md was amended elsewhere — run 'cerne pull' (it merges, or stashes the remote copy under .docs/.conflicts/), then push again", ErrAmendBaseMoved, id)
		}
		// Detected here, not by captureChanges: the event below is itself a change.
		stored, readErr := os.ReadFile(path)
		if readErr == nil && string(stored) == content {
			return "", fmt.Errorf("%w: %s", gitback.ErrNothingToCommit, path)
		}
		text, extra, err := from.check(repoDir, f, "result", stored, content, by)
		if err != nil {
			return "", err
		}
		if readErr == nil && string(stored) == text { // a merge can add up to it
			return "", fmt.Errorf("%w: %s", gitback.ErrNothingToCommit, path)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return "", err
		}
		if err := CheckResultRecord(repoDir, f, projectGates(projDir)); err != nil {
			return "", err // an amend does not trade one debt for another
		}
		payload := map[string]string{"reason": reason}
		maps.Copy(payload, extra)
		if err := by.recordDocEdited(repoDir, id, "result", f.State, payload); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: amend %s/result.md", id), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return f, false, nil // the stored result is already this body
	}
	if err != nil {
		return store.Feature{}, false, err
	}
	return f, true, nil
}

// ErrAmendDocState is returned by AmendFeatureDoc for a feature that is neither
// approved nor in development; the message names the path of its state.
var ErrAmendDocState = errors.New("only the spec or plan of an approved or in-development feature can be amended")

// ErrAppendedAmendment is returned by AmendFeatureDoc for a body that appends
// an amendment as a section (lint.AmendmentLines) instead of rewriting the text.
var ErrAppendedAmendment = errors.New("the body appends an amendment as a section")

// mergedAmendment is the refusal of a section --merge would bring in: it matches
// ErrAppendedAmendment without its words about the body.
type mergedAmendment string

func (e mergedAmendment) Error() string        { return string(e) }
func (e mergedAmendment) Is(target error) bool { return target == ErrAppendedAmendment }

// ErrAmendNoDoc is returned by AmendFeatureDoc for a spec or plan that is
// absent or still the template stub: there is no text to amend, and archiving
// it would leave an empty revision in an append-only history.
var ErrAmendNoDoc = errors.New("no document to amend yet")

// AmendFeatureDoc replaces the spec or plan (doc) of an APPROVED or
// IN-DEVELOPMENT feature with a reason (F-0338): the replaced body is archived
// byte for byte as revision rev of that document (store.ArchiveDocRevision) and
// the feature.doc_edited event carries reason and rev — one commit, the state
// untouched. On an approved feature a new spec stales the approval like any
// edit (lint.SpecChangedAfterApproval); the plan has no approved copy. A blank
// reason or body, a doc other than spec|plan and a body with an appended
// amendment heading are refused before the backend is touched; another state
// is refused inside the lock (ErrAmendDocState, naming the state's path). A
// body equal to the stored one by lint.SpecContent is a successful no-op
// (changed false: no revision, no event, no commit), judged against origin. A
// document absent or still the stub is refused inside the lock (ErrAmendNoDoc):
// its first text goes in through .docs/ + push.
//
// The session guard (F-0485, guardAmend) runs inside the lock, before any
// write: active work of another session or actor on the card or a live child
// refuses with ErrActiveWorkElsewhere, unless force — then the event carries
// guard: forced and the crossed works' ids. notes are the lines to print after
// a write: warnings, the crossed works, and in development what the amend
// changes at once.
func AmendFeatureDoc(repoDir, projDir, id, doc, body, reason string, force bool, from ...*DraftBase) (f store.Feature, rev int, changed bool, notes []string, err error) {
	if doc != "spec" && doc != "plan" {
		return store.Feature{}, 0, false, nil, fmt.Errorf("%w: %q (amend takes spec or plan; the result has its own amend)", ErrUnknownDoc, doc)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return store.Feature{}, 0, false, nil, errors.New("an amend needs a reason: pass --reason \"<why>\"")
	}
	if strings.ContainsAny(reason, "\r\n") {
		return store.Feature{}, 0, false, nil, errors.New("the reason must be one line: no line breaks in --reason")
	}
	emptyBody := fmt.Errorf("empty %s body: pass the full %s via --file <%s.md> or on stdin", doc, doc, doc)
	if strings.TrimSpace(body) == "" {
		return store.Feature{}, 0, false, nil, emptyBody
	}
	appended := func(text string) error {
		if lines := lint.AmendmentLines(strings.ReplaceAll(text, "\r\n", "\n")); len(lines) > 0 {
			return fmt.Errorf("%w (line %d): write the amendment into the criterion or task it changes, then amend the whole %s", ErrAppendedAmendment, lines[0], doc)
		}
		return nil
	}
	if err := appended(body); err != nil {
		return store.Feature{}, 0, false, nil, err
	}
	content, err := stampedDoc(id, doc, body, false)
	if err != nil {
		return store.Feature{}, 0, false, nil, err
	}
	if !doccheck.HasRealContent([]byte(content)) {
		return store.Feature{}, 0, false, nil, emptyBody // frontmatter or a stub only
	}
	filename := doc + ".md"
	by := docAuthor(projDir)
	var sentBack bool
	err = mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
		sentBack = false // the closure reruns after a rebase retry
		var err error
		if f, err = store.LoadFeature(repoDir, id); err != nil {
			return "", err
		}
		switch f.State {
		case domain.StateApproved, domain.StateInDevelopment, domain.StateImplemented:
		case domain.StateCandidate:
			return "", fmt.Errorf("%w: %s is candidate — before the approve the spec is a draft: edit it under .docs/ ('cerne pull' + 'cerne push') or with 'cerne feature spec %s'; there is no plan yet", ErrAmendDocState, id, id)
		default:
			return "", fmt.Errorf("%w: %s is %s — %s", ErrAmendDocState, id, f.State, DocFixPhrase(id, doc, f.State))
		}
		path := FeatureDocPath(repoDir, id, filename)
		cur, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if !doccheck.HasRealContent(cur) {
			return "", fmt.Errorf("%w: %s has no %s yet — the first text goes in through .docs/ (write .docs/current/features/%s-…/%s, then 'cerne push')", ErrAmendNoDoc, id, doc, id, filename)
		}
		// Detected here, not by captureChanges: the event below is itself a change.
		if string(lint.SpecContent(cur)) == string(lint.SpecContent([]byte(content))) {
			return "", fmt.Errorf("%w: %s", gitback.ErrNothingToCommit, path)
		}
		text, base, err := draftOf(from).check(repoDir, f, doc, cur, content, by)
		if err != nil {
			return "", err
		}
		if string(lint.SpecContent(cur)) == string(lint.SpecContent([]byte(text))) { // a merge can add up to it
			return "", fmt.Errorf("%w: %s", gitback.ErrNothingToCommit, path)
		}
		if appended(text) != nil { // the draft passed it: the section is the current text's
			return "", mergedAmendment(fmt.Sprintf("the current %s of %s holds an amendment appended as a section, which --merge would bring into your draft: nothing was written. "+
				"Write that section into the text it changes first ('cerne show %s --doc %s > <file>', edit, 'cerne feature amend %s --doc %s --file <file> --reason \"<why>\"'), then run your command again with --merge naming the new current version, "+
				"which 'cerne show %s --doc %s' prints in its cerne_base line",
				doc, id, id, doc, id, doc, id, doc))
		}
		// Before any write, so a refused amend leaves no revision behind.
		crossed, guardNotes, err := guardAmend(repoDir, f, doc, force)
		if err != nil {
			return "", err
		}
		notes = guardNotes
		if rev, err = store.ArchiveDocRevision(repoDir, id, doc, string(cur)); err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return "", err
		}
		extra := map[string]string{"reason": reason, "rev": strconv.Itoa(rev)}
		if len(crossed) > 0 {
			extra["guard"] = "forced"
			extra["works"] = strings.Join(crossed, ",")
		}
		maps.Copy(extra, planSpecDigest(repoDir, id, doc, []byte(text), nil))
		maps.Copy(extra, base)
		if err := by.recordDocEdited(repoDir, id, doc, f.State, extra); err != nil {
			return "", err
		}
		if f.State == domain.StateImplemented {
			sentBack = true
			if err := sendBack(repoDir, &f, reason, doc, rev); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("cerne: amend %s/%s", id, filename), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return f, 0, false, nil, nil // the stored document already says this
	}
	if err != nil {
		return store.Feature{}, 0, false, nil, err
	}
	if sentBack {
		notes = append(notes, notifySentBack(repoDir, projDir, id)...)
	}
	return f, rev, true, notes, nil
}

// ErrBodyFrontmatter is returned by stampedDoc for a body whose opening '---'
// block cerne will not store: another feature's cerne_id, no cerne_id at all,
// or a block that never closes. The message says which (F-0328).
var ErrBodyFrontmatter = errors.New("refused frontmatter")

// ErrEmptyBody is returned by stampedDoc for a body with nothing but its
// frontmatter (or nothing at all): it would store an empty document — wipe a
// spec, or birth a feature with neither stub nor context (F-0328 critic C5).
var ErrEmptyBody = errors.New("empty body")

// frontmatterRefusal is one refusal's full text, matching ErrBodyFrontmatter
// without prefixing it: the result's messages stay the amend's own words.
type frontmatterRefusal string

func (e frontmatterRefusal) Error() string        { return string(e) }
func (e frontmatterRefusal) Is(target error) bool { return target == ErrBodyFrontmatter }

// dropBlank drops the blank lines lines open with.
func dropBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	return lines
}

// stampedDoc is the stored form of a whole-document body (doc ∈ spec|result),
// under ONE cerne_id frontmatter: the body's own block when it already names
// id (what `cerne show --doc <doc>` prints, extra keys kept; a quoted id is
// stored unquoted, as every cerne_id reader expects; the keys an OKF pull
// projects dropped), cerne's stamp when the body has no block. A block naming another id is refused — it is another
// document — and so is a '---' opening with no cerne_id, or one that opens no
// block at all (see leadingBlock), which cerne cannot tell from a rule. CRLF is
// stored as LF, and a BOM is dropped wherever the leading blank lines put it.
// fresh marks a new feature's spec: id is not minted yet, so a refusal names
// only what the body carries and points at no `cerne show` of it (C4). The rule
// of the amend (F-0305), shared with every spec write since F-0328.
func stampedDoc(id, doc, body string, fresh bool) (string, error) {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.TrimSpace(strings.TrimLeft(body, "\ufeff \t\r\n"))
	inner, rest, opens, closed := doccheck.LeadingBlock(strings.Split(body, "\n"))
	empty := fmt.Errorf("%w: the %s has no content besides its frontmatter", ErrEmptyBody, doc)
	if !opens && body == "" {
		return "", empty
	}
	if !opens {
		return "---\ncerne_id: " + id + "\n---\n\n" + body + "\n", nil
	}
	if !closed && fresh {
		return "", frontmatterRefusal("the body's '---' block never closes: close it with a '---' line, or drop it")
	}
	if !closed {
		return "", frontmatterRefusal(fmt.Sprintf("the body's '---' block never closes: close it with a '---' line, or start from 'cerne show %s --doc %s'", id, doc))
	}
	i, err := ownBlock(inner, id, doc, fresh)
	if err != nil {
		return "", err
	}
	kept := []string{}
	for j, l := range inner {
		if k, _, _ := strings.Cut(l, ":"); j == i {
			kept = append(kept, "cerne_id: "+id)
		} else if k != draftBaseKey && !slices.Contains(okfProjectionKeys, k) {
			kept = append(kept, l)
		}
	}
	// A block right after it is a second frontmatter (a spec doubled before
	// F-0328, a re-fed file): never stored — ours again is dropped, anything else
	// refused. A '---' that opens no block there is a rule, and stays (C1).
	for {
		rest = dropBlank(rest)
		next, after, opens, closed := doccheck.LeadingBlock(rest)
		if !opens || !closed {
			break
		}
		if _, err := ownBlock(next, id, doc, fresh); err != nil {
			return "", err
		}
		rest = after
	}
	if len(rest) == 0 {
		return "", empty
	}
	return "---\n" + strings.Join(kept, "\n") + "\n---\n\n" + strings.Join(rest, "\n") + "\n", nil
}

// okfProjectionKeys are the keys an OKF pull adds to a document's frontmatter
// (type, state, timestamp…): stampedDoc drops them, so a projection fed back —
// a state that goes stale on the next transition — never reaches the backend.
var okfProjectionKeys = materialize.OKFKeys()

// ownBlock returns the index of the cerne_id line of a block's inner lines,
// refusing the block when that id is not id or there is none (an empty value
// counts as none). fresh words the refusal for a feature not minted yet.
func ownBlock(inner []string, id, doc string, fresh bool) (int, error) {
	for i, l := range inner {
		k, v, _ := strings.Cut(l, ":")
		got := strings.Trim(strings.TrimSpace(v), `"'`)
		switch {
		case k != "cerne_id" || got == "":
			continue
		case got == id:
			return i, nil
		case fresh:
			return -1, frontmatterRefusal(fmt.Sprintf("the body carries cerne_id %s — a new feature's spec cannot carry another feature's frontmatter: drop the block", got))
		}
		return -1, frontmatterRefusal(fmt.Sprintf("the body's frontmatter names cerne_id %q, not %s — is it another feature's %s?", got, id, doc))
	}
	if fresh {
		return -1, frontmatterRefusal("the body opens a '---' block without cerne_id: drop it — cerne stamps a new feature's spec itself")
	}
	return -1, frontmatterRefusal(fmt.Sprintf("the body opens a '---' block without cerne_id: start from 'cerne show %s --doc %s' or drop the block", id, doc))
}

// loadCandidate loads a feature and asserts its spec is still open to the chat
// — candidate or approved (F-0318) — the precondition shared by the chat's
// refine turn (BuildRefineBlock) and its write (UpdateCandidateSpec).
func loadCandidate(repoDir, id string) (store.Feature, error) {
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return store.Feature{}, err
	}
	if f.State != domain.StateCandidate && f.State != domain.StateApproved {
		return store.Feature{}, fmt.Errorf("%w: %s is %s — %s", ErrNotCandidate, id, f.State, DocFixPhrase(id, "spec", f.State))
	}
	return f, nil
}

// writeSpecBody writes content/features/<id>/spec.md as stampedDoc's single
// cerne_id frontmatter followed by the provided body — the one write path of
// every whole-body spec: the one-shot spec of CreateFeatureWithSpec and the
// rewrite of UpdateCandidateSpec. A body stampedDoc refuses is returned before
// anything is written (fresh: a new feature's, see stampedDoc); changed is false when spec.md already holds exactly
// that content, and then nothing is written.
func writeSpecBody(repoDir, id, body string, fresh bool) (changed bool, err error) {
	content, err := stampedDoc(id, "spec", body, fresh)
	if err != nil {
		return false, err
	}
	path := FeatureDocPath(repoDir, id, "spec.md")
	if cur, err := os.ReadFile(path); err == nil && string(cur) == content {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(path, []byte(content), 0o644)
}

// writeSpecStub creates content/features/<id>/spec.md scaffolded from the
// canonical spec template (spectmpl): the section skeleton with inline
// guidance. The approve gate (doccheck) treats that scaffold as "spec still
// pending" until the author fills a section.
func writeSpecStub(repoDir, id, title string, light bool) error {
	path := FeatureDocPath(repoDir, id, "spec.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	stub := spectmpl.StubIn(store.DocsLanguage(repoDir), title)
	if light {
		stub = spectmpl.WithoutGauntlet(stub)
	}
	content := "---\ncerne_id: " + id + "\n---\n\n" + stub
	return os.WriteFile(path, []byte(content), 0o644)
}

// writePlanStub creates content/features/<id>/plan.md scaffolded from the
// canonical plan template (plantmpl) — the execution counterpart of
// writeSpecStub. It runs when a feature is approved (the plan phase begins), so
// the author lands on a structured plan to fill rather than a blank file. It is
// a no-op when a real (non-stub) plan already exists, so it never clobbers work.
// The start gate (doccheck) treats the fresh scaffold as "plan still pending"
// until a section is filled.
func writePlanStub(repoDir, id, title string) error {
	path := FeatureDocPath(repoDir, id, "plan.md")
	data, err := os.ReadFile(path)
	if err == nil && doccheck.HasRealContent(data) {
		return nil // a real plan already exists — don't overwrite it
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	children, err := epicChildren(repoDir, id)
	if err != nil {
		return err
	}
	content := "---\ncerne_id: " + id + "\n---\n\n" + plantmpl.StubForEpicIn(store.DocsLanguage(repoDir), title, children)
	return os.WriteFile(path, []byte(content), 0o644)
}

// EpicPlanStub reports whether id's plan.md is still the unfilled scaffold —
// used by the cmd layer to decide whether to print the "fill the plan before
// approve" advisory (F-0235) after registering or reparenting a child. A
// missing plan.md counts as false: nothing was just scaffolded to advise about.
func EpicPlanStub(repoDir, id string) bool {
	data, err := os.ReadFile(FeatureDocPath(repoDir, id, "plan.md"))
	if err != nil {
		return false
	}
	return !doccheck.HasRealContent(data)
}

// epicChildren returns id's children (if any) as plantmpl.EpicChild, in the
// same order store.ChildrenByParent sorts them (by ID) — the roster the plan
// scaffold's execution map is built from.
func epicChildren(repoDir, id string) ([]plantmpl.EpicChild, error) {
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, err
	}
	kids := store.ChildrenByParent(feats)[id]
	out := make([]plantmpl.EpicChild, len(kids))
	for i, k := range kids {
		out[i] = plantmpl.EpicChild{ID: k.ID, Title: k.Title}
	}
	return out, nil
}

// writeResultStub creates content/features/<id>/result.md scaffolded from the
// canonical result template (restmpl). It runs when a feature starts development
// (the phase where the result is authored), so the author lands on a structured
// closeout to fill rather than a blank file — the counterpart of writePlanStub
// at approve. It is a no-op when a real result already exists, so it never
// clobbers work. The complete gate (doccheck) treats the fresh scaffold as
// "result still pending" until a section is filled.
func writeResultStub(repoDir, id, title string) error {
	path := FeatureDocPath(repoDir, id, "result.md")
	data, err := os.ReadFile(path)
	if err == nil && doccheck.HasRealContent(data) {
		return nil // a real result already exists — don't overwrite it
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	l := store.DocsLanguage(repoDir)
	content := "---\ncerne_id: " + id + "\n---\n\n" + restmpl.StubIn(l, title)
	if spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md")); err == nil && isTask(id) {
		if bar, err := doccheck.SpecBar(spec); err == nil {
			content += restmpl.TaskBarNote(l, bar) // the record a task owes follows its spec (T-0007)
		}
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

// writeEpicResultStub is writeResultStub's epic-closure counterpart (F-0214):
// it scaffolds the same result template, prefixed with the children roster as
// raw material for the author. The roster lives inside an HTML comment, so
// doccheck still reads the file as scaffold (a roster is not a filled-in
// result) — the complete gate stays closed until a real section is written.
// No-op when a real result already exists, same protection as writeResultStub.
func writeEpicResultStub(repoDir, id, title string, children []store.Feature) error {
	path := FeatureDocPath(repoDir, id, "result.md")
	data, err := os.ReadFile(path)
	if err == nil && doccheck.HasRealContent(data) {
		return nil // a real result already exists — don't overwrite it
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var roster strings.Builder
	roster.WriteString("<!-- ROSTER DAS FILHAS (matéria-prima para a seção Resultado; apague ao preencher):\n")
	for _, c := range children {
		roster.WriteString(fmt.Sprintf("- %s: %s%s — result: content/features/%s/result.md\n", c.ID, c.Title, childBarOutcome(repoDir, c.ID), c.ID))
	}
	roster.WriteString("-->\n\n")
	content := "---\ncerne_id: " + id + "\n---\n\n" + roster.String() + restmpl.StubIn(store.DocsLanguage(repoDir), title)
	return os.WriteFile(path, []byte(content), 0o644)
}

// ErrInvalidOrigin refuses an origin that is not "human" or "agent" (B-0085).
var ErrInvalidOrigin = errors.New("origin must be human or agent")

// ErrOriginChoiceRequired refuses a CLI card creation from an agent shell that
// says neither --on-behalf nor --origin agent (B-0086): the origin is chosen,
// never defaulted in silence.
var ErrOriginChoiceRequired = errors.New("an agent creating a card must say who asked")

// ErrOriginChoiceBoth refuses --on-behalf together with --origin agent (B-0086).
var ErrOriginChoiceBoth = errors.New("--on-behalf and --origin agent exclude each other")

// CheckOriginChoice is the B-0086 refusal the four `new` commands (feature,
// bug, epic, task) call before writing: an agent shell must pass a non-blank
// --on-behalf (the human asked) or --origin agent (its own idea), never both.
// It lives apart from the create functions on purpose: demo, import and the
// server create cards with neither flag. Fail-open like resolveOrigin.
func CheckOriginChoice(onBehalf, originFlag string, chat bool) error {
	quoted := strings.TrimSpace(onBehalf) != ""
	if originFlag != "" && originFlag != "agent" {
		return fmt.Errorf("%w: --origin takes only \"agent\" (a human's request takes --on-behalf)", ErrOriginChoiceRequired)
	}
	if quoted && originFlag == "agent" {
		return ErrOriginChoiceBoth
	}
	// The Backlog chat (both its channels) runs the CLI as an agent with a human
	// in the conversation: its card creation keeps its flagless form.
	if !quoted && originFlag == "" && isAgentActor(actorEnv()) && !chat {
		return fmt.Errorf("%w: pass --on-behalf \"<the human's literal words>\" when a human asked for this card, or --origin agent when the idea is yours", ErrOriginChoiceRequired)
	}
	return nil
}

// ErrOriginFlagConflict refuses `feature set --origin` combined with another
// change flag, or --on-behalf without --origin (B-0085 review): the correction
// is its own act and would silently drop the rest.
var ErrOriginFlagConflict = errors.New("--origin stands alone: it cannot be combined with --owner, --priority or --fixes, and --on-behalf belongs to --origin")

// SetFeatureOrigin is the human's correction of a card's origin (B-0085).
// Any state is accepted; an agent actor is refused with ErrHumanGate (a human
// origin waives the bug approve gate), --origin human needs a non-blank quote.
// The correction is its own event; the creation event is never rewritten.
func SetFeatureOrigin(repoDir, projDir, id, origin, onBehalf string) (store.Feature, error) {
	if isAgentActor(actorEnv()) {
		return store.Feature{}, fmt.Errorf("%w: correcting a card's origin is a human act — ask a human to run it in their own terminal%s", ErrHumanGate, humanEscape)
	}
	if origin != "human" && origin != "agent" {
		return store.Feature{}, fmt.Errorf("%w: %q", ErrInvalidOrigin, origin)
	}
	quote := strings.TrimSpace(onBehalf)
	if (origin == "human" || onBehalf != "") && quote == "" {
		return store.Feature{}, ErrOnBehalfEmpty
	}
	var f store.Feature
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		f, err = store.LoadFeature(repoDir, id)
		if err != nil {
			return "", err
		}
		payload := map[string]string{"from": f.Origin, "to": origin}
		if quote != "" {
			payload["on_behalf"] = quote
		}
		f.Origin = origin // UpdatedAt stays: stale-ready and the accept queue read it as the implemented-at time
		if err := store.SaveFeature(repoDir, f); err != nil {
			return "", err
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, "feature.origin_corrected", payload, EventActor())); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: correct origin of %s to %s", id, origin), nil
	})
	if err != nil {
		return store.Feature{}, err
	}
	return f, nil
}

// AgentOrigin, passed where a create function takes the --on-behalf quote,
// records origin agent in any shell (an explicit --origin agent, B-0086). A
// quote is human text and never equals it.
const AgentOrigin = "\x00origin:agent"

// resolveOrigin is the one origin rule for every creation path (T-0005): an
// agent session without --on-behalf asked for it itself ("agent"); anything
// else — a human at the terminal, or an agent relaying a quoted human request —
// is "human". A blank quote is refused before any write. Fail-open like F-0131:
// the quote is auditable, not authenticated.
func resolveOrigin(onBehalf string) (origin, quote string, err error) {
	if onBehalf == AgentOrigin {
		return "agent", "", nil
	}
	quote = strings.TrimSpace(onBehalf)
	if onBehalf != "" && quote == "" {
		return "", "", ErrOnBehalfEmpty
	}
	if quote == "" && isAgentActor(actorEnv()) {
		return "agent", "", nil
	}
	return "human", quote, nil
}

// CreateLike is the one creation entry the CLI uses for F-/E-/T- (F-0514): the
// creation flow for F-/E-/T- (the fixes link, the task parent rule), plus
// the C- ids linked at birth — validated inside the creation's own mutation, so
// a bad id mints nothing.
func CreateLike(repoDir, projDir, prefix, title, module, parent, fixes string, facets, components, capabilities []string, specBody string, force bool, owner, priority, onBehalf string, links []string) (store.Feature, error) {
	if prefix == "T" && strings.TrimSpace(parent) == "" {
		return store.Feature{}, ErrParentRequired
	}
	return createFeatureCore(repoDir, projDir, prefix, title, module, parent, facets, components, specBody, force, owner, priority, strings.TrimSpace(fixes), DocAuthor{}, onBehalf, capabilities, links)
}
