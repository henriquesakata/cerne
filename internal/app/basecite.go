package app

import (
	"cmp"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// The documents of this project may cite ids of a linked base (F-0766). What
// is said of them comes from the copy this machine has: no lock, no network,
// no refresh.

// baseDoc is one document a linked base answers for, as its copy holds it.
type baseDoc struct {
	title, state string
	inForce      bool
	supersededBy string
}

// readBaseDocs reads, once, every document the copy at repoDir answers for
// (BaseKinds). Titles come from outside the project: one line each.
func readBaseDocs(repoDir string) (map[string]baseDoc, error) {
	docs := map[string]baseDoc{}
	add := func(id, title, state string, inForce bool, supersededBy string) {
		docs[id] = baseDoc{strings.Join(strings.Fields(title), " "), state, inForce, supersededBy}
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		add(n.ID, n.Title, string(n.State), n.State == domain.NoteActive, n.SupersededBy)
	}
	decisions, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return nil, err
	}
	for _, d := range decisions {
		add(d.ID, d.Title, string(d.State), d.State == domain.DecisionActive, d.SupersededBy)
	}
	runbooks, err := store.LoadAllRunbooks(repoDir)
	if err != nil {
		return nil, err
	}
	for _, r := range runbooks {
		add(r.ID, r.Title, string(r.State), r.State == domain.RunbookActive, r.SupersededBy)
	}
	references, err := store.LoadAllReferences(repoDir)
	if err != nil {
		return nil, err
	}
	for _, r := range references {
		add(r.ID, r.Title, string(r.State), r.State == domain.ReferenceCurrent, "")
	}
	researches, err := store.LoadAllResearch(repoDir)
	if err != nil {
		return nil, err
	}
	for _, q := range researches {
		add(q.ID, q.Title, "", true, "") // a research has no state
	}
	return docs, nil
}

// successorInForce follows the chain of successors from id to the first one in
// force; "" when the chain ends nowhere or loops.
func successorInForce(docs map[string]baseDoc, id string) string {
	seen := map[string]bool{id: true}
	for next := docs[id].supersededBy; next != "" && !seen[next]; next = docs[next].supersededBy {
		if docs[next].inForce {
			return next
		}
		seen[next] = true
	}
	return ""
}

// baseIDKinds are the id prefixes of BaseKinds.
var baseIDKinds = []string{"N-", "D-", "RB-", "R-", "Q-"}

// baseReader opens the bases on the first question and reads each copy once.
type baseReader struct {
	projDir string
	opened  bool
	bases   []Base
	refused string // why the list was not read
	docs    map[string]map[string]baseDoc
	failed  map[string]string
}

func (r *baseReader) look(name, id string) lint.BaseRef {
	if !r.opened {
		r.opened = true
		bases, notices := OpenBases(r.projDir)
		r.bases, r.docs, r.failed = bases, map[string]map[string]baseDoc{}, map[string]string{}
		if len(bases) == 0 {
			r.refused = strings.Join(notices, "; ")
		}
	}
	if r.refused != "" {
		return lint.BaseRef{Linked: true, Why: r.refused}
	}
	i := slices.IndexFunc(r.bases, func(b Base) bool { return b.Name == name })
	if i < 0 {
		return lint.BaseRef{}
	}
	b := r.bases[i]
	if b.RepoDir == "" {
		return lint.BaseRef{Linked: true, Why: cmp.Or(strings.TrimPrefix(b.Notice, "base "+name+" was not consulted: "), "it has no copy")}
	}
	docs, ok := r.docs[name]
	if !ok && r.failed[name] == "" {
		var err error
		if docs, err = readBaseDocs(b.RepoDir); err != nil {
			r.failed[name] = "its copy could not be read: " + strings.Join(strings.Fields(err.Error()), " ")
		} else {
			r.docs[name] = docs
		}
	}
	if why := r.failed[name]; why != "" {
		return lint.BaseRef{Linked: true, Why: why}
	}
	d, found := docs[id]
	if !found {
		// A card, a work or an idea of the base is not read, so nothing is said.
		knowledge := strings.Contains(id, ":") || slices.ContainsFunc(baseIDKinds, func(p string) bool { return strings.HasPrefix(id, p) })
		return lint.BaseRef{Linked: true, Skipped: !knowledge, CopiedAt: CopyDate(b.SyncedAt)}
	}
	ref := lint.BaseRef{Linked: true, Found: true, InForce: d.inForce, Title: d.title, State: d.state, CopiedAt: CopyDate(b.SyncedAt)}
	if s := successorInForce(docs, id); !d.inForce && s != "" {
		ref.Successor, ref.SuccessorTitle = name+":"+s, docs[s].title
	}
	return ref
}

// CitedBaseDoc is what a screen says of one id of a linked base.
type CitedBaseDoc struct {
	Title   string `json:"title"`
	State   string `json:"state,omitempty"`
	InForce bool   `json:"in_force"`
}

// CitedBaseDocs is, for each id of a linked base that texts cite and the copy
// on this machine holds, its title and state, by "base:ID". Any other id is
// absent: the screen then shows it as written.
func CitedBaseDocs(projDir string, texts ...string) map[string]CitedBaseDoc {
	r := baseReader{projDir: projDir}
	out := map[string]CitedBaseDoc{}
	for _, c := range domain.BaseCitations(strings.Join(texts, "\n")) {
		if ref := r.look(c.Base, c.ID); ref.Found {
			out[c.Base+":"+c.ID] = CitedBaseDoc{ref.Title, ref.State, ref.InForce}
		}
	}
	return out
}
