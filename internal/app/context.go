package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/mdlink"
	"github.com/henriquesakata/cerne/internal/store"
)

// The task package (E-0005): what a feature, epic, task or bug needs to start,
// within a budget — its stage document whole, its epic, and its neighbourhood
// in five rings, each item an id, a title and a one-line gist (the list order
// is a, e, b, c, d; the budget cuts from its end):
//
//	(a) what its documents and its epic's cite by [[id]], or what informs them
//	    (a note, a decision or a reference) — the notes and decisions in force
//	    with their body, since the author linked them (T-0018);
//	(b) active notes whose edit: trigger, or whose cited file, matches a path
//	    its spec or plan cites;
//	(c) active notes sharing a component with it, the least used one first;
//	(d) up to five active notes the search index ranks for its title and the
//	    first paragraph of its problem;
//	(e) the active glossary notes whose term or forbidden word its title, spec
//	    or plan uses as a whole word (F-0550) — no body; not in TaskIndex.
//
// It reads the bodies of the task, its epic and those ring (a) notes and
// decisions only: the rest is entity metadata and the search index, opened
// read-only and never built (criterion 16). No model, no network. TaskIndex,
// what the binding points print, is the notes of rings (a) to (c), no body.

// DefaultContextBudget is the package's ceiling in estimated tokens.
const DefaultContextBudget = 8000

// contentRing caps ring (d).
const contentRing = 5

// ErrNotATask refuses a package for an id outside the feature family.
var ErrNotATask = errors.New("a task package is for a feature, epic, task or bug")

// docSlots are a feature's document slots, in reading order.
var docSlots = []string{"spec", "plan", "result"}

// ContextItem is one neighbour of the package. Why is what brought a ring (b)
// or (c) item in: the trigger or the cited path, the shared component.
// Sources are the current references informing a note. Body is the content
// of a note or decision in force the author linked (ring a), "" for the rest.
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

// ContextFile is a file the delivered features of the task's components
// changed: up to three of those features, newest first, and how many there are.
type ContextFile struct {
	Path     string   `json:"path"`
	Features []string `json:"features"`
	Total    int      `json:"total"`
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
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	State      string         `json:"state"`
	Epic       *ContextRef    `json:"epic,omitempty"`
	EpicPlan   string         `json:"epic_plan,omitempty"` // the command that reads the epic's plan, when the task has none
	Doc        ContextDoc     `json:"doc"`
	OtherDocs  []OtherDoc     `json:"other_docs,omitempty"` // the documents past Doc, named and sized, never their body (F-0564)
	Items      []ContextItem  `json:"items"`
	Components []string       `json:"components"`
	OnDemand   []OnDemand     `json:"on_demand"`
	Budget     int            `json:"budget"`
	Compact    bool           `json:"compact"`
	Omitted    map[string]int `json:"omitted,omitempty"`
	// OmittedBodies counts the ring (a) bodies the budget left out.
	OmittedBodies int `json:"omitted_bodies,omitempty"`
	// Files are where the task's subject lives: the files delivered features
	// of its components changed (F-0672), never nil; OmittedFiles counts the
	// ones the budget cut, which go before any ring.
	Files        []ContextFile `json:"files"`
	OmittedFiles int           `json:"omitted_files,omitempty"`

	demand onDemandSet // what OnDemand counts, recounted at each cut
}

// TaskContext assembles the package of id within budget tokens (<= 0: the
// default). root is the project tree, where the files block checks that a
// file exists; "" leaves the block out.
func TaskContext(repoDir, root, id string, budget int) (TaskPack, error) {
	return taskContext(repoDir, root, id, budget, true)
}

// taskContext is TaskContext, ring (d) only with content: the benchmark of
// criterion 15 times the package with and without it.
func taskContext(repoDir, root, id string, budget int, content bool) (TaskPack, error) {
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
	p := TaskPack{ID: t.f.ID, Title: t.f.Title, State: string(t.f.State), Items: t.neighbourhood(repoDir, notes, refs, decs, true, content),
		Components: t.f.Components, Budget: budget}
	for i, it := range p.Items { // ring (a) holds only what is in force
		if it.Ring == "a" && (it.Kind == "note" || it.Kind == "decision") {
			body, err := linkedBody(filepath.Join(repoDir, "content", it.Kind+"s", it.ID+".md"))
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
	name := StageDoc(t.f.State, slices.Collect(maps.Keys(t.docs)))
	if name != "" {
		p.Doc = ContextDoc{Name: name, Body: t.docs[name]}
	}
	p.OtherDocs = OtherDocs(name, t.docs)
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return TaskPack{}, err
	}
	if p.demand, err = onDemand(repoDir, t.f.Components, refs, decs, feats); err != nil {
		return TaskPack{}, err
	}
	p.OnDemand = p.demand.counts(p.Items)
	p.Files = startFiles(filepath.Join(filepath.Dir(repoDir), "index.db"), root, t.f, feats)
	p.fit(budget)
	return p, nil
}

// TaskIndex is what a binding point prints (criterion 9): the notes of rings
// (a) to (c), in ring order. It loads no feature but the task and its epic.
func TaskIndex(repoDir, id string) ([]ContextItem, error) {
	t, err := loadTask(repoDir, id)
	if err != nil {
		return nil, err
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, err
	}
	return t.neighbourhood(repoDir, notes, nil, nil, false, false), nil
}

// StageDoc is the document of a feature's stage (F-0338) among the real ones
// in present: the most advanced up to the state's — the plan in development,
// the result once implemented or done, the spec otherwise; "" for none.
func StageDoc(state domain.FeatureState, present []string) string {
	upTo := 0
	switch state {
	case domain.StateInDevelopment:
		upTo = 1
	case domain.StateImplemented, domain.StateDone:
		upTo = 2
	}
	pick := ""
	for i, name := range docSlots {
		if i <= upTo && slices.Contains(present, name) {
			pick = name
		}
	}
	return pick
}

// OtherDoc is a feature document other than the one of its stage, by size.
type OtherDoc struct {
	Name  string `json:"name"`
	Lines int    `json:"lines"`
}

// OtherDocs lists the real documents in docs other than stage, in reading
// order; nil for none.
func OtherDocs(stage string, docs map[string]string) []OtherDoc {
	var out []OtherDoc
	for _, name := range docSlots {
		if body, ok := docs[name]; ok && name != stage {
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
// frontmatter and its title heading, which the item line already carries; ""
// for a stub, an error for a file it cannot read.
func linkedBody(file string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil || !doccheck.HasRealContent(data) {
		return "", err
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if _, rest, opens, closed := doccheck.LeadingBlock(lines); opens && closed {
		lines = rest
	}
	body := strings.TrimSpace(strings.Join(lines, "\n"))
	if strings.HasPrefix(body, "# ") {
		_, body, _ = strings.Cut(body, "\n")
	}
	return strings.TrimSpace(body), nil
}

// neighbourhood lists rings (a) to (c), and (d) with content; without full only
// notes are listed and no other entity is loaded.
func (t task) neighbourhood(repoDir string, notes []store.Note, refs []store.Reference, decs []store.Decision, full, content bool) []ContextItem {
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
	var out []ContextItem
	add := func(id, ring, why string) {
		if seen[id] {
			return
		}
		it := ContextItem{ID: id, Ring: ring, Why: why}
		if n, ok := byID[id]; ok {
			if n.State != domain.NoteActive { // a superseded rule never reaches the agent as one in force
				return
			}
			it.Kind, it.Title, it.State, it.Gist, it.Sources = "note", n.Title, string(n.State), n.Gist, sources[id]
			it.Unreviewed = NoteUnreviewed(repoDir, n)
		} else if !full {
			return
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
		for _, name := range docSlots {
			cited, _ := mdlink.WikiLinks(o.docs[name], func(target string) (string, bool) {
				id := mdlink.CanonicalID(target)
				return id, (full || strings.HasPrefix(id, "N-")) && store.EntityExists(repoDir, id)
			})
			for _, id := range cited {
				add(id, "a", "")
			}
		}
		for _, n := range notes {
			if slices.Contains(n.Informs, o.id) {
				add(n.ID, "a", "")
			}
		}
		for _, d := range decs {
			if slices.Contains(d.Informs, o.id) {
				add(d.ID, "a", "")
			}
		}
		for _, r := range refs {
			if slices.Contains(r.Informs, o.id) {
				add(r.ID, "a", "")
			}
		}
		isNoteDecisionOrRef := func(id string) bool {
			_, isNote := byID[id]
			return isNote || slices.ContainsFunc(decs, func(d store.Decision) bool { return d.ID == id }) ||
				slices.ContainsFunc(refs, func(r store.Reference) bool { return r.ID == id })
		}
		// F-0502: relations a person accepted from a link suggestion — what
		// the owner links out to, then the notes, decisions and references
		// that link in, like an informs.
		for _, to := range confirmed[o.id] {
			add(to, "a", "")
		}
		for _, from := range slices.Sorted(maps.Keys(confirmed)) {
			if slices.Contains(confirmed[from], o.id) && isNoteDecisionOrRef(from) {
				add(from, "a", "")
			}
		}
	}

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
	paths := citedPaths(t.docs["spec"] + "\n" + t.docs["plan"])
	type hit struct {
		id, why string
		score   int
	}
	var hits []hit
	for _, n := range notes {
		if n.State != domain.NoteActive {
			continue
		}
		h := hit{id: n.ID}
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
		if !slices.ContainsFunc(hits, func(h hit) bool { return h.id == id }) {
			hits = append(hits, hit{id, c.why, c.score})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.id, b.id)
	})
	for _, h := range hits {
		add(h.id, "b", h.why)
	}

	// (c) the least used shared component first, counted over active notes.
	use := map[string]int{}
	for _, n := range notes {
		if n.State == domain.NoteActive {
			for _, c := range n.Components {
				use[c]++
			}
		}
	}
	var byTag []hit
	for _, n := range notes {
		if n.State != domain.NoteActive || seen[n.ID] {
			continue
		}
		tag := ""
		for _, c := range n.Components {
			if slices.Contains(t.f.Components, c) && (tag == "" || use[c] < use[tag] || use[c] == use[tag] && c < tag) {
				tag = c
			}
		}
		if tag != "" {
			byTag = append(byTag, hit{n.ID, tag, use[tag]})
		}
	}
	slices.SortFunc(byTag, func(a, b hit) int {
		if a.score != b.score {
			return a.score - b.score
		}
		if c := strings.Compare(a.why, b.why); c != 0 {
			return c
		}
		return strings.Compare(a.id, b.id)
	})
	for _, h := range byTag {
		add(h.id, "c", h.why)
	}

	// (d) the index, by the title and the problem.
	if content {
		listed := 0
		for id := range seen {
			if strings.HasPrefix(id, "N-") {
				listed++
			}
		}
		ranked, _ := index.RankActiveNotes(dbPath, t.f.Title+"\n"+problemParagraph(t.docs["spec"]), contentRing+listed)
		kept := 0
		for _, id := range ranked {
			if kept < contentRing && !seen[id] {
				add(id, "d", "")
				kept++
			}
		}
	}
	if out == nil {
		out = []ContextItem{}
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

// filesShown caps the files block; fileFeatures the features named per file.
const (
	filesShown   = 8
	fileFeatures = 3
)

// startFiles are the files where the task's subject lives (F-0672), from the
// index table of what delivered features changed — never from a result: the
// files the delivered features sharing a component with the task cite, by
// features sharing, each weighing the sum over the components it shares with
// the task of 1 + ln((D+1)/(D_c+1)) — D the delivered features, D_c those with
// component c, so a rare component outweighs one nearly every feature has —
// x ln((N+1)/(features citing it + 1)), N being the results with the section,
// so a file every feature touches sinks. Only a regular file
// in the tree at root counts. Empty (never nil) without a component, a root,
// an index or a table.
func startFiles(dbPath, root string, f store.Feature, feats []store.Feature) []ContextFile {
	out := []ContextFile{}
	if root == "" || len(f.Components) == 0 {
		return out
	}
	cites, n, err := index.ChangedFiles(dbPath)
	if err != nil || len(cites) == 0 {
		return out
	}
	return rankFiles(cites, n, root, f, feats)
}

// rankFiles is startFiles over the cites and N the index answered.
func rankFiles(cites map[string][]string, n int, root string, f store.Feature, feats []store.Feature) []ContextFile {
	out := []ContextFile{}
	type vote struct {
		at time.Time // when the feature last changed
		w  float64   // the sum over its shared components of 1 + ln((D+1)/(D_c+1))
	}
	shared := map[string]vote{} // the delivered features of the same components
	delivered := 0
	have := map[string]int{} // D_c, for the components of the task
	for _, g := range feats {
		if g.ID == f.ID || (g.State != domain.StateImplemented && g.State != domain.StateDone) {
			continue
		}
		delivered++
		for _, c := range f.Components {
			if slices.Contains(g.Components, c) {
				have[c]++
			}
		}
	}
	for _, g := range feats {
		if g.ID == f.ID || (g.State != domain.StateImplemented && g.State != domain.StateDone) {
			continue
		}
		var w float64
		for _, c := range f.Components {
			if slices.Contains(g.Components, c) {
				w += 1 + math.Log(float64(delivered+1)/float64(have[c]+1))
			}
		}
		if w > 0 {
			shared[g.ID] = vote{g.UpdatedAt, w}
		}
	}
	type cand struct {
		path  string
		ids   []string // the sharing features, newest first
		score float64
	}
	var cands []cand
	for p, ids := range cites {
		var mine []string
		var weight float64
		for _, id := range ids {
			if v, ok := shared[id]; ok {
				mine = append(mine, id)
				weight += v.w
			}
		}
		// A file every result cites weighs ln(1) = 0: it says nothing of this task.
		if score := weight * math.Log(float64(n+1)/float64(len(ids)+1)); score > 0 {
			slices.SortFunc(mine, func(a, b string) int {
				if c := shared[b].at.Compare(shared[a].at); c != 0 {
					return c
				}
				return strings.Compare(b, a)
			})
			cands = append(cands, cand{p, mine, score})
		}
	}
	slices.SortFunc(cands, func(a, b cand) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return strings.Compare(a.path, b.path)
	})
	// A path counts when it resolves, links followed, to a regular file inside
	// the project: a symlink out of the tree never sends the agent elsewhere.
	top, err := filepath.EvalSymlinks(root)
	if err != nil {
		return out
	}
	for _, c := range cands {
		if len(out) == filesShown {
			break
		}
		if !filepath.IsLocal(filepath.FromSlash(c.path)) {
			continue
		}
		at, err := filepath.EvalSymlinks(filepath.Join(top, filepath.FromSlash(c.path)))
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(top, at); err != nil || !filepath.IsLocal(rel) {
			continue
		}
		if st, err := os.Stat(at); err != nil || !st.Mode().IsRegular() {
			continue
		}
		out = append(out, ContextFile{Path: c.path, Features: c.ids[:min(len(c.ids), fileFeatures)], Total: len(c.ids)})
	}
	return out
}

// shownIDs caps the ids an on-demand line lists itself.
const shownIDs = 10

// onDemandSet is what shares a component with the task and may stay on
// demand (criterion 19), by kind in close order — decisions, references and
// runbooks in force, rejected or superseded proposals, research — with the components
// the list commands take.
type onDemandSet struct {
	comps string
	ids   [5][]string
}

// onDemandKinds name the kinds of an onDemandSet, in order.
var onDemandKinds = [5]string{"decisions", "references", "runbooks", "rejected or superseded proposals", "research"}

// onDemand gathers the onDemandSet of a task with components comps.
func onDemand(repoDir string, comps []string, refs []store.Reference, ds []store.Decision, feats []store.Feature) (onDemandSet, error) {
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
	all, err := store.LoadAllResearch(repoDir) // F-0670: no lifecycle, so every one counts
	if err != nil {
		return set, err
	}
	for _, q := range all {
		if shares(q.Components) {
			set.ids[4] = append(set.ids[4], q.ID)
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
	out := make([]OnDemand, len(onDemandKinds))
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
		o.Count = len(rest)
		switch {
		case k == 0 && o.Count > 0:
			o.Command = "cerne decision list --component " + s.comps
		case k == 1 && o.Count > 0:
			o.Command = "cerne reference list --component " + s.comps
		case k == 4 && o.Count > 0:
			o.Command = "cerne research list --component " + s.comps
		case k == 2 || k == 3:
			o.Command = showIDs(rest)
		}
		out[k] = o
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
// the end, until it fits. The document is never cut.
//
// ponytail: each step renders the whole text again, O(items x text); a few
// dozen items fit well under the time budget of criterion 15.
func (p *TaskPack) fit(budget int) {
	limit := budget * 4 // bytes: the ~4 bytes per token of every estimate here
	if len(p.Text()) <= limit {
		return
	}
	if len(p.Files) > 0 { // the files go before any ring (F-0672)
		p.OmittedFiles, p.Files = len(p.Files), []ContextFile{}
		if len(p.Text()) <= limit {
			return
		}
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
	for n > 0 && items[n-1].Ring != "a" { // rings (d), (c), (b): the end of the list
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
	for n > 0 {
		if n--; keep(n) {
			return
		}
	}
}

// ringCounts counts items by ring, every ring present.
func ringCounts(items []ContextItem) map[string]int {
	out := map[string]int{"a": 0, "b": 0, "c": 0, "d": 0, "e": 0}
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
	if p.Doc.Name != "" {
		fmt.Fprintf(&b, "\n## %s\n%s\n", p.Doc.Name, p.Doc.Body)
	}
	if line := OtherDocsLine(p.ID, p.OtherDocs); line != "" {
		fmt.Fprintf(&b, "\n%s\n", line)
	}
	b.WriteString("\n## neighbourhood (a: linked · b: a path the spec or plan cites · c: a shared component · d: the search index · e: a glossary term it uses; read one: cerne show <id>)\n")
	for _, it := range p.Items {
		b.WriteString(it.line(p.Compact))
	}
	if len(p.Items) == 0 && !p.Compact {
		fmt.Fprintf(&b, "(empty: nothing links to %s, and no active note matches its paths, components or terms)\n", p.ID)
	}
	if len(p.Files) > 0 {
		b.WriteString("\n## files (changed by delivered features sharing a component; start reading here)\n")
		for _, f := range p.Files {
			fmt.Fprintf(&b, "%s — %s", f.Path, strings.Join(f.Features, ", "))
			if f.Total > len(f.Features) {
				fmt.Fprintf(&b, " (+%d)", f.Total-len(f.Features))
			}
			b.WriteString("\n")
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
	if p.OmittedFiles > 0 {
		fmt.Fprintf(&b, "the budget of %d tokens left out the %d files to start reading — raise --budget\n", p.Budget, p.OmittedFiles)
	}
	if p.Omitted != nil { // the budget cut
		o := p.Omitted
		what := "left out"
		switch {
		case len(p.Items) == 0: // the document alone fills the budget
			what = "left out every neighbourhood item"
		case p.Compact:
			what = "cut the list to id and title and left out"
		}
		fmt.Fprintf(&b, "the budget of %d tokens %s: a %d · b %d · c %d · d %d · e %d, and %d ring (a) bodies — raise --budget, or read one: cerne show <id>\n",
			p.Budget, what, o["a"], o["b"], o["c"], o["d"], o["e"], p.OmittedBodies)
	}
	return b.String()
}
