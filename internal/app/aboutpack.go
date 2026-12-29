package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// AboutRequest is what the package of `cerne context --about` is built from.
type AboutRequest struct {
	RepoDir, DBPath string
	Questions       []string
	// Files are paths relative to the project root, slash-separated; Covered
	// the notes a check enforces (CoveredNotes), left out of their block.
	Files   []string
	Covered map[string]bool
	// Bases and Notices are those of OpenBases.
	Bases   []Base
	Notices []string
	Budget  int
}

// AboutItem is one note, decision or runbook of the package, under the question
// that brought it.
type AboutItem struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	State      string `json:"state"`
	Summary    string `json:"summary,omitempty"`
	Unreviewed bool   `json:"unreviewed,omitempty"`
	Question   string `json:"question,omitempty"`
	Why        string `json:"why,omitempty"`             // the trigger or cited path that brought a file's note
	Base       string `json:"base,omitempty"`            // the linked base it comes from
	Partial    bool   `json:"covered_in_part,omitempty"` // of a base's line
	pos        int    // its place in the question's answer
}

// AboutQuestion is one question and what answers it. Elsewhere are its answers
// listed under another question.
type AboutQuestion struct {
	Question   string      `json:"question"`
	Partial    bool        `json:"covered_in_part,omitempty"`
	Unanswered bool        `json:"unanswered,omitempty"`
	Items      []AboutItem `json:"items"`
	Elsewhere  []string    `json:"listed_elsewhere,omitempty"`
}

// AboutCard is a delivered card like what was asked, in one line.
type AboutCard struct {
	ID   string `json:"id"`
	Line string `json:"line"`
}

// AboutTitle is a line cerne search shows for a question and the package does
// not carry: a title, not a delivery.
type AboutTitle struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	State string `json:"state"`
	Title string `json:"title"`
}

// AboutPack is what the base knows about some questions, before a card exists.
type AboutPack struct {
	Questions []AboutQuestion `json:"questions"`
	Cards     []AboutCard     `json:"cards,omitempty"`
	Titles    []AboutTitle    `json:"titles,omitempty"`
	// Files are the notes tied to the files given, apart from the answers.
	Files         []AboutItem `json:"files,omitempty"`
	Covered       []string    `json:"covered,omitempty"`
	Linked        []AboutItem `json:"linked,omitempty"`
	LinkedNotices []string    `json:"linked_notices,omitempty"`
	Budget        int         `json:"budget"`
	// Omitted counts, per part, what the budget cut.
	Omitted map[string]int `json:"omitted,omitempty"`
	// Failed are the bases whose copy could not be searched, for
	// MarkFailedIndexes.
	Failed []BaseGroup `json:"-"`
}

// The cuts of the package.
const (
	// aboutItems caps the answers of one question.
	aboutItems = 5
	// aboutItemsPartial caps them when the question is covered only in part:
	// they are its weakest answers.
	aboutItemsPartial = 2
	// aboutGroup is how much of the group in force is asked for, so that the
	// kinds the package leaves out take none of the aboutItems places.
	aboutGroup = 20
	// aboutCardMax caps the delivered cards of one question.
	aboutCardMax = 3
	// aboutListed is how much of a search's list is read for delivered cards.
	aboutListed = 50
	// aboutTitleMax caps the titles of one question.
	aboutTitleMax = 3
)

// aboutKinds are the kinds that answer a question: what the project follows.
var aboutKinds = []string{"note", "decision", "runbook"}

// aboutFound is what the search says for one question: what is in force, the
// list the cards are picked from and the lines cerne search prints.
type aboutFound struct {
	items, listed []index.EntityResult
	shown         []index.EntityResult
	partial       bool // no item of the aboutItems covers most of the question
}

// AboutContext builds the package from the cached clone and index as they are:
// no network, no model.
func AboutContext(r AboutRequest) (AboutPack, error) {
	questions := distinctLines(r.Questions)
	found := make([]aboutFound, len(questions))
	errs := make([]error, len(questions))
	var wg sync.WaitGroup
	for i, q := range questions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			found[i], errs[i] = aboutSearch(r.RepoDir, r.DBPath, q)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return AboutPack{}, err
	}
	p := AboutPack{Questions: aboutQuestions(r.RepoDir, questions, found), Cards: aboutCards(r.RepoDir, found),
		Budget: r.Budget}
	if p.Budget <= 0 {
		p.Budget = DefaultContextBudget
	}
	if err := p.addFiles(r); err != nil {
		return AboutPack{}, err
	}
	p.Titles = aboutTitles(p.ids(), found) // after the files: what is listed is left out
	p.addLinked(r.Bases, r.Notices, questions)
	p.fit()
	return p, nil
}

// addFiles lists the notes tied to the files of r, as ring (b) of the task
// package does, without those a question listed already.
func (p *AboutPack) addFiles(r AboutRequest) error {
	if len(r.Files) == 0 {
		return nil
	}
	notes, err := store.LoadAllNotes(r.RepoDir)
	if err != nil {
		return err
	}
	byID := map[string]store.Note{}
	for _, n := range notes {
		byID[n.ID] = n
	}
	listed := p.ids()
	for _, h := range pathHits(r.DBPath, notes, r.Files) {
		n := byID[h.id]
		switch {
		case n.State != domain.NoteActive || listed[h.id]:
		case r.Covered[h.id]:
			p.Covered = append(p.Covered, h.id)
		default:
			p.Files = append(p.Files, AboutItem{ID: n.ID, Kind: "note", Title: plainLine(n.Title), State: string(n.State),
				Summary: plainLine(n.Gist), Unreviewed: NoteUnreviewed(r.RepoDir, n), Why: h.why})
		}
	}
	return nil
}

// ids are the documents the package lists so far.
func (p AboutPack) ids() map[string]bool {
	ids := map[string]bool{}
	for _, q := range p.Questions {
		for _, it := range q.Items {
			ids[it.ID] = true
		}
	}
	for _, c := range p.Cards {
		ids[c.ID] = true
	}
	for _, it := range p.Files {
		ids[it.ID] = true
	}
	return ids
}

// addLinked puts one line of each linked base, at most linkedLines, and says
// which bases were not consulted.
func (p *AboutPack) addLinked(bases []Base, notices, questions []string) {
	if len(bases) == 0 {
		p.LinkedNotices = notices
		return
	}
	groups := make([][]BaseGroup, len(questions))
	var wg sync.WaitGroup
	for i, q := range questions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			groups[i] = SearchBases(bases, q, -1, -1)
		}()
	}
	wg.Wait()
	for _, b := range bases {
		var best *AboutItem
		for i, q := range questions {
			g, ok := groupOf(groups[i], b.Name)
			if !ok {
				continue
			}
			if g.Notice != "" && !slices.Contains(p.LinkedNotices, g.Notice) {
				p.LinkedNotices = append(p.LinkedNotices, g.Notice)
				if g.Failed {
					p.Failed = append(p.Failed, g)
				}
			}
			at := slices.IndexFunc(g.Items, func(r index.EntityResult) bool { return slices.Contains(aboutKinds, r.Kind) })
			if at < 0 || best != nil && (!best.Partial || !g.Covers) {
				continue
			}
			it := baseAboutItem(b, g.Items[at])
			it.Question, it.Partial = q, !g.Covers
			best = &it
		}
		if best != nil && len(p.Linked) < linkedLines {
			p.Linked = append(p.Linked, *best)
		}
	}
}

// groupOf is the group of base name.
func groupOf(groups []BaseGroup, name string) (BaseGroup, bool) {
	i := slices.IndexFunc(groups, func(g BaseGroup) bool { return g.Base == name })
	if i < 0 {
		return BaseGroup{}, false
	}
	return groups[i], true
}

// baseAboutItem is a result of a linked base as a line: its texts come from
// outside the project and name the base's ids.
func baseAboutItem(b Base, r index.EntityResult) AboutItem {
	own := r
	own.EntityID = strings.TrimPrefix(r.EntityID, b.Name+":")
	own.Snippet = clippedLine(searchMarks.Replace(r.Snippet)) // its ids are named already
	it := aboutItem(b.RepoDir, own, func(g string) string { return baseLine(b.Name, g) })
	it.ID, it.Base, it.Title = r.EntityID, b.Name, r.Title
	return it
}

// fit cuts from the end until the text fits the budget: the titles, the linked
// lines, the cards, the file notes, then the answers. The questions, and what says nothing
// answers one, never leave.
func (p *AboutPack) fit() {
	for (len(p.Text())+3)/4 > p.Budget && p.cutOne() { // no product: a huge --budget would overflow
	}
}

// cutOne leaves out one line and counts it; false when nothing is left to cut.
func (p *AboutPack) cutOne() bool {
	if p.Omitted == nil {
		p.Omitted = map[string]int{}
	}
	switch {
	case len(p.Titles) > 0:
		p.Titles, p.Omitted["titles"] = p.Titles[:len(p.Titles)-1], p.Omitted["titles"]+1
	case len(p.Linked) > 0:
		p.Linked, p.Omitted["linked"] = p.Linked[:len(p.Linked)-1], p.Omitted["linked"]+1
	case len(p.Cards) > 0:
		p.Cards, p.Omitted["cards"] = p.Cards[:len(p.Cards)-1], p.Omitted["cards"]+1
	case len(p.Files) > 0:
		p.Files, p.Omitted["files"] = p.Files[:len(p.Files)-1], p.Omitted["files"]+1
	default:
		return p.cutAnswer()
	}
	return true
}

// cutAnswer leaves out the weakest answer: of a question covered in part
// first, then the one placed worst in its question.
func (p *AboutPack) cutAnswer() bool {
	worst := -1
	for q, a := range p.Questions {
		if len(a.Items) == 0 {
			continue
		}
		if worst < 0 {
			worst = q
			continue
		}
		w := p.Questions[worst]
		if a.Partial && !w.Partial || a.Partial == w.Partial && a.Items[len(a.Items)-1].pos >= w.Items[len(w.Items)-1].pos {
			worst = q
		}
	}
	if worst < 0 {
		return false
	}
	items := p.Questions[worst].Items
	id := items[len(items)-1].ID
	p.Questions[worst].Items = items[:len(items)-1]
	for q := range p.Questions { // no question points at a line that left
		p.Questions[q].Elsewhere = slices.DeleteFunc(p.Questions[q].Elsewhere, func(e string) bool { return e == id })
	}
	p.Omitted["answers"]++
	return true
}

// distinctLines is each text on one line, the repeated ones once.
func distinctLines(texts []string) []string {
	var out []string
	for _, t := range texts {
		if t = plainLine(t); !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// aboutSearch answers one question as cerne search does.
func aboutSearch(repoDir, dbPath, question string) (aboutFound, error) {
	alt, _ := ExpandWithGlossary(repoDir, question)
	group, err := currentGroup(dbPath, question, alt, aboutGroup)
	if err != nil {
		return aboutFound{}, err
	}
	group = slices.DeleteFunc(group, func(r index.EntityResult) bool { return !slices.Contains(aboutKinds, r.Kind) })
	answer, err := SearchLive(repoDir, dbPath, question, aboutListed, false)
	if err != nil {
		return aboutFound{}, err
	}
	group = group[:min(len(group), aboutItems)]
	partial := len(group) > 0 && !index.CoversQuery(group)
	if partial { // cut here, so what leaves competes for no place
		group = group[:min(len(group), aboutItemsPartial)]
	}
	opening, list, rest := answer.Shown(SummaryLines)
	return aboutFound{group, answer.Results, slices.Concat(opening, list, rest), partial}, nil
}

// aboutQuestions lists each document once, under the question that placed it
// best (the first on a tie), the questions covered only in part last.
func aboutQuestions(repoDir string, questions []string, found []aboutFound) []AboutQuestion {
	type place struct{ pos, question int }
	best := map[string]place{}
	for q, f := range found {
		for pos, r := range f.items {
			if cur, ok := best[r.EntityID]; !ok || pos < cur.pos {
				best[r.EntityID] = place{pos, q}
			}
		}
	}
	out := make([]AboutQuestion, len(questions))
	for q, f := range found {
		a := AboutQuestion{Question: questions[q], Items: []AboutItem{}, Unanswered: len(f.items) == 0, Partial: f.partial}
		for pos, r := range f.items {
			if best[r.EntityID].question != q {
				a.Elsewhere = append(a.Elsewhere, r.EntityID)
				continue
			}
			it := aboutItem(repoDir, r, plainLine)
			it.Question, it.pos = a.Question, pos
			a.Items = append(a.Items, it)
		}
		out[q] = a
	}
	slices.SortStableFunc(out, func(a, b AboutQuestion) int {
		switch {
		case a.Partial == b.Partial:
			return 0
		case a.Partial:
			return 1
		}
		return -1
	})
	return out
}

// searchMarks takes the match marks out of a search's snippet.
var searchMarks = strings.NewReplacer("«", "", "»", "")

// aboutItem is a search result as a line of the package: a note's gist, else
// the snippet. Never a body (D-0011). gist makes the note's gist a line; the
// snippet of a linked base comes with its ids named already.
func aboutItem(repoDir string, r index.EntityResult, gist func(string) string) AboutItem {
	it := AboutItem{ID: r.EntityID, Kind: r.Kind, Title: plainLine(r.Title), State: r.State,
		Summary: plainLine(searchMarks.Replace(r.Snippet))}
	if r.Kind != "note" {
		return it
	}
	if n, err := store.LoadNote(repoDir, r.EntityID); err == nil {
		if n.Gist != "" {
			it.Summary = gist(n.Gist)
		}
		it.Unreviewed = NoteUnreviewed(repoDir, n)
	}
	return it
}

// aboutCards is up to aboutCardMax delivered cards per question, each card
// once: the best of each question first, then the seconds, then the thirds. No
// epic. It fails open: with no cards read, the package goes on without them.
func aboutCards(repoDir string, found []aboutFound) []AboutCard {
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil
	}
	delivered := map[string]bool{}
	for _, f := range feats {
		delivered[f.ID] = (f.State == domain.StateImplemented || f.State == domain.StateDone) && !packageEpic(f.ID, feats)
	}
	events, _ := store.ReadEvents(repoDir) // none: the lines carry no measure
	facts, notes := newEventFacts(events), activeNotes(repoDir)
	taken := map[string]bool{}
	perQuestion := make([][]AboutCard, len(found))
	for q, f := range found {
		for _, r := range f.listed {
			if len(perQuestion[q]) == aboutCardMax {
				break
			}
			if !delivered[r.EntityID] || !r.HoldsMost() || taken[r.EntityID] {
				continue
			}
			if p, err := precedentIn(repoDir, r.EntityID, facts, notes); err == nil { // a card that cannot be read is no precedent
				taken[r.EntityID] = true
				perQuestion[q] = append(perQuestion[q], AboutCard{ID: p.ID, Line: plainLine(cardLine(p))})
			}
		}
	}
	return inTurns(perQuestion)
}

// inTurns joins the lines of each question: the first of each, then the
// seconds, and so on.
func inTurns[T any](perQuestion [][]T) (out []T) {
	for place, more := 0, true; more; place++ {
		more = false
		for _, lines := range perQuestion {
			if place < len(lines) {
				out, more = append(out, lines[place]), true
			}
		}
	}
	return out
}

// aboutTitles is up to aboutTitleMax lines per question of what the search
// shows and taken does not hold, the open cards first, each id once.
func aboutTitles(taken map[string]bool, found []aboutFound) []AboutTitle {
	perQuestion := make([][]AboutTitle, len(found))
	for q, f := range found {
		lines := slices.Clone(f.shown)
		slices.SortStableFunc(lines, func(a, b index.EntityResult) int { return openRank(a) - openRank(b) })
		for _, r := range lines {
			if len(perQuestion[q]) < aboutTitleMax && !taken[r.EntityID] {
				taken[r.EntityID] = true
				perQuestion[q] = append(perQuestion[q], AboutTitle{r.EntityID, r.Kind, r.State, plainLine(r.Title)})
			}
		}
	}
	return inTurns(perQuestion)
}

// openRank puts the cards still open (candidate, approved, in development)
// before the other lines.
func openRank(r index.EntityResult) int {
	switch domain.FeatureState(r.State) {
	case domain.StateCandidate, domain.StateApproved, domain.StateInDevelopment:
		if domain.IsFeatureID(r.EntityID) {
			return 0
		}
	}
	return 1
}

// packageEpic is an epic as the package leaves it out: an E- card, or a card
// with a child that is not a task. lint.IsEpic counts the tasks too.
func packageEpic(id string, all []store.Feature) bool {
	return domain.IsEpicID(id) || slices.ContainsFunc(all, func(c store.Feature) bool { return c.Parent == id && !domain.IsTaskID(c.ID) })
}

// Text is the package as `cerne context --about` prints it.
func (p AboutPack) Text() string {
	var b strings.Builder
	b.WriteString("what the base knows about these questions (read one: cerne show <id>)\n")
	for _, q := range p.Questions {
		q.write(&b)
	}
	p.writeFiles(&b)
	if len(p.Cards) > 0 {
		b.WriteString("\n## delivered cards like this (read one: cerne show <id>)\n")
		for _, c := range p.Cards {
			b.WriteString(c.Line + "\n")
		}
	}
	p.writeTitles(&b)
	p.writeLinked(&b)
	p.writeOmitted(&b)
	return b.String()
}

// writeFiles prints the block of the files given.
func (p AboutPack) writeFiles(b *strings.Builder) {
	if len(p.Files)+len(p.Covered) == 0 {
		return
	}
	b.WriteString("\n## notes on the files given\n")
	for _, it := range p.Files {
		b.WriteString(it.line() + "  · " + it.Why + "\n")
	}
	if n := len(p.Covered); n == 1 {
		b.WriteString("1 note on these files is covered by a check that fails before the push: --all lists it.\n")
	} else if n > 1 {
		fmt.Fprintf(b, "%d notes on these files are covered by a check that fails before the push: --all lists them.\n", n)
	}
}

// writeTitles prints the lines the search shows and the package does not carry.
func (p AboutPack) writeTitles(b *strings.Builder) {
	if len(p.Titles) == 0 {
		return
	}
	b.WriteString("\n## more the search shows, titles only (read one: cerne show <id>)\n")
	for _, x := range p.Titles {
		state := " "
		if x.State != "" {
			state = " [" + x.State + "] "
		}
		b.WriteString(x.ID + state + x.Title + "\n")
	}
}

// writeLinked prints the lines of the linked bases.
func (p AboutPack) writeLinked(b *strings.Builder) {
	if len(p.Linked)+len(p.LinkedNotices) == 0 {
		return
	}
	b.WriteString("\n## linked bases (the project's rule holds first; read one: cerne show <id>)\n")
	for _, it := range p.Linked {
		b.WriteString(it.line() + "  · " + it.Question)
		if it.Partial {
			b.WriteString(" (covered only in part)")
		}
		b.WriteString("\n")
	}
	for _, n := range p.LinkedNotices {
		b.WriteString(n + "\n")
	}
}

// omittedParts names each part the budget cuts, in the package's order.
var omittedParts = []struct{ key, one, many string }{
	{"answers", "answer", "answers"},
	{"files", "note on the files", "notes on the files"},
	{"cards", "delivered card", "delivered cards"},
	{"titles", "search title", "search titles"},
	{"linked", "linked base line", "linked base lines"},
}

// writeOmitted says what the budget cut and how to list it.
func (p AboutPack) writeOmitted(b *strings.Builder) {
	var parts []string
	for _, o := range omittedParts {
		switch n := p.Omitted[o.key]; {
		case n == 1:
			parts = append(parts, "1 "+o.one)
		case n > 1:
			parts = append(parts, fmt.Sprintf("%d %s", n, o.many))
		}
	}
	if len(parts) > 0 {
		b.WriteString("\nLeft out by --budget: " + strings.Join(parts, ", ") + ". List them: a higher --budget, or cerne search \"<question>\".\n")
	}
}

// write prints one question and its answers.
func (q AboutQuestion) write(b *strings.Builder) {
	b.WriteString("\n## " + q.Question)
	if q.Partial {
		b.WriteString("  (covered only in part)")
	}
	b.WriteString("\n")
	for _, it := range q.Items {
		b.WriteString(it.line() + "\n")
	}
	switch {
	case q.Unanswered:
		b.WriteString("No note, decision or runbook in force answers this question.\n")
	case len(q.Items) > 0:
	case len(q.Elsewhere) > 0:
		b.WriteString("Listed under another question: " + strings.Join(q.Elsewhere, ", ") + "\n")
	default:
		b.WriteString("Left out by --budget.\n")
	}
}

// line is the item as the package prints it.
func (it AboutItem) line() string {
	s := it.ID + "  " + it.Kind + "  " + it.Title
	if it.Unreviewed {
		s += UnreviewedMark
	}
	if it.Summary != "" {
		s += " — " + it.Summary
	}
	return s
}

// cardLine is a delivered card in one line: its id, state and title, then the
// measures taken of it (Precedent.Line says every one, taken or not).
func cardLine(p Precedent) string {
	var measures []string
	if p.Rework != nil {
		measures = append(measures, fmt.Sprintf("rework %d", p.Rework.Total))
	}
	if p.Critic != nil {
		measures = append(measures, fmt.Sprintf("critic majors %d", p.Critic.Majors))
	}
	if p.Rounds != nil {
		lost := 0
		for _, r := range p.Rounds {
			if r.Outcome == "loss" {
				lost++
			}
		}
		measures = append(measures, fmt.Sprintf("rounds lost %d", lost))
	}
	line := p.ID + " [" + p.State + "] " + cutText(p.Title, precedentCut)
	if len(measures) > 0 {
		line += " — " + strings.Join(measures, " · ")
	}
	return line
}
