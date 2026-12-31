package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/mdlink"
	"github.com/henriquesakata/cerne/internal/store"
)

// The task package (E-0005): what a feature, epic, task or bug needs to start,
// within a budget — its stage document whole, its epic, and its neighbourhood
// in six rings, each item an id, a title and a one-line gist (the list order
// is f, a, e, b, c, d; the budget cuts from its end, and never (f)):
//
//	(a) what its documents and its epic's cite by [[id]], or what informs them
//	    (a note, a decision or a reference) — the notes and decisions in force
//	    with their body, since the author linked them (T-0018);
//	(b) active notes whose edit: trigger, or whose cited file, matches a path
//	    its spec or plan cites;
//	(c) active notes sharing a component with it, the least used one first —
//	    not the ones only for their subject (F-0748) nor the ones an edit or a
//	    command brings, unless they helped a delivered card there (F-0799):
//	    those are counted on demand;
//	(d) up to five active notes: the ones that served the delivered cards most
//	    like it (F-0800), then the ones the search index ranks for its title and
//	    the first paragraph of its problem;
//	(e) the active glossary notes whose term or forbidden word its title, spec
//	    or plan uses as a whole word (F-0550) — no body; not in TaskIndex;
//	(f) up to alwaysMax active notes that hold in every card (F-0748).
//
// It reads the bodies of the task, its epic and those ring (a) notes and
// decisions only: the rest is entity metadata and the search index, opened
// read-only and never built (criterion 16). No model, no network. TaskIndex,
// what the binding points print, is the notes of rings (f) and (a) to (c), no
// body, with the ones that wait for their moment marked.

// DefaultContextBudget is the package's ceiling in estimated tokens.
const DefaultContextBudget = 8000

// contentRing caps ring (d).
const contentRing = 5

// alwaysMax caps ring (f).
const alwaysMax = 10

// ErrNotATask refuses a package for an id outside the feature family.
var ErrNotATask = errors.New("a task package is for a feature, epic, task or bug")

// docSlots are a feature's document slots, in reading order.
var docSlots = []string{"spec", "plan", "result"}

// ContextItem is one neighbour of the package. Why is what brought a ring (b)
// or (c) item in: the trigger or the cited path, the shared component.
// Sources are the current references informing a note. Body is the content
// of a note or decision in force the author linked (ring a) with its errata, ""
// for the rest.
type ContextItem struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Title      string   `json:"title"`
	State      string   `json:"state"`
	Gist       string   `json:"gist,omitempty"`
	Unreviewed bool     `json:"unreviewed,omitempty"` // F-0622
	Ring       string   `json:"ring"`
	Why        string   `json:"why,omitempty"`
	Sources    []string `json:"sources,omitempty"`
	Body       string   `json:"body,omitempty"`
	// Unreadable: a linked body the package could not read (critic L5).
	Unreadable bool `json:"unreadable,omitempty"`

	moment bool // a ring (c) note with an edit: or bash: condition (PackCut.Waits)
}

// LeftOut is a note the package does not list because a `noise` answer rejects
// it (F-0743) or the answers of two cards do (F-0815).
type LeftOut struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Why   string `json:"why"`
}

// UnreviewedMark ends the line of a note an agent wrote that no person kept (F-0622).
const UnreviewedMark = " (not reviewed)"

// ContextRef names the epic of the package.
type ContextRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// ContextDoc is the task's document of its stage, whole.
type ContextDoc struct {
	Name string `json:"name"`
	Body string `json:"body"`
}

// OnDemand counts what shares a component with the task and stays out of the
// package, with the command that lists it ("" when the count is zero).
type OnDemand struct {
	What    string `json:"what"`
	Count   int    `json:"count"`
	Listed  int    `json:"listed,omitempty"`
	Command string `json:"command,omitempty"`
}

// TaskPack is the package of one task. Omitted, set when the budget cut,
// counts per ring the items it left out; Compact means it also cut the items
// left to id and title.
type TaskPack struct {
	ID       string      `json:"id"`
	Title    string      `json:"title"`
	State    string      `json:"state"`
	Epic     *ContextRef `json:"epic,omitempty"`
	EpicPlan string      `json:"epic_plan,omitempty"` // the command that reads the epic's plan, when the task has none
	Doc      ContextDoc  `json:"doc"`
	// Plan is the whole plan of a card in development, after the spec (F-0803).
	Plan       string         `json:"plan,omitempty"`
	Errata     string         `json:"errata,omitempty"`     // the task's own, which corrects Doc: never cut either (B-0167)
	OtherDocs  []OtherDoc     `json:"other_docs,omitempty"` // the documents past Doc, named and sized, never their body (F-0564)
	Items      []ContextItem  `json:"items"`
	Components []string       `json:"components"`
	OnDemand   []OnDemand     `json:"on_demand"`
	Budget     int            `json:"budget"`
	Compact    bool           `json:"compact"`
	Omitted    map[string]int `json:"omitted,omitempty"`
	// OmittedBodies counts the ring (a) bodies the budget left out.
	OmittedBodies int `json:"omitted_bodies,omitempty"`
	// LeftOut are the notes TaskContextCut left out of the neighbourhood.
	LeftOut []LeftOut `json:"left_out,omitempty"`
	// AlwaysMore counts the notes of every card past the cap of ring (f).
	AlwaysMore int `json:"always_more,omitempty"`
	// Covered are the notes a check enforces, which the package lists only when
	// something links them (F-0754).
	Covered []string `json:"covered,omitempty"`
	// Precedents are up to three delivered cards like this one and what they went
	// through (F-0696). The budget never cuts them: it cuts the rings first.
	Precedents    []Precedent  `json:"precedents,omitempty"`
	Linked        []LinkedItem `json:"linked,omitempty"`
	LinkedOrder   []string     `json:"linked_order,omitempty"`
	LinkedNotices []string     `json:"linked_notices,omitempty"`
	LinkedLeftOut []string     `json:"linked_left_out,omitempty"`

	demand  onDemandSet // what OnDemand counts, recounted at each cut
	leftWhy string      // whom the notes of LeftOut did not serve, all together
	// Waiting counts the notes a file or a component would bring whose subject
	// the card does not deal with (F-0816).
	Waiting int `json:"waiting,omitempty"`
	// Hold is the line of the card's wait mark (F-0811).
	Hold string `json:"hold,omitempty"`
}

// TaskContext assembles the package of id within budget tokens (<= 0: the
// default).
func TaskContext(repoDir, id string, budget int) (TaskPack, error) {
	return taskContext(repoDir, id, budget, true, PackCut{})
}

// TaskContextCut is TaskContext with what the delivery log and the answers say
// (F-0743).
func TaskContextCut(repoDir, id string, budget int, cut PackCut) (TaskPack, error) {
	return taskContext(repoDir, id, budget, true, cut)
}

// taskContext is TaskContext, ring (d) only with content: the benchmark of
// criterion 15 times the package with and without it.
func taskContext(repoDir, id string, budget int, content bool, cut PackCut) (TaskPack, error) {
	if budget <= 0 {
		budget = DefaultContextBudget
	}
	t, err := loadTask(repoDir, id)
	if err != nil {
		return TaskPack{}, err
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return TaskPack{}, err
	}
	refs, err := store.LoadAllReferences(repoDir)
	if err != nil {
		return TaskPack{}, err
	}
	decs, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return TaskPack{}, err
	}
	items, left := t.neighbourhood(repoDir, notes, refs, decs, true, content, cut)
	p := TaskPack{ID: t.f.ID, Title: t.f.Title, State: string(t.f.State), Items: items,
		Components: t.f.Components, Budget: budget, Hold: MarkLine(t.f)}
	p.leaveOut(left, cut)
	p.Covered = slices.Sorted(maps.Keys(cut.Covered))
	for _, n := range notes {
		if holdsAlways(n) && !cut.Covered[n.ID] && !slices.ContainsFunc(items, func(it ContextItem) bool { return it.ID == n.ID }) {
			p.AlwaysMore++
		}
	}
	for i, it := range p.Items { // ring (a) holds only what is in force
		if it.Ring == "a" && (it.Kind == "note" || it.Kind == "decision") {
			body, err := linkedBody(repoDir, it.Kind, it.ID)
			p.Items[i].Body, p.Items[i].Unreadable = body, err != nil
		}
	}
	if p.Components == nil {
		p.Components = []string{}
	}
	if t.epic != nil {
		p.Epic = &ContextRef{ID: t.epic.ID, Title: t.epic.Title}
		if _, own := t.docs["plan"]; !own && t.epicDocs["plan"] != "" {
			p.EpicPlan = "cerne show " + t.epic.ID + " --doc plan" // the task's how is the epic's plan
		}
	}
	p.setStageDocs(t.f.State, t.docs)
	errata, err := store.LoadErrata(repoDir, t.f.ID)
	if err != nil {
		return TaskPack{}, err
	}
	p.Errata = withoutFrontmatter(errata)
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return TaskPack{}, err
	}
	if p.demand, err = onDemand(repoDir, t.f.Components, notes, refs, decs, feats); err != nil {
		return TaskPack{}, err
	}
	p.OnDemand = p.demand.counts(p.Items)
	p.Precedents = precedentsOf(repoDir, t)
	p.fit(budget)
	p.addLinked(cut, budget)
	return p, nil
}

// TaskIndex is what a binding point prints (criterion 9): the notes of rings
// (a) to (c), in ring order, without the covered ones nothing links. The ones
// that wait for their moment are in it: the caller, which reads the history,
// drops them by PackCut.Waits (F-0799). It loads no feature but the task and
// its epic.
func TaskIndex(repoDir, id string, covered map[string]bool) ([]ContextItem, error) {
	t, err := loadTask(repoDir, id)
	if err != nil {
		return nil, err
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, err
	}
	items, _ := t.neighbourhood(repoDir, notes, nil, nil, false, false, PackCut{Covered: covered, All: true})
	return items, nil
}

// StageDocs are the documents of a feature's stage (F-0338) among the real ones
// in present: in development the spec and then the plan, so a short plan hides
// no criterion (F-0803); else the most advanced up to the state's — the result
// once implemented or done, the spec otherwise. nil for none.
func StageDocs(state domain.FeatureState, present []string) []string {
	if state == domain.StateInDevelopment {
		return slices.DeleteFunc(slices.Clone(docSlots[:2]), func(n string) bool { return !slices.Contains(present, n) })
	}
	upTo := 0
	if state == domain.StateImplemented || state == domain.StateDone {
		upTo = 2
	}
	for i := upTo; i >= 0; i-- {
		if slices.Contains(present, docSlots[i]) {
			return []string{docSlots[i]}
		}
	}
	return nil
}

// setStageDocs puts the documents of the task's stage in p, and names the others.
func (p *TaskPack) setStageDocs(state domain.FeatureState, docs map[string]string) {
	names := StageDocs(state, slices.Collect(maps.Keys(docs)))
	if len(names) > 0 {
		p.Doc = ContextDoc{Name: names[0], Body: docs[names[0]]}
	}
	if len(names) > 1 {
		p.Plan = docs[names[1]]
	}
	p.OtherDocs = OtherDocs(names, docs)
}

// OtherDoc is a feature document other than the one of its stage, by size.
type OtherDoc struct {
	Name  string `json:"name"`
	Lines int    `json:"lines"`
}

// OtherDocs lists the real documents in docs other than those of the stage, in
// reading order; nil for none.
func OtherDocs(stage []string, docs map[string]string) []OtherDoc {
	var out []OtherDoc
	for _, name := range docSlots {
		if body, ok := docs[name]; ok && !slices.Contains(stage, name) {
			out = append(out, OtherDoc{name, strings.Count(body, "\n") + 1})
		}
	}
	return out
}

// OtherDocsLine is the line cerne show and cerne context print after a
// feature's stage document (F-0338, F-0564); "" when there is no other.
func OtherDocsLine(id string, others []OtherDoc) string {
	if len(others) == 0 {
		return ""
	}
	names := make([]string, len(others))
	for i, d := range others {
		names[i] = fmt.Sprintf("%s (%d lines)", d.Name, d.Lines)
	}
	return "other documents: " + strings.Join(names, " · ") + " — cerne show " + id + " --doc <doc> | --all"
}

// task is the feature a package is for, with its epic and the real documents
// of both: the only bodies a package reads.
type task struct {
	f        store.Feature
	docs     map[string]string
	epic     *store.Feature
	epicDocs map[string]string
}

func loadTask(repoDir, id string) (task, error) {
	id = domain.CanonicalID(id)
	if !domain.IsFeatureID(id) {
		return task{}, fmt.Errorf("%s: %w", id, ErrNotATask)
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return task{}, err
	}
	t := task{f: f, docs: realDocs(repoDir, id)}
	if f.Parent != "" {
		if e, err := store.LoadFeature(repoDir, f.Parent); err == nil {
			t.epic, t.epicDocs = &e, realDocs(repoDir, e.ID)
		}
	}
	return t, nil
}

// realDocs reads a feature's documents with real content, by slot.
func realDocs(repoDir, id string) map[string]string {
	out := map[string]string{}
	for _, name := range docSlots {
		data, err := os.ReadFile(FeatureDocPath(repoDir, id, name+".md"))
		if err == nil && doccheck.HasRealContent(data) {
			out[name] = strings.TrimRight(string(data), "\n")
		}
	}
	return out
}

// linkedBody is the content of a linked note or decision without its
// frontmatter and its title heading, which the item line already carries, and
// its errata after it (B-0167); "" for a stub with none, an error for a file it
// cannot read.
func linkedBody(repoDir, kind, id string) (string, error) {
	data, err := os.ReadFile(filepath.Join(repoDir, "content", kind+"s", id+".md"))
	if err != nil {
		return "", err
	}
	errata, err := store.LoadErrata(repoDir, id)
	if err != nil {
		return "", err
	}
	body := ""
	if doccheck.HasRealContent(data) {
		body = withoutFrontmatter(string(data))
		if strings.HasPrefix(body, "# ") {
			_, body, _ = strings.Cut(body, "\n")
		}
	}
	return strings.TrimSpace(strings.TrimSpace(body) + "\n\n" + withoutFrontmatter(errata)), nil
}

// neighbourhood lists rings (a) to (c), and (d) with content; without full only
// notes are listed and no other entity is loaded. cut leaves out of rings (b)
// and (c) what a `noise` answer rejects, and orders ring (c) (F-0743).
func (t task) neighbourhood(repoDir string, notes []store.Note, refs []store.Reference, decs []store.Decision, full, content bool, cut PackCut) (out []ContextItem, left []store.Note) {
	byID := make(map[string]store.Note, len(notes))
	for _, n := range notes {
		byID[n.ID] = n
	}
	sources := map[string][]string{}
	for _, r := range refs {
		if r.State != domain.ReferenceCurrent {
			continue
		}
		for _, to := range r.Informs {
			sources[to] = append(sources[to], r.ID)
		}
	}
	confirmed, _ := store.ConfirmedLinks(repoDir) // fail open: the package goes on without them
	seen := map[string]bool{t.f.ID: true}
	if t.epic != nil {
		seen[t.epic.ID] = true
	}
	add := func(id, ring, why string) {
		if seen[id] {
			return
		}
		it := ContextItem{ID: id, Ring: ring, Why: why}
		if n, ok := byID[id]; ok {
			if n.State != domain.NoteActive { // a superseded rule never reaches the agent as one in force
				return
			}
			if cut.Covered[id] && ring != "a" && ring != "e" {
				return
			}
			if (ring == "b" || ring == "c") && (cut.noise(id) || cut.OffSubject[id]) {
				seen[id] = true // not back through the search index
				left = append(left, n)
				return
			}
			it.Kind, it.Title, it.State, it.Gist, it.Sources = "note", n.Title, string(n.State), n.Gist, sources[id]
			it.Unreviewed, it.moment = NoteUnreviewed(repoDir, n), ring == "c" && holdsAtMoment(n)
		} else if !full {
			return
		} else if strings.HasPrefix(id, "Q-") { // F-0718: no state to be in force; id and title only
			q, err := store.LoadResearch(repoDir, id)
			if err != nil {
				return
			}
			it.Kind, it.Title = "research", q.Title
		} else if domain.IsFeatureID(id) {
			f, err := store.LoadFeature(repoDir, id)
			if err != nil || !featureLive(f.State) { // concluded work is in the code (criterion 19)
				return
			}
			it.Kind, it.Title, it.State = "feature", f.Title, string(f.State)
		} else {
			m, kind, err := store.LoadMeta(repoDir, id)
			if err != nil || !inForce(kind, m.State) {
				return
			}
			it.Kind, it.Title, it.State = kind, m.Title, m.State
		}
		seen[id] = true
		out = append(out, it)
	}

	// (a) the task's own links before its epic's.
	owners := []struct {
		id   string
		docs map[string]string
	}{{t.f.ID, t.docs}}
	if t.epic != nil {
		owners = append(owners, struct {
			id   string
			docs map[string]string
		}{t.epic.ID, t.epicDocs})
	}
	for _, o := range owners {
		for _, id := range linkedTo(repoDir, o.id, o.docs, full, notes, decs, refs, confirmed) {
			add(id, "a", "")
		}
	}

	// (f) the rules of every card (F-0748), before (a): the budget never cuts them.
	linked := len(out)
	for _, n := range notes {
		if holdsAlways(n) && len(out)-linked < alwaysMax {
			add(n.ID, "f", "")
		}
	}
	out = slices.Concat(out[linked:], out[:linked])

	// (e) the glossary terms the task uses (F-0550), right after (a): the budget
	// cuts from the end of the list, so they leave after (d), (c) and (b).
	if full {
		text := t.f.Title + "\n" + t.docs["spec"] + "\n" + t.docs["plan"]
		for _, n := range notes {
			if n.State == domain.NoteActive && slices.Contains(n.Components, domain.GlossaryComponent) &&
				slices.ContainsFunc(append([]string{n.Title}, n.Forbid...), func(w string) bool { return lint.WholeWord(w)(text) }) {
				add(n.ID, "e", "")
			}
		}
	}

	// (b) a trigger before a citation, the more specific first.
	dbPath := filepath.Join(filepath.Dir(repoDir), "index.db")
	for _, h := range pathHits(dbPath, notes, citedPaths(t.docs["spec"]+"\n"+t.docs["plan"])) {
		add(h.id, "b", h.why)
	}

	for _, h := range t.componentHits(notes, seen, cut) {
		add(h.id, "c", h.why)
	}

	if content {
		for _, h := range t.contentHits(dbPath, byID, seen, cut) {
			add(h.id, "d", h.why)
		}
	}
	if out == nil {
		out = []ContextItem{}
	}
	return out, left
}

// ringHit is a note a ring picked, why, and the score that orders it.
type ringHit struct {
	id, why string
	score   int
}

// componentHits is ring (c): the active notes not in seen that share a component
// with the task, the least used one first, counted over active notes. It marks
// as seen a note that waits for its moment and that a `noise` answer rejects:
// the search index does not bring it back either.
func (t task) componentHits(notes []store.Note, seen map[string]bool, cut PackCut) []ringHit {
	use := map[string]int{}
	for _, n := range notes {
		if n.State == domain.NoteActive {
			for _, c := range n.Components {
				use[c]++
			}
		}
	}
	var hits []ringHit
	for _, n := range notes {
		if n.State != domain.NoteActive || seen[n.ID] || waitsElsewhere(n) {
			continue
		}
		tag := ""
		for _, c := range n.Components {
			if slices.Contains(t.f.Components, c) && (tag == "" || use[c] < use[tag] || use[c] == use[tag] && c < tag) {
				tag = c
			}
		}
		switch {
		case tag == "":
		case !cut.All && holdsAtMoment(n) && !cut.helpedIn(n.ID, tag):
			if cut.noise(n.ID) {
				seen[n.ID] = true
			}
		default:
			hits = append(hits, ringHit{n.ID, tag, use[tag]})
		}
	}
	// What helped a delivered card in that component first, what was left
	// unread there or in the epic last (F-0743).
	group := func(h ringHit) int {
		if cut.helpedIn(h.id, h.why) {
			return 0
		}
		if _, rejected := cut.Cut[h.id]; rejected {
			return 2
		}
		return 1
	}
	slices.SortFunc(hits, func(a, b ringHit) int {
		return cmp.Or(group(a)-group(b), a.score-b.score, strings.Compare(a.why, b.why), strings.Compare(a.id, b.id))
	})
	return hits
}

// pathHits are the notes a trigger or a citation ties to paths, the more
// specific first. Only active notes are matched by trigger; a cited one is the
// caller's to filter.
func pathHits(dbPath string, notes []store.Note, paths []string) []ringHit {
	var hits []ringHit
	for _, n := range notes {
		if n.State != domain.NoteActive {
			continue
		}
		h := ringHit{id: n.ID}
		for _, trig := range n.When {
			for _, p := range paths {
				if s := domain.PathTriggerScore(trig, p); s+3 > h.score {
					h.score, h.why = s+3, trig
				}
			}
		}
		if h.score > 3 {
			hits = append(hits, h)
		}
	}
	for id, c := range notesCitingPaths(dbPath, paths) {
		if !slices.ContainsFunc(hits, func(h ringHit) bool { return h.id == id }) {
			hits = append(hits, ringHit{id, c.why, c.score})
		}
	}
	slices.SortFunc(hits, func(a, b ringHit) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.id, b.id)
	})
	return hits
}

// holdsAlways reports an active note of every card (F-0748).
func holdsAlways(n store.Note) bool {
	return n.State == domain.NoteActive && slices.Contains(n.When, domain.TriggerAlways)
}

// waitsElsewhere reports a note that a shared component never brings (F-0748):
// one only for its subject and one past the cap of ring (f).
func waitsElsewhere(n store.Note) bool {
	return slices.Contains(n.When, domain.TriggerSubject) || holdsAlways(n)
}

// holdsAtMoment reports a note that an edit or a command brings when it happens.
func holdsAtMoment(n store.Note) bool { return holdsOn(n, "edit:") || holdsOn(n, "bash:") }

// holdsOn reports a note with a condition of that kind.
func holdsOn(n store.Note, kind string) bool {
	return slices.ContainsFunc(n.When, func(w string) bool { return strings.HasPrefix(w, kind) })
}

// linkedTo lists what is linked to owner, in ring (a) order: what its documents
// cite, what informs it or an idea it carries, and the relations a person
// accepted. Without full only a cited note resolves and no research is read.
// An id may repeat.
func linkedTo(repoDir, owner string, docs map[string]string, full bool, notes []store.Note, decs []store.Decision, refs []store.Reference, confirmed map[string][]string) []string {
	var out []string
	for _, name := range docSlots {
		cited, _ := mdlink.WikiLinks(docs[name], func(target string) (string, bool) {
			id := mdlink.CanonicalID(target)
			return id, (full || strings.HasPrefix(id, "N-")) && store.EntityExists(repoDir, id)
		})
		out = append(out, cited...)
	}
	for _, n := range notes {
		if slices.Contains(n.Informs, owner) {
			out = append(out, n.ID)
		}
	}
	for _, d := range decs {
		if slices.Contains(d.Informs, owner) {
			out = append(out, d.ID)
		}
	}
	for _, r := range refs {
		if slices.Contains(r.Informs, owner) {
			out = append(out, r.ID)
		}
	}
	// F-0718: the research that informs owner, and the notes and research of
	// the ideas it carries. Each fails open (N-0021).
	targets := []string{owner}
	// Not IdeasCarriedBy, which the lifecycle moves depend on: a delivered
	// card resolves its idea, and what informs the idea still informs the card.
	ideas, _ := store.LoadReadableIdeas(repoDir)
	for _, i := range ideas {
		if i.PromotedTo != owner || i.State != domain.IdeaPromoted && i.State != domain.IdeaResolved {
			continue
		}
		for _, n := range notes {
			if slices.Contains(n.Informs, i.ID) {
				out = append(out, n.ID)
			}
		}
		targets = append(targets, i.ID)
	}
	if full {
		research, _ := store.LoadReadableResearch(repoDir)
		for _, q := range research {
			if slices.ContainsFunc(targets, func(id string) bool { return slices.Contains(q.Informs, id) }) {
				out = append(out, q.ID)
			}
		}
	}
	isNoteDecisionOrRef := func(id string) bool {
		return slices.ContainsFunc(notes, func(n store.Note) bool { return n.ID == id }) ||
			slices.ContainsFunc(decs, func(d store.Decision) bool { return d.ID == id }) ||
			slices.ContainsFunc(refs, func(r store.Reference) bool { return r.ID == id })
	}
	// F-0502: relations a person accepted from a link suggestion — what
	// the owner links out to, then the notes, decisions and references
	// that link in, like an informs.
	out = append(out, confirmed[owner]...)
	for _, from := range slices.Sorted(maps.Keys(confirmed)) {
		if slices.Contains(confirmed[from], owner) && isNoteDecisionOrRef(from) {
			out = append(out, from)
		}
	}
	return out
}

// citedPaths are the distinct files cited in code spans of text.
func citedPaths(text string) []string {
	var out []string
	for _, c := range doccheck.CitedPathLines(text) {
		if !slices.Contains(out, c.Path) {
			out = append(out, c.Path)
		}
	}
	return out
}

type pathCite struct {
	why   string
	score int
}

// notesCitingPaths is NotesForPath for every path in one index query: the
// active notes citing a path whole (3) or by a suffix with a directory (2).
// A missing or busy index cites nothing.
func notesCitingPaths(dbPath string, paths []string) map[string]pathCite {
	cands := map[string]int{}
	for _, p := range paths {
		parts := strings.Split(p, "/")
		cands[p] = 3
		for i := 1; i < len(parts)-1; i++ {
			if s := strings.Join(parts[i:], "/"); cands[s] < 2 {
				cands[s] = 2
			}
		}
	}
	if len(cands) == 0 {
		return nil
	}
	phrases := slices.Sorted(maps.Keys(cands)) // in order: the reason of a tie is the first, every run
	hits, err := index.PhraseNotes(context.Background(), dbPath, phrases)
	if err != nil {
		return nil
	}
	out := map[string]pathCite{}
	for _, h := range hits {
		for _, p := range phrases {
			if sc := cands[p]; sc > out[h.ID].score && (citesPath(h.Body, p) || citesPath(h.Title, p)) {
				out[h.ID] = pathCite{p, sc}
			}
		}
	}
	return out
}

// problemHeadRe opens the problem section, in either docs language.
var problemHeadRe = regexp.MustCompile(`(?im)^##\s+problem`)

// problemParagraph is the first paragraph of a spec's problem section.
func problemParagraph(spec string) string {
	loc := problemHeadRe.FindStringIndex(spec)
	if loc == nil {
		return ""
	}
	var para []string
	for _, line := range strings.Split(spec[loc[1]:], "\n")[1:] {
		line = strings.TrimSpace(line)
		switch {
		case line == "" && len(para) > 0, strings.HasPrefix(line, "#"):
			return strings.Join(para, " ")
		case line != "":
			para = append(para, line)
		}
	}
	return strings.Join(para, " ")
}

// shownIDs caps the ids an on-demand line lists itself.
const shownIDs = 10

// onDemandSet is what shares a component with the task and may stay on
// demand (criterion 19), by kind in close order — decisions, references and
// runbooks in force, rejected or superseded proposals, research, the notes a
// component does not bring (F-0748, F-0799) — with the components the list commands take.
type onDemandSet struct {
	comps string
	ids   [8][]string
}

// onDemandKinds name the kinds of an onDemandSet, in order.
var onDemandKinds = [8]string{"decisions", "references", "runbooks", "rejected or superseded proposals", "research",
	"notes only for who looks for their subject", "notes that come when their file is edited",
	"notes that come when their command runs"}

// onDemand gathers the onDemandSet of a task with components comps.
func onDemand(repoDir string, comps []string, notes []store.Note, refs []store.Reference, ds []store.Decision, feats []store.Feature) (onDemandSet, error) {
	set := onDemandSet{comps: strings.Join(comps, ",")}
	if len(comps) == 0 {
		return set, nil
	}
	shares := func(cs []string) bool {
		return slices.ContainsFunc(cs, func(c string) bool { return slices.Contains(comps, c) })
	}
	for _, d := range ds {
		if d.State == domain.DecisionActive && shares(d.Components) {
			set.ids[0] = append(set.ids[0], d.ID)
		}
	}
	for _, r := range refs {
		if r.State == domain.ReferenceCurrent && shares(r.Components) {
			set.ids[1] = append(set.ids[1], r.ID)
		}
	}
	runbooks, err := store.LoadAllRunbooks(repoDir)
	if err != nil {
		return set, err
	}
	for _, rb := range runbooks {
		if rb.State == domain.RunbookActive && shares(rb.Components) {
			set.ids[2] = append(set.ids[2], rb.ID)
		}
	}
	for _, f := range feats {
		if (f.State == domain.StateRejected || f.State == domain.StateSuperseded) && shares(f.Components) {
			set.ids[3] = append(set.ids[3], f.ID)
		}
	}
	// F-0670: no lifecycle, so every one counts; F-0718: an unreadable one is left out.
	all, err := store.LoadReadableResearch(repoDir)
	if err != nil {
		return set, err
	}
	for _, q := range all {
		if shares(q.Components) {
			set.ids[4] = append(set.ids[4], q.ID)
		}
	}
	for _, n := range notes {
		if n.State != domain.NoteActive || !shares(n.Components) {
			continue
		}
		for k, kind := range []string{domain.TriggerSubject, "edit:", "bash:"} { // a note of a file and a command is in both lists
			if holdsOn(n, kind) {
				set.ids[5+k] = append(set.ids[5+k], n.ID)
			}
		}
	}
	return set, nil
}

// counts is the close against the items the package keeps: a count leaves
// out what they show (T-0018) and Listed says how many those are — together,
// exactly what its command lists. A kind no command lists by component and
// state (runbooks, proposals) names its ids instead. Recounted at each cut of
// the budget, so a cut item returns to its count (critic M1).
func (s onDemandSet) counts(items []ContextItem) []OnDemand {
	listed := map[string]bool{}
	for _, it := range items {
		listed[it.ID] = true
	}
	var out []OnDemand
	for k, ids := range s.ids {
		o := OnDemand{What: onDemandKinds[k]}
		var rest []string
		for _, id := range ids {
			if listed[id] {
				o.Listed++
			} else {
				rest = append(rest, id)
			}
		}
		if o.Count = len(rest); k >= 5 && o.Count == 0 {
			continue // the package shows them all
		}
		switch {
		case k == 0 && o.Count > 0:
			o.Command = "cerne decision list --component " + s.comps
		case k == 1 && o.Count > 0:
			o.Command = "cerne reference list --component " + s.comps
		case k == 4 && o.Count > 0:
			o.Command = "cerne research list --component " + s.comps
		case k == 2 || k == 3:
			o.Command = showIDs(rest)
		case k == 5:
			o.Command = "cerne note list --when subject --component " + s.comps
		case k == 6:
			o.Command = "cerne note list --when edit --component " + s.comps
		case k == 7:
			o.Command = "cerne note list --when bash --component " + s.comps
		}
		out = append(out, o)
	}
	return out
}

// showIDs is the command that reads ids, the first shownIDs of them named.
func showIDs(ids []string) string {
	switch {
	case len(ids) == 0:
		return ""
	case len(ids) == 1:
		return "cerne show " + ids[0]
	case len(ids) > shownIDs:
		return fmt.Sprintf("cerne show <id>: %s and %d more", strings.Join(ids[:shownIDs], ", "), len(ids)-shownIDs)
	}
	return "cerne show <id>: " + strings.Join(ids, ", ")
}

// fit applies the budget (criterion 7, in the spec's order): when the text
// passes it, the items of rings (d), (c) and (b) leave from the end, whole
// lines; then the ring (a) bodies, the longest first; only then what is left
// drops to id and title (critic L1); and last the ring (a) items leave, from
// the end, until it fits. The document, its errata and ring (f) are never cut.
//
// ponytail: each step renders the whole text again, O(items x text); a few
// dozen items fit well under the time budget of criterion 15.
func (p *TaskPack) fit(budget int) {
	limit := budget * 4 // bytes: the ~4 bytes per token of every estimate here
	if len(p.Text()) <= limit {
		return
	}
	items := slices.Clone(p.Items) // the bodies are cut on this copy
	bodies := 0
	for _, it := range items {
		if it.Body != "" {
			bodies++
		}
	}
	keep := func(n int) bool {
		p.Items, p.Omitted, p.OmittedBodies = items[:n], ringCounts(items[n:]), bodies
		p.OnDemand = p.demand.counts(p.Items)
		for _, it := range p.Items {
			if it.Body != "" {
				p.OmittedBodies--
			}
		}
		return n == 0 || len(p.Text()) <= limit
	}
	n := len(items)
	for n > 0 && items[n-1].Ring != "a" && items[n-1].Ring != "f" { // rings (d), (c), (b): the end of the list
		if n--; keep(n) {
			return
		}
	}
	longest := make([]int, 0, bodies)
	for i, it := range items[:n] {
		if it.Body != "" {
			longest = append(longest, i)
		}
	}
	slices.SortStableFunc(longest, func(i, j int) int { return len(items[j].Body) - len(items[i].Body) })
	for _, i := range longest {
		if items[i].Body = ""; keep(n) {
			return
		}
	}
	if p.Compact = true; keep(n) {
		return
	}
	for n > 0 && items[n-1].Ring != "f" {
		if n--; keep(n) {
			return
		}
	}
}

// ringCounts counts items by ring, every ring present.
func ringCounts(items []ContextItem) map[string]int {
	out := map[string]int{"a": 0, "b": 0, "c": 0, "d": 0, "e": 0} // never (f)
	for _, it := range items {
		out[it.Ring]++
	}
	return out
}

// inForce reports whether a linked entity that is not a feature is still in
// force: active, current, open (a pending, also while a feature pays it) or
// pending (a handoff). Superseded, retired and obsolete entities, closed
// pendings and ideas, finished works and historicals are history (criterion
// 19: history enters only as a count).
func inForce(kind, state string) bool {
	if kind == "pending" && state == string(domain.PendingPromoted) {
		return true
	}
	return state == "active" || state == "current" || state == "open" || state == "pending"
}

// line is the item as the package prints it, its body right under it,
// indented.
func (it ContextItem) line(compact bool) string {
	if it.Unreadable && !compact {
		return it.head(false) + "  (body unreadable: cerne show " + it.ID + ")\n"
	}
	if it.Body == "" {
		return it.head(compact)
	}
	var b strings.Builder
	b.WriteString(it.head(compact))
	for l := range strings.SplitSeq(it.Body, "\n") {
		if l != "" { // an empty line stays empty
			b.WriteString("  " + l)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// head is the item line alone.
func (it ContextItem) head(compact bool) string {
	if compact {
		line := fmt.Sprintf("[%s] %s  %s", it.Ring, it.ID, it.Title)
		if it.Unreviewed {
			line += UnreviewedMark
		}
		return line + "\n"
	}
	s := fmt.Sprintf("[%s] %s  %s  %s", it.Ring, it.ID, it.Kind, it.Title)
	if it.Unreviewed {
		s += UnreviewedMark
	}
	if it.Gist != "" {
		s += " — " + it.Gist
	}
	var tags []string
	if it.Why != "" {
		tags = append(tags, it.Why)
	}
	if len(it.Sources) > 0 {
		tags = append(tags, "sources "+strings.Join(it.Sources, ","))
	}
	if len(tags) > 0 {
		s += "  · " + strings.Join(tags, " · ")
	}
	return s + "\n"
}

// writeDocs writes the documents of the stage, the errata and the other
// documents line.
func (p TaskPack) writeDocs(b *strings.Builder) {
	if p.Hold != "" { // the wait mark, ahead of the documents (F-0811)
		fmt.Fprintln(b, p.Hold)
	}
	if p.Doc.Name != "" {
		fmt.Fprintf(b, "\n## %s\n%s\n", p.Doc.Name, p.Doc.Body)
	}
	if p.Plan != "" {
		fmt.Fprintf(b, "\n## plan\n%s\n", p.Plan)
	}
	if p.Errata != "" {
		fmt.Fprintf(b, "\n## errata\n%s\n", p.Errata)
	}
	if line := OtherDocsLine(p.ID, p.OtherDocs); line != "" {
		fmt.Fprintf(b, "\n%s\n", line)
	}
}

// leaveOut lists the notes the cut holds back, each with why.
func (p *TaskPack) leaveOut(left []store.Note, cut PackCut) {
	var groups NoteRejection
	for _, n := range left {
		if !cut.noise(n.ID) { // left for its subject: counted, not named (F-0816)
			p.Waiting++
			continue
		}
		why := RejectedWhy
		if cut.Rejected[n.ID] == nil {
			r := cut.Cut[n.ID]
			groups.Epic, groups.Context = groups.Epic || r.Epic, groups.Context || r.Context
			why = NotServedBy(r, cut.Epic)
		}
		p.LeftOut = append(p.LeftOut, LeftOut{ID: n.ID, Title: n.Title, Why: why})
	}
	p.leftWhy = NotServedBy(groups, cut.Epic)
}

// leftOutText names the notes left out, the rejected ones on a line of their own.
func (p TaskPack) leftOutText() string {
	var b strings.Builder
	var cut, rejected []string
	for _, n := range p.LeftOut {
		if n.Why == RejectedWhy {
			rejected = append(rejected, n.ID)
		} else {
			cut = append(cut, n.ID)
		}
	}
	if len(cut) > 0 {
		fmt.Fprintf(&b, "Left out (they did not serve %s): %s. All of them: cerne context %s --all\n", p.leftWhy, NamedIDs(cut), p.ID)
	}
	if len(rejected) > 0 {
		fmt.Fprintf(&b, "Left out (%s): %s. All of them: cerne context %s --all\n", RejectedWhy, NamedIDs(rejected), p.ID)
	}
	return b.String()
}

// countsText counts the notes the list does not name: the ones waiting for a
// card about their subject, the rules past the cap and the covered ones.
func (p TaskPack) countsText() string {
	var b strings.Builder
	if p.Waiting > 0 {
		fmt.Fprintf(&b, "%d more by file or component wait for a card about their subject: cerne note list --when about\n", p.Waiting)
	}
	if p.AlwaysMore > 0 {
		fmt.Fprintf(&b, "%d more hold in every card: cerne note list --when always\n", p.AlwaysMore)
	}
	if n := len(p.Covered); n == 1 {
		b.WriteString("1 note is covered by a check that fails before the push, and comes only when linked: cerne note list --covered\n")
	} else if n > 1 {
		fmt.Fprintf(&b, "%d notes are covered by a check that fails before the push, and come only when linked: cerne note list --covered\n", n)
	}
	return b.String()
}

// Text is the package as `cerne context` prints it.
func (p TaskPack) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  [%s]  %s\n", p.ID, p.State, p.Title)
	if p.Epic != nil {
		fmt.Fprintf(&b, "epic: %s  %s\n", p.Epic.ID, p.Epic.Title)
	}
	if p.EpicPlan != "" {
		fmt.Fprintf(&b, "the plan is the epic's: %s\n", p.EpicPlan)
	}
	p.writeDocs(&b)
	every := ""
	if slices.ContainsFunc(p.Items, func(it ContextItem) bool { return it.Ring == "f" }) {
		every = " · f: holds in every card"
	}
	fmt.Fprintf(&b, "\n## neighbourhood (a: linked · b: a path the spec or plan cites · c: a shared component · d: the search index · e: a glossary term it uses%s; read one: cerne show <id>)\n", every)
	for _, it := range p.Items {
		b.WriteString(it.line(p.Compact))
	}
	if len(p.Items) == 0 && !p.Compact && len(p.LeftOut) == 0 && p.Waiting == 0 {
		fmt.Fprintf(&b, "(empty: nothing links to %s, and no active note matches its paths, components or terms)\n", p.ID)
	}
	b.WriteString(p.countsText())
	b.WriteString(p.leftOutText())
	b.WriteString(p.linkedText())
	if len(p.Precedents) > 0 {
		b.WriteString("\n## precedents (delivered cards like this one, from the backend: cerne cost <id> for the numbers)\n")
		for _, pr := range p.Precedents {
			b.WriteString(pr.text())
		}
	}
	if len(p.Components) == 0 {
		fmt.Fprintf(&b, "\n## on demand\n%s has no component: nothing is counted on demand\n", p.ID)
	} else {
		fmt.Fprintf(&b, "\n## on demand (components %s)\n", strings.Join(p.Components, ", "))
		for _, o := range p.OnDemand {
			fmt.Fprintf(&b, "%s: %d", o.What, o.Count)
			if o.Listed > 0 {
				fmt.Fprintf(&b, ", plus the %d listed above", o.Listed)
			}
			if o.Command != "" {
				b.WriteString(" — " + o.Command)
			}
			b.WriteString("\n")
		}
	}
	if p.Omitted != nil { // the budget cut
		o := p.Omitted
		what, linked := "left out", ""
		if n := o["linked"]; n > 0 {
			linked = fmt.Sprintf(" · linked %d", n)
		}
		switch {
		// The document alone fills the budget, which fit says with Compact;
		// with the linked block alone cut, no item of the project left.
		case len(p.Items) == 0 && (p.Compact || o["a"]+o["b"]+o["c"]+o["d"]+o["e"] > 0):
			what = "left out every neighbourhood item"
		case p.Compact:
			what = "cut the list to id and title and left out"
		}
		fmt.Fprintf(&b, "the budget of %d tokens %s: a %d · b %d · c %d · d %d · e %d%s, and %d ring (a) bodies — raise --budget, or read one: cerne show <id>\n",
			p.Budget, what, o["a"], o["b"], o["c"], o["d"], o["e"], linked, p.OmittedBodies)
	}
	return b.String()
}
