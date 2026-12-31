package app

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/restmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// LearningsOpts selects which pending learnings Learnings lists.
type LearningsOpts struct {
	Feature string
	Since   time.Time
	Limit   int
	All     bool
	// CountOlder counts the features that fall before Since instead of dropping them (F-0406).
	CountOlder bool
}

// LearningItem is one learning of a result.
type LearningItem struct {
	Text string `json:"text"`
}

// LearningFeature is a concluded feature whose learnings are not triaged.
type LearningFeature struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	CompletedAt time.Time      `json:"completed_at"`
	Items       []LearningItem `json:"items"`
}

// LearningsReport is the pending learnings, newest feature first.
type LearningsReport struct {
	Features      []LearningFeature `json:"features"`
	TotalFeatures int               `json:"total_features"`
	TotalItems    int               `json:"total_items"`
	// Cutoff is the date the default window starts at, empty when none applies (F-0406).
	Cutoff        string `json:"cutoff"`
	OlderFeatures int    `json:"older_features"`
	OlderItems    int    `json:"older_items"`
}

// eventLearningsTriaged records that a feature's learnings were looked at and
// nothing in them was durable (F-0401).
const eventLearningsTriaged = "feature.learnings_triaged"

// Learnings lists the concluded features (implemented or done, epics
// included: F-0598) whose learnings are not yet triaged, newest first (F-0401). A feature is
// triaged by an active note informing it that is newer than its conclusion or cited by its learnings section, or
// by a feature.learnings_triaged event. It only reads the backend clone.
func Learnings(repoDir string, opts LearningsOpts) (LearningsReport, error) {
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return LearningsReport{}, err
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return LearningsReport{}, err
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return LearningsReport{}, err
	}
	done, skipped := triageWithQueue(repoDir, events)
	touches := lint.NoteTouches(events)
	rep := LearningsReport{Features: []LearningFeature{}}
	for _, f := range feats {
		if (f.State != domain.StateImplemented && f.State != domain.StateDone) ||
			skippedSince(skipped, done, f.ID) || opts.Feature != "" && f.ID != opts.Feature {
			continue
		}
		at, ok := done[f.ID]
		if !ok {
			at = f.CreatedAt // no completed event (imported history): the creation date, which never moves, stands in
		}
		raw, err := os.ReadFile(FeatureDocPath(repoDir, f.ID, "result.md"))
		if err != nil {
			continue
		}
		if learningNoted(notes, f.ID, at, string(raw), touches) {
			continue
		}
		texts := restmpl.LearningItems(string(raw))
		if len(texts) == 0 {
			continue
		}
		if at.Before(opts.Since) {
			if opts.CountOlder {
				rep.OlderFeatures++
				rep.OlderItems += len(texts)
			}
			continue
		}
		lf := LearningFeature{ID: f.ID, Title: f.Title, CompletedAt: at}
		for _, t := range texts {
			lf.Items = append(lf.Items, LearningItem{Text: t})
		}
		rep.Features = append(rep.Features, lf)
		rep.TotalItems += len(lf.Items)
	}
	rep.TotalFeatures = len(rep.Features)
	slices.SortFunc(rep.Features, func(a, b LearningFeature) int {
		if c := b.CompletedAt.Compare(a.CompletedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	if !opts.All && opts.Limit > 0 && len(rep.Features) > opts.Limit {
		rep.Features = rep.Features[:opts.Limit]
	}
	return rep, nil
}

// triageEvents reads each feature's latest completion and latest skip.
func triageEvents(events []domain.Event) (done, skipped map[string]time.Time) {
	done, skipped = map[string]time.Time{}, map[string]time.Time{}
	for _, ev := range events {
		m := map[string]map[string]time.Time{"feature.completed": done, eventLearningsTriaged: skipped}[ev.Type]
		if m != nil && !ev.At.Before(m[ev.EntityID]) {
			m[ev.EntityID] = ev.At
		}
	}
	return done, skipped
}

// skippedSince reports a skip recorded after the feature's latest completion:
// completing again reopens the triage.
func skippedSince(skipped, done map[string]time.Time, id string) bool {
	at, ok := skipped[id]
	return ok && at.After(done[id])
}

// learningNoted reports an active note informing id that is a learning note of
// it (F-0552): created after at, or cited in the result's learnings. For an
// imported feature at is its creation date, which never moves.
func learningNoted(notes []store.Note, id string, at time.Time, result string, touches func(noteID, featureID string) time.Time) bool {
	return slices.ContainsFunc(notes, func(n store.Note) bool {
		return n.State == domain.NoteActive && slices.ContainsFunc(n.Informs, func(i string) bool { return domain.CanonicalID(i) == id }) &&
			lint.IsLearningNote(n, at, result, touches(n.ID, id))
	})
}

var featureIDRe = regexp.MustCompile(`^` + domain.FeatureIDPrefix() + `-\d+$`) // feature-shaped ids (F-0203, T-0006)

var (
	// ErrNoSuchFeature is returned when --skip names a feature the backend lacks.
	ErrNoSuchFeature = errors.New("no such feature")
	// ErrNoLearnings is returned when --skip names a feature whose result has no learnings items.
	ErrNoLearnings = errors.New("the feature's result has no learnings items")
	// ErrAlreadyTriaged is returned when the feature already carries a --skip record.
	ErrAlreadyTriaged = errors.New("the feature's learnings were already skipped")
	// ErrSkipQueued is returned when --skip names a feature whose skip already waits in the queue.
	ErrSkipQueued = fmt.Errorf("%w: it waits in the queue", ErrAlreadyTriaged)
	// ErrNotFeatureID is returned when --skip names something that is not a feature id.
	ErrNotFeatureID = errors.New("not a feature id")
	// ErrNotSkippable is returned when --skip names a feature that is not implemented or done.
	ErrNotSkippable = errors.New("only a concluded feature has learnings to skip")
	// ErrNoSuchNote is returned when --covered-by names a note the backend lacks.
	ErrNoSuchNote = errors.New("no such note")
	// ErrNoteNotEarlier is returned when --covered-by names a note born after the card started, or retired before it.
	ErrNoteNotEarlier = errors.New("the note was not in force when the card started")
)

// SkipLearnings records that nothing in the learnings of ids is durable: one
// feature.learnings_triaged event each takes it off Learnings' list (F-0401), all
// in one backend commit. Any refusal writes nothing and every one is reported
// (errors.Join keeps errors.Is working); a repeated id counts once (F-0656).
// coveredBy are the notes that already said it when every card of ids started,
// kept in the event for scripts/note-relevance.sh to count (F-0747).
func SkipLearnings(repoDir, projDir string, ids []string, reason string, now time.Time, coveredBy ...string) error {
	uniq, notes := canonicalIDs(ids), canonicalIDs(coveredBy)
	return MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		if err := checkSkips(repoDir, uniq, notes); err != nil {
			return "", err
		}
		for _, ev := range skipEvents(uniq, notes, reason, EventActor(), now) {
			if err := store.AppendEvent(repoDir, ev); err != nil {
				return "", err
			}
		}
		return skipMessage(uniq), nil
	})
}

// checkSkips is every refusal of a triage that keeps nothing of the cards uniq.
func checkSkips(repoDir string, uniq, notes []string) error {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return err
	}
	done, skipped := triageEvents(events)
	var refusals []error
	for _, id := range uniq {
		if err := checkSkippable(repoDir, id, done, skipped); err != nil {
			refusals = append(refusals, err)
			continue
		}
		for _, note := range notes {
			if err := checkCoveredBy(repoDir, id, note, events); err != nil {
				refusals = append(refusals, err)
			}
		}
	}
	return errors.Join(refusals...)
}

// skipEvents are the events of a triage that keeps nothing, one per card.
func skipEvents(uniq, notes []string, reason, actor string, now time.Time) []domain.Event {
	payload := map[string]string{"reason": reason}
	if len(notes) > 0 {
		payload["covered_by"] = strings.Join(notes, ",")
	}
	var out []domain.Event
	for _, id := range uniq {
		ev := domain.NewEvent(id, eventLearningsTriaged, payload, actor)
		ev.At = now.UTC()
		out = append(out, ev)
	}
	return out
}

func skipMessage(uniq []string) string {
	return "cerne: learnings of " + strings.Join(uniq, ", ") + " triaged"
}

// canonicalIDs is ids in their canonical form, each once, in order.
func canonicalIDs(ids []string) []string {
	var out []string
	for _, id := range ids {
		if id = domain.CanonicalID(id); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// checkCoveredBy returns the sentinel that refuses note as what already said a
// learning of the card id, or nil: it must exist and be in force at the card's
// first start, or than the card itself when no start is recorded.
func checkCoveredBy(repoDir, id, note string, events []domain.Event) error {
	if !strings.HasPrefix(note, "N-") {
		return fmt.Errorf("%w: %q", ErrNoSuchNote, note)
	}
	n, err := store.LoadNote(repoDir, note)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: %s", ErrNoSuchNote, note)
	} else if err != nil {
		return err
	}
	var start time.Time
	for _, ev := range events {
		if ev.EntityID == id && ev.Type == "feature.started" && (start.IsZero() || ev.At.Before(start)) {
			start = ev.At
		}
	}
	if start.IsZero() {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			return err
		}
		start = f.CreatedAt
	}
	if !n.CreatedAt.Before(start) || n.State != domain.NoteActive && n.UpdatedAt.Before(start) {
		return fmt.Errorf("%w: %s, %s", ErrNoteNotEarlier, note, id)
	}
	return nil
}

// checkSkippable returns the sentinel that refuses a --skip of id, or nil.
func checkSkippable(repoDir, id string, done, skipped map[string]time.Time) error {
	if !featureIDRe.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrNotFeatureID, id)
	}
	f, err := store.LoadFeature(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: %s", ErrNoSuchFeature, id)
	} else if err != nil {
		return err
	}
	if f.State != domain.StateImplemented && f.State != domain.StateDone {
		return fmt.Errorf("%w: %s is %s", ErrNotSkippable, id, f.State)
	}
	raw, _ := os.ReadFile(FeatureDocPath(repoDir, id, "result.md"))
	if len(restmpl.LearningItems(string(raw))) == 0 {
		return fmt.Errorf("%w: %s", ErrNoLearnings, id)
	}
	if skippedSince(skipped, done, id) {
		return fmt.Errorf("%w: %s", ErrAlreadyTriaged, id)
	}
	return nil
}
