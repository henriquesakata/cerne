package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// precedentCut is the length a package line cuts each text at (F-0696).
const precedentCut = 160

// PrecedentRound is one Gauntlet round of a delivered card: its outcome (win,
// loss, tie, "" unread) and the judge's sentence, whole.
type PrecedentRound struct {
	N       int    `json:"n"`
	Outcome string `json:"outcome"`
	Judge   string `json:"judge,omitempty"`
}

// Precedent is what a delivered card went through, read from the backend only
// (events, the cost anchor, the result, the notes): no transcript, no prompt
// (N-0191). A field the backend does not hold is nil, never zero; texts are
// whole — the package cuts them at precedentCut where it prints (F-0696).
type Precedent struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Level string `json:"level,omitempty"`
	State string `json:"state"`
	// Why is what made the package pick it (a shared path or component); "" from PrecedentOf.
	Why    string                `json:"why,omitempty"`
	Rework *CostRework           `json:"rework"`
	Critic *CostCritic           `json:"critic"`
	Passes []gauntlet.CriticPass `json:"critic_passes,omitempty"`
	Rounds []PrecedentRound      `json:"rounds"`
	// CerneFailures counts the cerne commands that failed, by class, from the
	// cost anchor; nil when the anchor carries no such measure.
	CerneFailures map[string]int `json:"cerne_failures"`
	// Notes are the active notes that --informs the card: what the learnings triage kept.
	Notes []ContextRef `json:"notes,omitempty"`
}

// PrecedentOf is the experience of the delivered card id. A card with no cost
// anchor still carries what its events and result hold.
func PrecedentOf(repoDir, id string) (Precedent, error) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return Precedent{}, err
	}
	return precedentIn(repoDir, id, newEventFacts(events), activeNotes(repoDir))
}

// activeNotes are the active notes of the backend; none when they cannot be read.
func activeNotes(repoDir string) []store.Note {
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(notes, func(n store.Note) bool { return n.State != domain.NoteActive })
}

// precedentIn is PrecedentOf from the events folded and the notes loaded once,
// so the index reads them once for every card it indexes (F-0697).
func precedentIn(repoDir, id string, facts eventFacts, notes []store.Note) (Precedent, error) {
	d, err := featureCostIn(repoDir, id, facts)
	if errors.Is(err, ErrNoCostStamped) {
		d, err = unstampedIn(repoDir, id, facts)
	}
	if err != nil {
		return Precedent{}, err
	}
	p := Precedent{ID: d.ID, Title: d.Title, Level: d.Level, State: string(d.State), Rework: d.Rework, Critic: d.Critic, Passes: d.CriticPasses}
	if d.Report.Cerne != nil {
		p.CerneFailures = d.Report.Cerne.FailedByClass
		if p.CerneFailures == nil {
			p.CerneFailures = map[string]int{}
		}
	}
	body, _ := os.ReadFile(FeatureDocPath(repoDir, id, "result.md"))
	judges := lint.GauntletRoundJudges(body)
	for _, r := range d.RoundList {
		p.Rounds = append(p.Rounds, PrecedentRound{N: r.N, Outcome: r.Outcome, Judge: judges[r.N]})
	}
	p.Notes = informing(notes, id)
	return p, nil
}

// informing are the notes that --informs the card id.
func informing(notes []store.Note, id string) []ContextRef {
	var out []ContextRef
	for _, n := range notes {
		if slices.Contains(n.Informs, id) {
			out = append(out, ContextRef{ID: n.ID, Title: n.Title})
		}
	}
	return out
}

// unstampedDetail is the part of FeatureCost that needs no cost anchor.
func unstampedIn(repoDir, id string, facts eventFacts) (CostDetail, error) {
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return CostDetail{}, err
	}
	d := CostDetail{CostFeature: CostFeature{ID: id, Title: f.Title, State: f.State}}
	if spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md")); err == nil {
		d.Level, _ = doccheck.SpecLevel(spec)
	}
	if body, err := os.ReadFile(FeatureDocPath(repoDir, id, "result.md")); err == nil {
		d.RoundList = lint.GauntletRoundList(body)
	}
	d.Critic, d.CriticPasses = criticOf(facts.passes[id]), facts.passes[id]
	d.Rework = costReworkOf(facts.rework[id])
	return d, nil
}

// cutText cuts s at n characters, marking the cut; n <= 0 keeps it whole.
func cutText(s string, n int) string {
	if r := []rune(strings.Join(strings.Fields(s), " ")); n > 0 && len(r) > n {
		return string(r[:n-1]) + "…"
	} else {
		return string(r)
	}
}

// precedentMax caps the precedents of a package (F-0696).
const precedentMax = 3

// precedentPick is a delivered card chosen as a precedent and why: the shared
// cited paths, else the shared components.
type precedentPick struct {
	f   store.Feature
	why string
}

// cardTraits is what the choice of precedents asks of the delivered card id:
// the files its spec and plan cite, and whether it holds a lesson.
func cardTraits(facts eventFacts, id string, docs map[string]string) index.Card {
	return index.Card{
		Paths: citedPaths(docs["spec"] + "\n" + docs["plan"]),
		Lesson: slices.ContainsFunc(facts.passes[id], func(p gauntlet.CriticPass) bool { return p.Majors > 0 }) ||
			facts.rework[id] != nil && facts.rework[id].Total() > 0 ||
			slices.ContainsFunc(lint.GauntletRoundList([]byte(docs["result"])), func(r lint.RoundOutcome) bool { return r.Outcome == "loss" }),
	}
}

// traitsByDocs reads cardTraits from the documents of each card asked for: what
// answers for a card the index lacks. The events are read once.
func traitsByDocs(repoDir string) func(id string) index.Card {
	// fail open: with no events, no card has a lesson and the order is the old one
	events, _ := store.ReadEvents(repoDir)
	facts := newEventFacts(events)
	return func(id string) index.Card { return cardTraits(facts, id, realDocs(repoDir, id)) }
}

// pickPrecedents chooses among feats up to precedentMax delivered cards
// (implemented or done, never an epic or the card itself) like the card id. A
// card with a lesson — a critic major, a lost Gauntlet round or rework — comes
// before a clean one (round 1 of F-0696: clean precedents warned of nothing);
// inside each group, the most cited paths in common, then the most components in
// common, then the newest. A card sharing neither is no precedent.
func pickPrecedents(feats []store.Feature, id string, specPaths, components []string, traits func(id string) index.Card) []precedentPick {
	parents := map[string]bool{}
	for _, f := range feats {
		parents[f.Parent] = true
	}
	type scored struct {
		precedentPick
		lesson       bool
		paths, comps int
	}
	var cands []scored
	for _, f := range feats {
		if f.ID == id || parents[f.ID] || f.State != domain.StateImplemented && f.State != domain.StateDone {
			continue
		}
		card := traits(f.ID)
		sharedP, sharedC := shared(card.Paths, specPaths), shared(f.Components, components)
		if len(sharedP)+len(sharedC) == 0 {
			continue
		}
		slices.Sort(sharedC)
		why := strings.Join(sharedC, ", ")
		if len(sharedP) > 0 {
			why = strings.Join(sharedP, ", ")
		}
		cands = append(cands, scored{precedentPick{f, why}, card.Lesson, len(sharedP), len(sharedC)})
	}
	slices.SortFunc(cands, func(a, b scored) int {
		if a.lesson != b.lesson {
			if a.lesson {
				return -1
			}
			return 1
		}
		return cmp.Or(b.paths-a.paths, b.comps-a.comps, b.f.UpdatedAt.Compare(a.f.UpdatedAt), strings.Compare(b.f.ID, a.f.ID))
	})
	var out []precedentPick
	for _, c := range cands[:min(len(cands), precedentMax)] {
		out = append(out, c.precedentPick)
	}
	return out
}

// shared are the items of a that b also has, in the order of a.
func shared(a, b []string) []string {
	var out []string
	for _, x := range a {
		if slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// precedentsOf is the precedents of task t: none for an epic. The search index
// answers what it asks of every delivered card (F-0800); without one that has
// them all, their documents do. The notes are always the ones of now.
func precedentsOf(repoDir string, t task) []Precedent {
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil || slices.ContainsFunc(feats, func(f store.Feature) bool { return f.Parent == t.f.ID }) {
		return nil // fail open: the package goes on without precedents
	}
	dbPath := project.IndexPathForRepo(repoDir)
	cards, _ := index.Cards(dbPath)
	byDocs := sync.OnceValue(func() func(string) index.Card { return traitsByDocs(repoDir) })
	traits := func(id string) index.Card {
		if c, ok := cards[id]; ok {
			return c
		}
		return byDocs()(id) // no index, or a delivery it has not seen
	}
	picks := pickPrecedents(feats, t.f.ID, citedPaths(t.docs["spec"]+"\n"+t.docs["plan"]), t.f.Components, traits)
	ids := make([]string, len(picks))
	for i, pk := range picks {
		ids[i] = pk.f.ID
	}
	stored, notes := index.Precedents(dbPath, ids), activeNotes(repoDir)
	var out []Precedent
	for _, pk := range picks {
		var p Precedent
		if json.Unmarshal(stored[pk.f.ID], &p) == nil {
			p.Notes = informing(notes, pk.f.ID)
		} else if p, err = PrecedentOf(repoDir, pk.f.ID); err != nil { // fail open: a card that cannot be read is no precedent
			continue
		}
		p.Why = pk.why
		out = append(out, p)
	}
	return out
}

const notMeasured = "not measured"

// text is the precedent as `cerne context` prints it: every text cut at
// precedentCut, every absent measure "not measured", never zero.
func (p Precedent) text() string { return p.render(precedentCut) }

// render is text with every text cut at cut characters; 0 keeps them whole.
func (p Precedent) render(cut int) string {
	var b strings.Builder
	head := fmt.Sprintf("%s  [%s]  %s", p.ID, p.State, cutText(p.Title, cut))
	if p.Level != "" {
		head += "  · " + p.Level
	}
	if p.Why != "" {
		head += "  · same " + cutText(p.Why, cut)
	}
	b.WriteString(head + "\n")
	b.WriteString("  rework: " + p.reworkText() + "\n")
	if p.Critic == nil {
		b.WriteString("  critic: " + notMeasured + "\n")
	} else {
		fmt.Fprintf(&b, "  critic: %d passes, %d majors\n", p.Critic.Passes, p.Critic.Majors)
		for _, ps := range p.Passes {
			fmt.Fprintf(&b, "    pass %d: %d majors\n", ps.N, ps.Majors)
			for _, d := range []struct {
				what  string
				texts []string
			}{{"fixed", ps.Fixed}, {"refuted", ps.Refuted}, {"limit", ps.Limits}} {
				for _, t := range d.texts {
					fmt.Fprintf(&b, "      %s: %s\n", d.what, cutText(t, cut))
				}
			}
		}
	}
	if p.Rounds == nil {
		b.WriteString("  gauntlet: " + notMeasured + "\n")
	}
	for _, r := range p.Rounds {
		line := fmt.Sprintf("  gauntlet round %d: %s", r.N, cmpOr(r.Outcome, "unread"))
		if r.Outcome == "loss" && r.Judge != "" {
			line += " — \"" + cutText(r.Judge, cut) + "\""
		}
		b.WriteString(line + "\n")
	}
	switch {
	case p.CerneFailures == nil:
		b.WriteString("  cerne failures: " + notMeasured + "\n")
	case len(p.CerneFailures) == 0:
		b.WriteString("  cerne failures: none\n")
	default:
		var parts []string
		for _, c := range slices.Sorted(maps.Keys(p.CerneFailures)) {
			parts = append(parts, fmt.Sprintf("%s %d", c, p.CerneFailures[c]))
		}
		b.WriteString("  cerne failures by class: " + strings.Join(parts, ", ") + "\n")
	}
	for _, n := range p.Notes {
		fmt.Fprintf(&b, "  note: %s  %s\n", n.ID, cutText(n.Title, cut))
	}
	return b.String()
}

func (p Precedent) reworkText() string {
	if p.Rework == nil {
		return notMeasured
	}
	amend := 0
	for _, n := range p.Rework.Amendments {
		amend += n
	}
	return fmt.Sprintf("%d (amendments %d, reverts %d, renewed approvals %d)", p.Rework.Total, amend, p.Rework.Reverts, p.Rework.Renewed)
}

// TaskPrecedents is the precedents of task id, what a binding point prints.
func TaskPrecedents(repoDir, id string) ([]Precedent, error) {
	t, err := loadTask(repoDir, id)
	if err != nil {
		return nil, err
	}
	return precedentsOf(repoDir, t), nil
}

// Line is the precedent in one line: its id and title, the rework, the
// critic's majors and the Gauntlet rounds lost.
func (p Precedent) Line() string {
	rework, critic, rounds := notMeasured, notMeasured, notMeasured
	if p.Rework != nil {
		rework = fmt.Sprint(p.Rework.Total)
	}
	if p.Critic != nil {
		critic = fmt.Sprint(p.Critic.Majors)
	}
	if p.Rounds != nil {
		lost := 0
		for _, r := range p.Rounds {
			if r.Outcome == "loss" {
				lost++
			}
		}
		rounds = fmt.Sprint(lost)
	}
	return fmt.Sprintf("%s  %s — rework %s · critic majors %s · rounds lost %s", p.ID, cutText(p.Title, precedentCut), rework, critic, rounds)
}
