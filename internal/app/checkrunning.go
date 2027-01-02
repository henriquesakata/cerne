package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// A check of a bug or a read of a spec that was announced and not answered
// (F-0821). The agent announces it: cerne starts no agent (D-0013).

// The kinds of RunningCheck.
const (
	KindBugCheck   = "bug_check"
	KindSpecReview = "spec_review"

	eventBugCheckStarted   = "feature.bug_check_started"
	eventSpecReviewStarted = "feature.spec_review_started"
)

// RunningCheck is one in progress on a card: its kind and when it was announced.
type RunningCheck struct {
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
}

const (
	// checkLostAfter is when one with no answer stops holding the step that
	// opens another.
	checkLostAfter = time.Hour
	// checkGoneAfter is when it stops counting at all.
	checkGoneAfter = 4 * time.Hour
)

// announced is what each event says of which kind: started, or answered.
var announced = map[string]struct {
	kind    string
	started bool
}{
	eventBugCheckStarted:   {KindBugCheck, true},
	eventBugChecked:        {KindBugCheck, false},
	eventSpecReviewStarted: {KindSpecReview, true},
	eventSpecReviewed:      {KindSpecReview, false},
}

// RunningChecks is, by card id, what is in progress at now, oldest first: the
// last start of a kind with no answer of that kind after it, on a card still
// in a state that takes the answer.
func RunningChecks(events []domain.Event, features []store.Feature, now time.Time) map[string][]RunningCheck {
	type key struct{ id, kind string }
	started, answered := map[key]time.Time{}, map[key]time.Time{}
	for _, ev := range events {
		a, ok := announced[ev.Type]
		if !ok {
			continue
		}
		last := answered
		if a.started {
			last = started
		}
		if k := (key{ev.EntityID, a.kind}); ev.At.After(last[k]) {
			last[k] = ev.At
		}
	}
	out := map[string][]RunningCheck{}
	for _, f := range features {
		for _, kind := range []string{KindBugCheck, KindSpecReview} {
			at := started[key{f.ID, kind}]
			if at.After(answered[key{f.ID, kind}]) && now.Sub(at) < checkGoneAfter && takesAnswer(f.State, kind) {
				out[f.ID] = append(out[f.ID], RunningCheck{kind, at})
			}
		}
		slices.SortStableFunc(out[f.ID], func(a, b RunningCheck) int { return a.At.Compare(b.At) })
	}
	return out
}

// takesAnswer reports a card state in which an announcement of kind still waits.
func takesAnswer(state domain.FeatureState, kind string) bool {
	if kind == KindBugCheck {
		return state == domain.StateCandidate
	}
	return state != domain.StateDone && state != domain.StateRejected && state != domain.StateSuperseded
}

// StartBugCheck announces that a check of bug id started (F-0821). It refuses
// as the answer would, and writes the event alone: the card is not touched.
func StartBugCheck(repoDir, projDir, id string) error {
	if err := bugCheckOff(projDir); err != nil {
		return err
	}
	return announce(repoDir, projDir, id, eventBugCheckStarted, func() error {
		f, err := cardToCheck(repoDir, id)
		if err != nil {
			return err
		}
		return checkable(projDir, f)
	})
}

// StartSpecReview announces that a critic started to read the spec of id.
func StartSpecReview(repoDir, projDir, id string) error {
	return announce(repoDir, projDir, id, eventSpecReviewStarted, func() error {
		_, _, err := reviewable(repoDir, id)
		return err
	})
}

// announce appends event on the tip of origin, unless allowed refuses there.
func announce(repoDir, projDir, id, event string, allowed func() error) error {
	return mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
		if err := allowed(); err != nil {
			return "", err
		}
		return "cerne: " + event + " " + id, store.AppendEvent(repoDir, domain.NewEvent(id, event, map[string]string{}, EventActor()))
	})
}

// AnswerCommand is the command that records what a check or a read of kind
// answered on card id.
func AnswerCommand(kind, id string) string {
	if kind == KindBugCheck {
		return verifyTemplate(id)
	}
	return "cerne spec review " + id + ` --verdict approve|request-changes --reversible yes|no --structural yes|no [--why "<reason>"] --file <findings.md>`
}

// startCommand is what announces the check or the read of kind on card id.
func startCommand(kind, id string) string {
	if kind == KindBugCheck {
		return "cerne bug verify " + id + " --start"
	}
	return "cerne spec review " + id + " --start"
}

// HandOver is what to give the agent of kind besides its task: the two
// questions of approval by impact, for a spec critic (F-0831).
func HandOver(kind string) string {
	if kind != KindSpecReview {
		return ""
	}
	return ", hand the critic '" + impactGuide + "' to answer"
}

// AnnounceAsk tells whoever starts the agent of kind to announce it first.
func AnnounceAsk(kind, id string) string {
	return "announce it first, yourself, with '" + startCommand(kind, id) +
		"' (optional: the card then shows it running; if that fails, start the agent anyway)" + HandOver(kind)
}

// RunningOn is what is in progress on card f, read from the log of repoDir.
// A log that cannot be read says nothing.
func RunningOn(repoDir string, f store.Feature) []RunningCheck {
	var events []domain.Event
	for _, started := range []string{eventBugCheckStarted, eventSpecReviewStarted} {
		evs, err := store.ReadEventsOfType(repoDir, started)
		if err != nil {
			return nil
		}
		events = append(events, evs...)
	}
	// The answers are read only for a card that announced: the end of each
	// turn asks (B-0198).
	if !slices.ContainsFunc(events, func(ev domain.Event) bool { return ev.EntityID == f.ID }) {
		return nil
	}
	for _, answer := range []string{eventBugChecked, eventSpecReviewed} {
		evs, err := store.ReadEventsOfType(repoDir, answer)
		if err != nil {
			return nil
		}
		events = append(events, evs...)
	}
	return RunningChecks(events, []store.Feature{f}, time.Now())[f.ID]
}

// LastBugCheckStart is when a check of bug id was last announced, however
// long ago; zero when never or when the log cannot be read.
func LastBugCheckStart(repoDir, id string) (last time.Time) {
	events, err := store.ReadEventsOfType(repoDir, eventBugCheckStarted)
	if err != nil {
		return last
	}
	for _, ev := range events {
		if ev.EntityID == id && ev.At.After(last) {
			last = ev.At
		}
	}
	return last
}

// freshRun is the one of kind on f announced less than 1 h ago, or nil.
func freshRun(repoDir string, f store.Feature, kind string) *RunningCheck {
	for _, r := range RunningOn(repoDir, f) {
		if r.Kind == kind && time.Since(r.At) < checkLostAfter {
			return &r
		}
	}
	return nil
}

// waitAsk replaces "start an agent" while r runs. It says nothing of an
// earlier answer: the second vote is blind (F-0802).
func (r RunningCheck) waitAsk() string {
	who, ago := "a spec critic", "less than a minute ago"
	if r.Kind == KindBugCheck {
		who = "an independent check of this bug"
	}
	if m := int(time.Since(r.At).Minutes()); m > 0 {
		ago = strconv.Itoa(m) + " min ago"
	}
	return who + " started " + ago + ": wait for its answer instead of starting another"
}

// SpecReadWait is what to say in place of "run a critic" on card id while one
// reads its spec; "" when none does.
func SpecReadWait(repoDir, id string) string {
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return ""
	}
	if r := freshRun(repoDir, f, KindSpecReview); r != nil {
		return r.waitAsk()
	}
	return ""
}

// waitRunning turns the step that opens an agent into one that waits for the
// one already running (F-0821). The step stays the agent's, and its command
// records the answer.
func waitRunning(repoDir string, f store.Feature, s Step) Step {
	kind := s.opens
	if s.CheckAfter != "" { // the step is an impediment's, with the check after
		kind = KindBugCheck
	}
	if kind == "" {
		return s
	}
	r := freshRun(repoDir, f, kind)
	if r == nil {
		return s
	}
	s.Running = r
	if s.CheckAfter != "" {
		after := "; after that, " + r.waitAsk() + ", then record it with '" + AnswerCommand(kind, f.ID) + "'"
		s.Step, s.CheckAfter = strings.TrimSuffix(s.Step, s.CheckAfter)+after, after
		return s
	}
	s.Step, s.Command = r.waitAsk()+", then record it", AnswerCommand(kind, f.ID)
	return s
}
