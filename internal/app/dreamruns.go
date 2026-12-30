package app

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/store"
)

// The one reader of the dreaming passes (F-0731), for the three screens: the
// backend's event log, its proposal queue and the works that carried the cost.
// What an older event does not have is not measured, never zero.

// The types of a pass.
const (
	dreamOfSessions = "sessions"
	dreamOfNotes    = "notes"
	dreamOfLessons  = "lessons"   // the page of one component (F-0752)
	dreamOfDue      = "notes_due" // the short pass over the notes (F-0801)
)

// The states of a pass's cost.
const (
	dreamMeasured   = "measured"
	dreamShared     = "shared" // on a work that was open before the pass
	dreamOnCard     = "card"   // on the card the session was bound to
	dreamUnmeasured = "unmeasured"
)

// DreamCost is where a pass's cost is and, when it is its own and was
// measured, how much.
type DreamCost struct {
	State    string  `json:"state"`
	On       string  `json:"on,omitempty"` // the work or card that carries it
	Reason   string  `json:"reason,omitempty"`
	Model    string  `json:"model,omitempty"` // API mode
	Weighted float64 `json:"weighted"`
	OldSum   bool    `json:"old_sum,omitempty"` // a work with no split by model (F-0776)
	Tokens   int64   `json:"tokens"`
}

// DreamPassRun is one pass, its collections added up.
type DreamPassRun struct {
	At       time.Time      `json:"at"`
	Type     string         `json:"type"`
	Version  string         `json:"version"` // "" not recorded
	Mode     string         `json:"mode"`
	Read     int            `json:"read"` // sessions, or active notes
	Received int            `json:"received"`
	Queued   int            `json:"queued"` // into the project's queue
	Personal int            `json:"personal"`
	Dropped  map[string]int `json:"dropped"`
	Accepted int            `json:"accepted"`
	Rejected int            `json:"rejected"`
	Open     int            `json:"open"`
	Cost     DreamCost      `json:"cost"`
}

// DreamRate is what was decided of one kind of proposal. Rate is null under
// dreamRateMin decided.
type DreamRate struct {
	Kind     string   `json:"kind"`
	Accepted int      `json:"accepted"`
	Rejected int      `json:"rejected"`
	Open     int      `json:"open"`
	Rate     *float64 `json:"rate"`
}

const dreamRateMin = 5

// DreamReason is why a person rejected one proposal.
type DreamReason struct {
	N      int    `json:"n"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

// DreamReport is the passes of a period.
type DreamReport struct {
	Passes  []DreamPassRun `json:"passes"` // newest first
	Rates   []DreamRate    `json:"rates"`
	Reasons []DreamReason  `json:"reasons"`
	// CostOldSum: PerAccepted adds a pass whose work has no split by model,
	// whose stored number is by the flat weights (F-0776).
	CostOldSum bool `json:"cost_old_sum,omitempty"`
	// Unpriced are the API passes' models with no weights (F-0776).
	Unpriced []string `json:"models_without_weights,omitempty"`
	// PerAccepted is the weighted cost of the measured passes divided by their
	// accepted proposals; CostLeftOut is how many passes are not in it.
	PerAccepted *float64 `json:"per_accepted"`
	CostLeftOut int      `json:"cost_left_out"`
}

// DreamResult is what the proposals accepted in a period did to the notes.
type DreamResult struct {
	Retired      int `json:"retired"`
	Merged       int `json:"merged"` // notes that left by a merge
	MergedInto   int `json:"merged_into"`
	Shortened    int `json:"shortened"`
	Errata       int `json:"errata"`
	New          int `json:"new"`
	Instructions int `json:"instructions"`
	// The active text of the accepts that recorded it; Unsized did not.
	CharsBefore int `json:"chars_before"`
	CharsAfter  int `json:"chars_after"`
	Unsized     int `json:"unsized"`
	// The cards that answered, after the accept, about a note it created or
	// rewrote. Answered is false while none did.
	Answered bool `json:"answered"`
	Helped   int  `json:"helped"`
	Noise    int  `json:"noise"`
	// The notes that changed place (F-0732), and on how many cards they helped
	// or were noise before and after that accept. MovedAnswered is false while
	// no card answered after it.
	Moved             int  `json:"moved"`
	MovedBeforeHelped int  `json:"moved_before_helped"`
	MovedBeforeNoise  int  `json:"moved_before_noise"`
	MovedAfterHelped  int  `json:"moved_after_helped"`
	MovedAfterNoise   int  `json:"moved_after_noise"`
	MovedAnswered     bool `json:"moved_answered"`
	// The runbooks it created (F-0734) and their runs since: a run that
	// stopped failed, one closed done with no stop succeeded.
	Runbooks   int `json:"runbooks"`
	Runs       int `json:"runs"`
	RunsOK     int `json:"runs_ok"`
	RunsFailed int `json:"runs_failed"`
	// The contradictions the passes over the notes queued (F-0735), and what a
	// person did with them: chose a side, or said both hold.
	Conflicts         int `json:"conflicts"`
	ConflictsResolved int `json:"conflicts_resolved"`
	ConflictsRejected int `json:"conflicts_rejected"`
	// The cards the accepted checks opened (F-0736), the ones delivered, and
	// the retirements as in-code of a note after its check was delivered:
	// nothing says the check is why the note left.
	Checks            int `json:"checks"`
	ChecksDone        int `json:"checks_done"`
	RetiredAfterCheck int `json:"retired_after_check"`
}

// dreamCollections is the collections of one pass, oldest first.
type dreamCollections []domain.Event

func (c dreamCollections) kind() string {
	switch c[0].Type {
	case "dream.notes_ingested":
		return dreamOfNotes
	case "dream.lessons_ingested":
		return dreamOfLessons
	}
	return dreamOfSessions
}

// dreamGroups is the passes of the log, oldest first: a collection of the pass
// over the notes repeats its "pass"; any other event is a pass of its own.
func dreamGroups(events []domain.Event) []dreamCollections {
	var ingests []domain.Event
	for _, e := range events {
		if e.Type == "dream.ingested" || e.Type == "dream.notes_ingested" || e.Type == "dream.lessons_ingested" {
			ingests = append(ingests, e)
		}
	}
	slices.SortStableFunc(ingests, func(a, b domain.Event) int { return a.At.Compare(b.At) })
	var out []dreamCollections
	at := map[string]int{}
	for _, e := range ingests {
		if pass := e.Payload["pass"]; pass != "" {
			if i, ok := at[pass]; ok {
				out[i] = append(out[i], e)
				continue
			}
			at[pass] = len(out)
		}
		out = append(out, dreamCollections{e})
	}
	return out
}

func payloadInt(e domain.Event, key string) int {
	n, _ := strconv.Atoi(e.Payload[key])
	return n
}

// run is the counts of the collections. Each one reads the whole answer again,
// so only the queued ones add up and the rest is the last's, less what it only
// found already queued by the earlier ones.
func (c dreamCollections) run() DreamPassRun {
	first, last := c[0], c[len(c)-1]
	r := DreamPassRun{At: first.At, Type: c.kind(), Version: last.Payload["version"], Mode: last.Payload["mode"],
		Read: payloadInt(last, "read") + payloadInt(last, "notes"), Dropped: map[string]int{}}
	if last.Payload["due"] == "true" { // its proposals and its marks are the notes'
		r.Type = dreamOfDue
	}
	earlier := 0
	for _, e := range c[:len(c)-1] {
		earlier += payloadInt(e, "accepted")
	}
	for _, e := range c {
		r.Queued += payloadInt(e, "accepted")
	}
	r.Received = payloadInt(last, "received")
	r.Personal = payloadInt(last, "personal")
	for _, part := range strings.Split(last.Payload["dropped"], ", ") {
		reason, n, ok := strings.Cut(part, ": ")
		count, err := strconv.Atoi(n)
		if !ok || err != nil {
			continue
		}
		if reason == DreamDropAlready {
			count -= earlier
		}
		if count > 0 {
			r.Dropped[reason] += count
		}
	}
	return r
}

// apiCost is the cost of a pass an API answered, from its own event.
func apiCost(p *cost.Pricer, e domain.Event) (DreamCost, bool) {
	if mode := e.Payload["mode"]; mode == "" || mode == string(llm.ModeDelegation) {
		return DreamCost{}, false
	}
	c := cost.Counters{Input: int64(payloadInt(e, "input_tokens")), Output: int64(payloadInt(e, "output_tokens"))}
	if c == (cost.Counters{}) {
		return DreamCost{State: dreamUnmeasured, Reason: e.Payload["unmeasured"]}, true
	}
	return DreamCost{State: dreamMeasured, Model: e.Payload["model"], Weighted: p.Weigh(e.Payload["model"], c), OldSum: p.IsFlat(), Tokens: c.Input + c.Output}, true
}

func (c dreamCollections) cost(repoDir string, p *cost.Pricer) DreamCost {
	last := c[len(c)-1]
	if got, ok := apiCost(p, last); ok {
		return got
	}
	on := last.Payload["work"]
	switch {
	case on == "":
		return DreamCost{State: dreamUnmeasured}
	case domain.IsFeatureID(on):
		return DreamCost{State: dreamOnCard, On: on}
	}
	w, err := store.LoadWork(repoDir, on)
	switch {
	case err != nil:
		return DreamCost{State: dreamUnmeasured, On: on, Reason: err.Error()}
	case !costStaysOnWork(w):
		i := slices.IndexFunc(w.Refs, domain.IsFeatureID)
		return DreamCost{State: dreamOnCard, On: w.Refs[i]}
	case last.Payload["shared"] == "true":
		return DreamCost{State: dreamShared, On: on}
	case w.Cost == nil && w.State != domain.WorkActive:
		return DreamCost{State: dreamUnmeasured, On: on, Reason: on + " was closed with no cost recorded"}
	case w.Cost == nil:
		return DreamCost{State: dreamUnmeasured, On: on, Reason: on + " is still open"}
	case w.Cost.Unmeasured != "":
		return DreamCost{State: dreamUnmeasured, On: on, Reason: w.Cost.Unmeasured}
	}
	weighted, _, old := workWeighted(p, w.Cost)
	return DreamCost{State: dreamMeasured, On: on, Weighted: weighted, OldSum: old,
		Tokens: w.Cost.Input + w.Cost.CacheCreation + w.Cost.CacheRead + w.Cost.Output}
}

// ownWork is the work the pass was opened on, "" when it has none of its own.
func (c dreamCollections) ownWork() string {
	if last := c[len(c)-1]; last.Payload["shared"] != "true" {
		return last.Payload["work"]
	}
	return ""
}

// dreamCharged is, per work opened for passes, the index of the one that shows
// its cost: the latest, so a work redone or collected again is charged once.
func dreamCharged(groups []dreamCollections) map[string]int {
	out := map[string]int{}
	for i, c := range groups {
		if w := c.ownWork(); w != "" {
			out[w] = i
		}
	}
	return out
}

// dreamProposalPass is, per proposal of the queue, the index in groups of the
// pass that queued it: the collection whose "created_at" it carries, else, for
// the older events, the first one of its type recorded at or after it.
func dreamProposalPass(groups []dreamCollections, queue []store.DreamProposal) map[int]int {
	exact := map[string]int{}
	for i, c := range groups {
		for _, e := range c {
			if at, err := time.Parse(time.RFC3339Nano, e.Payload["created_at"]); err == nil {
				exact[c.kind()+at.UTC().Format(time.RFC3339Nano)] = i
			}
		}
	}
	out := map[int]int{}
	for _, p := range queue {
		kind := dreamOfSessions
		if p.From == store.DreamFromNotes {
			kind = dreamOfNotes
		} else if p.Kind == dreamKindLessons {
			kind = dreamOfLessons
		}
		if i, ok := exact[kind+p.CreatedAt.UTC().Format(time.RFC3339Nano)]; ok {
			out[p.N] = i
			continue
		}
		for i, c := range groups { // oldest first
			if c.kind() == kind && c[0].Payload["created_at"] == "" && !c[0].At.Before(p.CreatedAt) {
				out[p.N] = i
				break
			}
		}
	}
	return out
}

// DreamOrigin says that an accepted proposal of the dreaming opened a card
// (B-0171), and on which work its pass ran, when that is known.
type DreamOrigin struct {
	Work      string `json:"work,omitempty"`
	WorkTitle string `json:"work_title,omitempty"`
}

// DreamOriginOf is the origin of card id, nil when no proposal opened it.
func DreamOriginOf(repoDir, id string) (*DreamOrigin, error) {
	accepts, err := store.ReadEventsOfType(repoDir, "dream.accepted")
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(accepts, func(e domain.Event) bool { return e.EntityID == id && e.Payload["kind"] == dreamKindCheck })
	if i < 0 {
		return nil, nil
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	queue, err := store.LoadDreamProposals(repoDir)
	if err != nil {
		return nil, err
	}
	groups := dreamGroups(events)
	pass, ok := dreamProposalPass(groups, queue)[payloadInt(accepts[i], "dream_proposal")]
	if !ok {
		return &DreamOrigin{}, nil
	}
	c := groups[pass]
	on := c[len(c)-1].Payload["work"]
	if !strings.HasPrefix(on, "W-") {
		return &DreamOrigin{}, nil // no work, or the card the session was bound to
	}
	w, err := store.LoadWork(repoDir, on)
	if err != nil {
		return &DreamOrigin{Work: on}, nil // the id still says which pass it was
	}
	return &DreamOrigin{Work: on, WorkTitle: w.Title}, nil
}

// decisions counts what the queue says of the proposals of pass i on r and on
// the report's rates and reasons.
func (rep *DreamReport) decisions(r *DreamPassRun, i int, queue []store.DreamProposal, passOf map[int]int) {
	for _, p := range queue {
		if at, ok := passOf[p.N]; !ok || at != i {
			continue
		}
		j := slices.IndexFunc(rep.Rates, func(x DreamRate) bool { return x.Kind == p.Kind })
		if j < 0 {
			j = len(rep.Rates)
			rep.Rates = append(rep.Rates, DreamRate{Kind: p.Kind})
		}
		switch p.Status {
		case store.DreamAccepted:
			r.Accepted++
			rep.Rates[j].Accepted++
		case store.DreamRejected:
			r.Rejected++
			rep.Rates[j].Rejected++
			if p.RejectReason != "" {
				rep.Reasons = append(rep.Reasons, DreamReason{N: p.N, Kind: p.Kind, Reason: p.RejectReason})
			}
		default:
			r.Open++
			rep.Rates[j].Open++
		}
	}
}

// DreamPasses is the passes that ran in [since, until), with what a person
// decided of their proposals and what they cost. The personal proposals live
// in each machine's cache: only their count is known.
func DreamPasses(repoDir string, events []domain.Event, since, until time.Time) (DreamReport, error) {
	rep := DreamReport{Passes: []DreamPassRun{}, Rates: []DreamRate{}, Reasons: []DreamReason{}}
	groups := dreamGroups(events)
	queue, err := store.LoadDreamProposals(repoDir)
	if err != nil {
		return rep, err
	}
	passOf := dreamProposalPass(groups, queue)
	charged := dreamCharged(groups)
	inPeriod := func(i int) bool { return !groups[i][0].At.Before(since) && groups[i][0].At.Before(until) }
	spent, accepted := 0.0, 0
	pricer := NewPricer()
	pricer = sumBy(pricer, slices.ContainsFunc(groups, func(c dreamCollections) bool {
		at := c[0].At
		return !at.Before(since) && at.Before(until) && c.cost(repoDir, pricer).OldSum
	}))
	for i, c := range groups {
		if !inPeriod(i) {
			continue
		}
		r := c.run()
		rep.decisions(&r, i, queue, passOf)
		r.Cost = c.cost(repoDir, pricer)
		owner, twice := charged[c.ownWork()]
		switch twice = twice && owner != i && r.Cost.State == dreamMeasured; {
		case twice:
			// its accepts are paid by the work, so they count when it does
			r.Cost = DreamCost{State: dreamShared, On: r.Cost.On}
			if inPeriod(owner) {
				accepted += r.Accepted
			} else {
				rep.CostLeftOut++
			}
		case r.Cost.State == dreamMeasured:
			spent, accepted = spent+r.Cost.Weighted, accepted+r.Accepted
			rep.CostOldSum = rep.CostOldSum || r.Cost.OldSum
		default:
			rep.CostLeftOut++
		}
		rep.Passes = append(rep.Passes, r)
	}
	rep.Unpriced = pricer.Unpriced()
	slices.Reverse(rep.Passes)
	for i := range rep.Rates {
		if x := &rep.Rates[i]; x.Accepted+x.Rejected >= dreamRateMin {
			x.Rate = floatp(float64(x.Accepted) / float64(x.Accepted+x.Rejected))
		}
	}
	slices.SortFunc(rep.Rates, func(a, b DreamRate) int { return cmp.Compare(a.Kind, b.Kind) })
	slices.SortFunc(rep.Reasons, func(a, b DreamReason) int { return cmp.Compare(a.N, b.N) })
	if accepted > 0 {
		rep.PerAccepted = floatp(spent / float64(accepted))
	}
	return rep, nil
}

// DreamResultOf is what the accepts of [since, until) did, nil with none.
func DreamResultOf(events []domain.Event, since, until time.Time) *DreamResult {
	var r DreamResult
	written := map[string]time.Time{}  // note created or rewritten -> its first accept
	moved := map[string]time.Time{}    // note that changed place -> its first accept
	runbooks := map[string]time.Time{} // runbook the dreaming created -> its accept
	found := false
	cardNote := map[string]string{}     // card of a check -> its note
	delivered := map[string]time.Time{} // note -> when a card of its check was first accepted
	done := map[string]bool{}           // the cards of a check accepted in the period
	heirs := noteHeirs(events)
	for _, e := range slices.SortedStableFunc(slices.Values(events), func(a, b domain.Event) int { return a.At.Compare(b.At) }) {
		if e.Type == "dream.accepted" && e.Payload["kind"] == dreamKindCheck {
			cardNote[e.EntityID] = e.Payload["target"]
		}
		note, mine := cardNote[e.EntityID]
		if e.Type != "feature.accepted" || !mine || !e.At.Before(until) {
			continue
		}
		for _, id := range heirs(note) {
			if _, ok := delivered[id]; !ok {
				delivered[id] = e.At
			}
		}
		if !e.At.Before(since) {
			done[e.EntityID] = true
		}
	}
	for _, e := range events {
		if e.At.Before(since) || !e.At.Before(until) {
			continue
		}
		switch {
		case e.Type == "dream.notes_ingested" && payloadInt(e, "conflicts") > 0:
			r.Conflicts += payloadInt(e, "conflicts")
			found = true
		case e.Type == "dream.rejected" && e.Payload["kind"] == dreamKindConflict:
			r.ConflictsRejected++
			found = true
		}
		if e.Type != "dream.accepted" || e.Payload["kind"] == dreamKindLessons { // it changes no note
			continue
		}
		found = true
		kind := e.Payload["kind"]
		switch kind {
		case "retire":
			r.Retired++
			if at, ok := delivered[e.Payload["target"]]; ok && e.Payload["why"] == dreamWhyInCode && at.Before(e.At) {
				r.RetiredAfterCheck++
			}
		case "merge":
			r.Merged += len(strings.Split(e.Payload["target"], ","))
			r.MergedInto++
		case "supersede":
			r.Shortened++
		case "errata":
			if strings.HasPrefix(e.EntityID, "RB-") {
				continue // of a runbook (F-0734): no note was corrected
			}
			r.Errata++
		case "new":
			r.New++
		case "instruction":
			r.Instructions++
			continue // no note, no text
		case dreamKindRunbook:
			r.Runbooks++
			runbooks[e.EntityID] = e.At
		case dreamKindConflict:
			r.ConflictsResolved++
			if !strings.HasPrefix(e.EntityID, "N-") {
				continue // a decision or a file lost: no note changed
			}
		case dreamKindCheck: // a card was opened: no note changed
			r.Checks++
			continue
		case dreamKindTrigger: // the text stays: no size
			if at, ok := moved[e.EntityID]; !ok || e.At.Before(at) {
				moved[e.EntityID] = e.At
			}
			continue
		}
		if _, sized := e.Payload["chars_before"]; sized {
			r.CharsBefore += payloadInt(e, "chars_before")
			r.CharsAfter += payloadInt(e, "chars_after")
		} else {
			r.Unsized++
		}
		note := e.EntityID
		if kind == dreamKindRunbook {
			note = e.Payload["note"] // "" when the note left, or there was none
		}
		made := []string{note}
		if _, also, ok := strings.Cut(e.Payload["created"], ","); ok {
			made = append(made, also) // "each in its case" writes two (F-0740)
		}
		for _, note := range made {
			if at, ok := written[note]; note != "" && kind != "retire" && (!ok || e.At.Before(at)) {
				written[note] = e.At
			}
		}
	}
	r.ChecksDone = len(done)
	if !found && len(done) == 0 {
		return nil
	}
	r.Helped, r.Noise = answersAbout(events, written, true)
	r.Answered = r.Helped+r.Noise > 0
	r.Runs, r.RunsOK, r.RunsFailed = runsOf(events, runbooks)
	r.Moved = len(moved)
	r.MovedBeforeHelped, r.MovedBeforeNoise = answersAbout(events, moved, false)
	r.MovedAfterHelped, r.MovedAfterNoise = answersAbout(events, moved, true)
	r.MovedAnswered = r.MovedAfterHelped+r.MovedAfterNoise > 0
	return &r
}

// runsOf counts the runs of the runbooks of at opened after each one's time.
// A run that stopped failed; one closed done with no stop succeeded; the rest
// (open, abandoned) is neither.
func runsOf(events []domain.Event, at map[string]time.Time) (runs, ok, failed int) {
	stopped := map[string]bool{} // run -> whether a step stopped it
	done := map[string]bool{}
	for _, e := range events {
		switch e.Type {
		case "work.started":
			if since, mine := at[e.Payload["runbook"]]; mine && e.At.After(since) {
				stopped[e.EntityID] = false
			}
		case "run.step":
			if _, mine := stopped[e.EntityID]; mine && e.Payload["state"] == RunPare {
				stopped[e.EntityID] = true
			}
		case "work.done":
			done[e.EntityID] = true
		}
	}
	for id, pare := range stopped {
		switch {
		case pare:
			failed++
		case done[id]:
			ok++
		}
	}
	return len(stopped), ok, failed
}

// answersAbout is on how many cards the notes of at helped and were noise, by
// the answers given after each one's time, or before it.
func answersAbout(events []domain.Event, at map[string]time.Time, after bool) (nHelped, nNoise int) {
	helped, noise := map[string]bool{}, map[string]bool{}
	for _, note := range slices.Sorted(maps.Keys(at)) {
		var side []domain.Event
		for _, e := range events {
			if e.Type == eventNoteFeedback && e.At.After(at[note]) == after {
				side = append(side, e)
			}
		}
		c := countCards(cardAnswers(side))[note]
		for _, card := range c.HelpedCards {
			helped[card] = true
		}
		for _, card := range c.NoiseCards {
			noise[card] = true
		}
	}
	return len(helped), len(noise)
}
