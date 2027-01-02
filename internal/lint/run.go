package lint

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/mdlink"
	"github.com/henriquesakata/cerne/internal/store"
)

// entities is what the judgements of every call read: state, never documents.
type entities struct {
	features  []store.Feature
	decisions []store.Decision
	runbooks  []store.Runbook
	notes     []store.Note
	works     []store.Work
	pendings  []store.Pending
	caveats   []store.Caveat
}

func loadEntities(repoDir string) (e entities, err error) {
	if e.features, err = store.LoadAllFeatures(repoDir); err != nil {
		return e, err
	}
	if e.decisions, err = store.LoadAllDecisions(repoDir); err != nil {
		return e, err
	}
	if e.runbooks, err = store.LoadAllRunbooks(repoDir); err != nil {
		return e, err
	}
	if e.notes, err = store.LoadAllNotes(repoDir); err != nil {
		return e, err
	}
	if e.works, err = store.LoadAllWorks(repoDir); err != nil {
		return e, err
	}
	if e.pendings, err = store.LoadAllPendings(repoDir); err != nil {
		return e, err
	}
	e.caveats, err = store.LoadAllCaveats(repoDir)
	return e, err
}

// textResult is what the rules read from the backend's files: nothing in it
// depends on the day, so a Reuse keeps it for an unchanged backend (F-0777).
type textResult struct {
	Findings  []Finding           // appended before what the day decides
	Tail      []Finding           // and after it: Sort is not stable, so the order counts
	Changed   []Finding           // review-due: content changed after its review
	Specced   map[string]bool     // candidates with a written spec
	InForce   map[string]bool     // decisions a live or delivered entity cites
	Abandoned map[string][]string // decision → the abandoned features citing it
	Looks     []lookedUp          // what linked bases answered
	Probed    []string            // documents with a link git cannot vouch for
	Answers   string              // digest of what the filesystem said of their links
	Docs      int                 // documents the pass read through the Reuse
}

// RunBases is RunConfig plus the rules on the ids of linked bases (F-0766),
// read from the text the pass already holds. A nil look skips them. pass, when
// not nil, takes what did not change from what an earlier call kept (F-0777).
func RunBases(repoDir string, staleReadyDays, staleWorkHours, staleDecisionDays int, look func(base, id string) BaseRef, pass *Pass, ignore ...string) ([]Finding, error) {
	e, err := loadEntities(repoDir)
	if err != nil {
		return nil, err
	}
	text, err := pass.text(repoDir, look, ignore, func(dir string, look func(base, id string) BaseRef) (textResult, error) {
		return textFindings(dir, e, look, pass, ignore)
	})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	findings := slices.Concat(text.Findings,
		staleCandidateFindings(e.features, text.Specced, now),
		staleDecisionFindings(e.decisions, text.InForce, text.Abandoned, staleDecisionDays, now),
		reviewDueFindings(e.decisions, e.notes, e.runbooks, text.Changed, staleDecisionDays, now),
		directionFindings(e.decisions),
		staleReadyFindings(e.features, staleReadyDays, now),
		staleWorkFindings(e.works, staleWorkHours, now),
		stalePendingFindings(e.pendings, now),
		overdueCaveatFindings(e.caveats, now),
		text.Tail)
	Sort(findings)
	return findings, nil
}

// corpus is the entities only the textual rules read.
type corpus struct {
	entities
	repoDir      string
	references   []store.Reference
	historicals  []store.Historical
	ideas        []store.Idea
	capabilities []store.Capability
	events       []domain.Event
}

func loadCorpus(repoDir string, e entities) (c corpus, err error) {
	c = corpus{entities: e, repoDir: repoDir}
	if c.references, err = store.LoadAllReferences(repoDir); err != nil {
		return c, err
	}
	if c.historicals, err = store.LoadAllHistoricals(repoDir); err != nil {
		return c, err
	}
	// Ideas (F-0312) are loaded only to resolve [[I-NNNN]] wiki-links: raw
	// material feeds no rule — a deliberate exclusion, not an omission.
	if c.ideas, err = store.LoadAllIdeas(repoDir); err != nil {
		return c, err
	}
	if c.capabilities, err = store.LoadAllCapabilities(repoDir); err != nil {
		return c, err
	}
	c.events, err = store.ReadEvents(repoDir)
	return c, err
}

// textFindings runs every rule that reads the backend's files.
func textFindings(repoDir string, e entities, look func(base, id string) BaseRef, pass *Pass, ignore []string) (t textResult, err error) {
	c, err := loadCorpus(repoDir, e)
	if err != nil {
		return t, err
	}
	if t.Findings, err = gather(
		func() ([]Finding, error) { return docFindings(c, look, pass, ignore, &t.Probed) },
		func() ([]Finding, error) { return structureFindings(c, pass) },
	); err != nil {
		return t, err
	}
	if t.Tail, err = gather(
		func() ([]Finding, error) { return healthFindings(c) },
		func() ([]Finding, error) { return historyFindings(c, pass) },
	); err != nil {
		return t, err
	}
	if t.Specced, err = speccedCandidates(pass, repoDir, c.features); err != nil {
		return t, err
	}
	if t.InForce, t.Abandoned, err = decisionCitations(pass, repoDir, c.features, c.decisions, c.notes, c.runbooks); err != nil {
		return t, err
	}
	t.Answers = linkAnswers(t.Probed, readIn(repoDir), existsIn(repoDir))
	t.Changed, err = reviewChangedFindings(pass, repoDir, c.decisions, c.notes, c.runbooks)
	return t, err
}

// gather is the findings of the rules, in the order given.
func gather(rules ...func() ([]Finding, error)) (out []Finding, err error) {
	for _, rule := range rules {
		found, err := rule()
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

// knownIDs is every id a wiki-link resolves to.
func knownIDs(c corpus) map[string]bool {
	ids := knownEntityIDs(c.features, c.decisions, c.references, c.runbooks, c.notes, c.historicals)
	for _, p := range c.pendings {
		ids[mdlink.CanonicalID(p.ID)] = true
	}
	for _, i := range c.ideas {
		ids[mdlink.CanonicalID(i.ID)] = true
	}
	// Every other kind the store holds (W-, C-, HO-, ...) resolves too, from the
	// same layout table EntityExists reads (B-0022).
	for _, id := range store.EntityIDs(c.repoDir) {
		ids[mdlink.CanonicalID(id)] = true
	}
	return ids
}

// docFindings is the rules over the text of the authored documents. The text
// rules (ref-to-superseded, broken-link) run only over authored docs — the
// generated wiki regenerates from source and is validated separately by
// wikiSourceFindings (F-0090).
func docFindings(c corpus, look func(base, id string) BaseRef, pass *Pass, ignore []string, probed *[]string) ([]Finding, error) {
	needles, err := buildNeedles(c.repoDir, c.features, c.decisions, c.references, c.runbooks, c.notes, c.historicals)
	if err != nil {
		return nil, err
	}
	docs, err := scannedDocs(c.repoDir, c.features, c.decisions, c.references, c.runbooks, c.notes)
	if err != nil {
		return nil, err
	}
	ids := knownIDs(c)
	var fileNames map[string][]string
	names := func() map[string][]string {
		if fileNames == nil {
			fileNames = backendFileNames(c.repoDir)
		}
		return fileNames
	}
	glossary := glossaryTerms(c.notes)
	notChecked := map[string]bool{}
	var findings []Finding
	for _, d := range docs {
		data, err := os.ReadFile(filepath.Join(c.repoDir, filepath.FromSlash(d.rel)))
		if err != nil {
			return nil, err
		}
		text := string(data)
		findings = append(findings, pass.refs(d, text, needles)...)
		findings = append(findings, forbidFindings(d, text, glossary)...)
		unvouched := false
		findings = append(findings, linkFindings(d, text, targetExists(c.repoDir, &unvouched), names)...)
		if unvouched {
			*probed = append(*probed, d.rel)
		}
		findings = append(findings, wikiLinkFindings(d, text, ids)...)
		findings = append(findings, clarificationFindings(d, text)...)
		if look != nil {
			findings = append(findings, docBaseRefs(d, text, look, notChecked)...)
		}
		// unregistered-source is provenance of a decision — scoped to decisions and
		// feature spec/plan/result only (F-0107), never runbooks/references/notes/errata.
		if inUnregisteredSourceScope(d.rel) {
			findings = append(findings, unregisteredSourceFindings(d, text, c.references, ignore)...)
		}
	}
	research, err := researchFindings(c.repoDir, ids)
	if err != nil {
		return nil, err
	}
	findings = append(findings, research...)
	accepted, err := acceptedLinkFindings(c.repoDir, docs, needles, findings)
	return append(findings, accepted...), err
}

// targetExists is the broken-link rule's question to the filesystem. unvouched
// is set by an answer no state of the backend settles: nothing there, a folder,
// a path outside.
func targetExists(repoDir string, unvouched *bool) func(rel string) bool {
	return func(rel string) bool {
		info, err := os.Stat(filepath.Join(repoDir, filepath.FromSlash(rel)))
		if err != nil || info.IsDir() || !filepath.IsLocal(filepath.FromSlash(rel)) {
			*unvouched = true
		}
		return err == nil
	}
}

// linkTarget is where the link target of the document at docRel points,
// relative to the root of the files linted.
func linkTarget(docRel, target string) string {
	clean, _, _ := strings.Cut(target, "#")
	return path.Join(path.Dir(docRel), filepath.ToSlash(clean))
}

// linkAnswers is the identity of what the filesystem says of every link of docs,
// with no text of theirs (F-0777 crit. 8); "" when one cannot be read.
func linkAnswers(docs []string, read func(rel string) ([]byte, error), exists func(rel string) bool) string {
	h := sha256.New()
	for _, rel := range docs {
		data, err := read(rel)
		if err != nil {
			return ""
		}
		for _, r := range mdlink.Refs(string(data), false) {
			target := linkTarget(rel, r.Target)
			fmt.Fprintf(h, "%q %q %t\n", rel, target, exists(target))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func readIn(repoDir string) func(rel string) ([]byte, error) {
	return func(rel string) ([]byte, error) {
		return os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(rel)))
	}
}

func existsIn(repoDir string) func(rel string) bool {
	return func(rel string) bool {
		_, err := os.Stat(filepath.Join(repoDir, filepath.FromSlash(rel)))
		return err == nil
	}
}

// researchFindings checks a research body for broken links only: it has no
// lifecycle, so the aging rules and the provenance rule have nothing to say.
func researchFindings(repoDir string, ids map[string]bool) ([]Finding, error) {
	researches, err := store.LoadAllResearch(repoDir)
	if err != nil {
		return nil, err
	}
	var findings []Finding
	for _, q := range researches {
		rel := "content/research/" + q.ID + ".md"
		data, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(rel)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		findings = append(findings, wikiLinkFindings(scannedDoc{entity: q.ID, rel: rel}, string(data), ids)...)
	}
	return findings, nil
}

// structureFindings is the rules over how the entities and their files fit.
func structureFindings(c corpus, pass *Pass) ([]Finding, error) {
	orphans, err := orphanFindings(c.repoDir, c.features, c.decisions, c.references, c.runbooks, c.notes)
	if err != nil {
		return nil, err
	}
	gates, err := gateFindings(pass, c.repoDir, c.features)
	if err != nil {
		return nil, err
	}
	wikiSources, err := wikiSourceFindings(pass, c.repoDir, c.features, c.decisions, c.references, c.runbooks, c.notes)
	if err != nil {
		return nil, err
	}
	instructions, err := instructionFindings(pass, c.repoDir, c.notes, c.references)
	if err != nil {
		return nil, err
	}
	unplanned, err := epicUnplannedFindings(pass, c.repoDir, c.features)
	if err != nil {
		return nil, err
	}
	return slices.Concat(orphans, gates, wikiSources, parentFindings(c.features),
		referenceGoneFindings(c.references), instructions, unplanned), nil
}

// healthFindings is the rules over documents still being worked on and tags.
func healthFindings(c corpus) ([]Finding, error) {
	incomplete, err := incompleteDocFindings(c.repoDir, c.features, c.decisions, c.runbooks)
	if err != nil {
		return nil, err
	}
	preconditions, err := preconditionFindings(c.repoDir, c.runbooks)
	if err != nil {
		return nil, err
	}
	stalled, err := RunStalledFindings(c.repoDir, c.works)
	if err != nil {
		return nil, err
	}
	proposals, _ := store.LoadDreamProposals(c.repoDir) // unread: no note waits for a person
	return slices.Concat(incomplete, preconditions, stalled,
		untaggedLiveFindings(c.features, c.decisions, c.references, c.notes, c.runbooks),
		componentTagFindings(componentUses(c.features, c.notes, c.decisions, c.references, c.runbooks, c.pendings), c.notes),
		noteReachFindings(c.notes, proposals, c.events), capabilityOrphanFindings(c.features, c.capabilities)), nil
}

// historyFindings is the rules that read the event log or settled documents.
func historyFindings(c corpus, pass *Pass) ([]Finding, error) {
	specBar, err := specBarFindings(pass, c.repoDir, c.features)
	if err != nil {
		return nil, err
	}
	amendments, err := appendedAmendmentFindings(pass, c.repoDir, c.features)
	if err != nil {
		return nil, err
	}
	statusLines, err := statusInBodyFindings(pass, c.repoDir, c.features)
	if err != nil {
		return nil, err
	}
	return slices.Concat(
		staleNoteFindings(pass, c.repoDir, c.features, c.decisions, c.notes, c.events),
		specChangedFindings(pass, c.repoDir, c.features),
		planOlderThanSpecFindings(pass, c.repoDir, c.features, c.events),
		resultEvidenceFindings(pass, c.repoDir, c.features, c.events),
		resultGauntletFindings(pass, c.repoDir, c.features, c.events),
		errataPendingFindings(pass, c.repoDir, c.runbooks),
		duplicateLiveFindings(c.notes, c.decisions, c.references, c.events),
		workOutlivedFeatureFindings(c.works, c.features, c.events),
		specBar, amendments, statusLines), nil
}
