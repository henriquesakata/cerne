package app

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// The wait mark of a card (F-0811): the hold of F-0810 with why and until when.
// HoldState still answers what holds an approval, on candidates only.

// Today is the clock of the mark's date: the machine's local day.
var Today = time.Now

// maxReason is the reason's ceiling, in characters.
const maxReason = 500

// Whose a mark is.
const (
	holdOfPerson = "person"
	holdOfAgent  = "agent"
)

// ErrHoldInput is what a mark refuses of its reason and date: the caller's to
// fix, where ErrHold alone is a state that takes no mark.
var ErrHoldInput = fmt.Errorf("%w", ErrHold)

var (
	errAskReason = fmt.Errorf("%w: an agent marks a card only with why it waits: ask the person and pass --reason \"<their reason>\" — never make one up", ErrHoldInput)
	errNotTheirs = fmt.Errorf("%w: an agent releases or replaces this mark only for a person who said so — pass --on-behalf \"<the person's words>\" once they said it; never invent a quote", ErrHumanGate)
)

// HoldAsk is what a write of the mark asks for.
type HoldAsk struct {
	On            bool
	Reason, Until *string // nil keeps what the mark says
	Quote         string  // the person's words an agent carries
	Agent         bool    // an agent's shell or the Backlog chat asks
	seeded        bool    // the spec is the one cerne seeds from --context (B-0192)
}

// Seeded says whether the card's spec is only cerne's seed from --context. A
// task born approved does not take that seed as its approved version.
func (a HoldAsk) Seeded(v bool) HoldAsk {
	a.seeded = v
	return a
}

// birth is the mark of a card being created, with words the person's quote of
// its creation: a reason and a date go with --hold.
func (a HoldAsk) birth(words string) (store.Hold, error) {
	a.Quote = words
	return a.next(nil)
}

// askedBy resolves who asked for the card being minted and the mark it is born
// with.
func (n *newFeature) askedBy(onBehalf string, hold HoldAsk) (err error) {
	if n.origin, n.onBehalf, err = resolveOrigin(onBehalf); err != nil {
		return err
	}
	n.hold, err = hold.birth(n.onBehalf)
	return err
}

// AskReason is the refusal of an agent that marks with no reason.
func AskReason() error { return errAskReason }

// markable reports a state a card is marked in.
func markable(s domain.FeatureState) bool {
	return s == domain.StateCandidate || s == domain.StateApproved || s == domain.StateInDevelopment
}

// HoldForPerson reports a mark that is a person's: they put it, or an agent did
// with their words.
func HoldForPerson(h store.Hold) bool {
	if h.For != "" {
		return h.For == holdOfPerson
	}
	return !isAgentActor(h.By)
}

// next is the mark the ask leaves over old, which may be nil.
func (a HoldAsk) next(old *store.Hold) (store.Hold, error) {
	h := store.Hold{On: a.On, By: EventActor(), At: time.Now().UTC()}
	if !a.On {
		if a.Reason != nil || a.Until != nil {
			return h, fmt.Errorf("%w: a reason and a date go with a mark — pass --hold on", ErrHoldInput)
		}
		return h, nil
	}
	if old != nil && old.On {
		h.By, h.At, h.Reason, h.Until = old.By, old.At, old.Reason, old.Until // who changed it is on the event
	}
	was := h.Until
	if a.Reason != nil {
		h.Reason = strings.TrimSpace(*a.Reason)
	}
	if a.Until != nil {
		h.Until = strings.TrimSpace(*a.Until)
	}
	if n := utf8.RuneCountInString(h.Reason); n > maxReason {
		return h, fmt.Errorf("%w: the reason has %d characters, and %d is the limit — shorten it", ErrHoldInput, n, maxReason)
	}
	if h.Until != "" && h.Until != was { // a date that passed and did not change stays
		if _, err := time.Parse(domain.CaveatDateLayout, h.Until); err != nil {
			return h, fmt.Errorf("%w: the date %q is not YYYY-MM-DD", ErrHoldInput, h.Until)
		}
		if domain.CaveatOverdue(h.Until, Today()) {
			return h, fmt.Errorf("%w: %s is before today (%s) — pass today or a later date", ErrHoldInput, h.Until, Today().Format(domain.CaveatDateLayout))
		}
	}
	h.For = holdOfPerson
	if a.Agent && strings.TrimSpace(a.Quote) == "" {
		h.For = holdOfAgent
	}
	if !a.Agent && old != nil && old.On && !HoldForPerson(*old) {
		h.By, h.At = EventActor(), time.Now().UTC() // the person takes the agent's mark over
	}
	if a.Agent && h.Reason == "" {
		return h, errAskReason
	}
	return h, nil
}

// releaseHold records that candidate f, being approved, waits no more; an
// approved card renewed keeps its mark.
func releaseHold(repoDir string, f *store.Feature) error {
	if f.Hold == nil && !domain.IsTaskID(f.ID) {
		f.Hold = &store.Hold{By: EventActor(), At: time.Now().UTC()}
	}
	return endHold(repoDir, f)
}

// endHold takes the mark off f, which the caller saves; the history keeps what
// it said.
func endHold(repoDir string, f *store.Feature) error {
	if f.Hold == nil || !f.Hold.On {
		return nil
	}
	old := *f.Hold
	old.On = false
	f.Hold = &store.Hold{By: EventActor(), At: time.Now().UTC()}
	return appendHold(repoDir, f.ID, old, "")
}

// endsCard reports a state a mark does not outlive.
func endsCard(s domain.FeatureState) bool {
	return s == domain.StateImplemented || s == domain.StateRejected || s == domain.StateSuperseded
}

// allowed refuses an agent without the person's words: in candidate every
// release and every change of a mark, after it only those of a person's mark.
func (a HoldAsk) allowed(f store.Feature) error {
	if !a.Agent || strings.TrimSpace(a.Quote) != "" {
		return nil
	}
	marked := f.Hold != nil && f.Hold.On
	if f.State == domain.StateCandidate {
		if !a.On || marked {
			return errNotTheirs
		}
		return nil
	}
	if marked && HoldForPerson(*f.Hold) {
		return errNotTheirs
	}
	return nil
}

// Marked reports a card somebody marked as waiting, in any state that takes a
// mark. HoldState answers something else: what holds an approval.
func Marked(f store.Feature) bool { return f.Hold != nil && f.Hold.On && markable(f.State) }

// QueueHold says why the queue leaves f out: HoldMarked, HoldUnsaid or "".
func QueueHold(gate string, f store.Feature) string {
	if Marked(f) {
		return HoldMarked
	}
	return HoldState(gate, f)
}

// MarkOverdue reports a mark whose target date passed.
func MarkOverdue(f store.Feature) bool {
	return Marked(f) && domain.CaveatOverdue(f.Hold.Until, Today())
}

// MarkReason is the reason of a marked card on one line of at most 120
// characters.
func MarkReason(f store.Feature) string {
	if f.Hold == nil || f.Hold.Reason == "" {
		return "no reason written"
	}
	return CutLine(f.Hold.Reason)
}

// CutLine folds s into one line of at most 120 characters.
func CutLine(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > 120 {
		return string(r[:119]) + "…"
	}
	return string(r)
}

// MarkLine is the wait as show, context and next <id> say it; "" for a card
// with no mark.
func MarkLine(f store.Feature) string {
	if !Marked(f) {
		return ""
	}
	line := fmt.Sprintf("on hold: since %s, by %s", f.Hold.At.UTC().Format(time.DateOnly), f.Hold.By)
	if f.Hold.Until != "" {
		line += ", until " + f.Hold.Until
		if MarkOverdue(f) {
			line += " (date passed)"
		}
	}
	why := f.Hold.Reason
	if why == "" {
		why = "no reason written"
	}
	return line + ": " + strings.Join(strings.Fields(why), " ")
}

// CardHandoff is a pending handoff as the card it cites waits for it.
type CardHandoff struct {
	ID   string `json:"id"`
	At   string `json:"at"` // RFC3339
	Next string `json:"next,omitempty"`

	Refs []string `json:"-"` // every entity the handoff cites
}

// Line is the handoff as next and show say it.
func (h CardHandoff) Line() string { return "handoff pending: " + h.ID + " — " + CutLine(h.Next) }

// CardHandoffs is, by card, the newest pending handoff that cites it (F-0811),
// with its origin work open or closed: none for a card some active work holds
// without one. The handoffs are read once, and the works only when one pends.
func CardHandoffs(repoDir string) (map[string]CardHandoff, error) {
	return cardHandoffs(repoDir, func(store.Work, store.Handoff) bool { return false })
}

// ScreenHandoffs is CardHandoffs as the board draws it (B-0205): a work whose
// giver session continues at now counts as an active one with no handoff. The
// terminal keeps CardHandoffs: a new session has to see the HO- at once.
func ScreenHandoffs(repoDir string, now time.Time) (map[string]CardHandoff, error) {
	return cardHandoffs(repoDir, func(w store.Work, h store.Handoff) bool { return SessionContinues(repoDir, w, h, now) })
}

func cardHandoffs(repoDir string, continues func(store.Work, store.Handoff) bool) (map[string]CardHandoff, error) {
	all, err := store.LoadAllHandoffs(repoDir)
	if err != nil {
		return nil, err
	}
	newest := map[string]store.Handoff{}
	passed := map[string]store.Handoff{} // by work with a pending handoff
	for _, h := range all {
		if h.State != domain.HandoffPending {
			continue
		}
		passed[h.FromWork] = h
		for _, ref := range h.Refs {
			if !h.CreatedAt.Before(newest[ref].CreatedAt) {
				newest[ref] = h
			}
		}
	}
	if len(newest) == 0 {
		return nil, nil
	}
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return nil, err
	}
	for _, w := range works {
		h, handed := passed[w.ID]
		if w.State == domain.WorkActive && (!handed || continues(w, h)) {
			for _, ref := range w.Refs {
				delete(newest, ref)
			}
		}
	}
	out := map[string]CardHandoff{}
	for ref, h := range newest {
		out[ref] = CardHandoff{ID: h.ID, At: h.CreatedAt.UTC().Format(time.RFC3339), Next: h.Next, Refs: h.Refs}
	}
	return out, nil
}

// HoldMark is a card's mark as the screens draw it.
type HoldMark struct {
	Reason string `json:"reason,omitempty"`
	Until  string `json:"until,omitempty"` // YYYY-MM-DD; the reader decides whether it passed
	By     string `json:"by"`
	For    string `json:"for"` // whose wait it is: "person" or "agent"
	At     string `json:"at"`  // RFC3339
}

// HoldMarks is the mark of every marked card of features, by id.
func HoldMarks(features []store.Feature) map[string]HoldMark {
	out := map[string]HoldMark{}
	for _, f := range features {
		if !Marked(f) {
			continue
		}
		whose := holdOfAgent
		if HoldForPerson(*f.Hold) {
			whose = holdOfPerson
		}
		out[f.ID] = HoldMark{f.Hold.Reason, f.Hold.Until, f.Hold.By, whose, f.Hold.At.UTC().Format(time.RFC3339)}
	}
	return out
}
