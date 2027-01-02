package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// ShownNote is one note delivered to the sessions of a card (F-0710).
type ShownNote struct {
	ID, Title string
	Active    bool
	Shown     int
	Read      bool // a delivery of the card was read afterwards
	// SubagentsOnly: it came only by the file and command reminders, and only to
	// subagents (F-0823), so who answers did not see it.
	SubagentsOnly bool
	// Unshown: the card read it without cerne delivering it (F-0824).
	Unshown  bool
	Contexts []string // why it reached the agent, sorted, no repeats
	NoteRow
}

// ShownNotes lists the notes this machine's delivery log gave to card id, and
// the ones it read with no delivery, a held one too (F-0819, F-0824), the read
// ones first and then the most shown (F-0710). Only the sessions that ever
// bound to the card count. A context delivery belongs to the card it names: it
// is logged before the hook binds the session to it. Any other belongs to the
// card its session was bound to at that instant, else to the next one it binds
// (EntityAtOrNext). It only reads; a missing or unreadable log is no note.
func ShownNotes(cacheDir, repoDir, id string) ([]ShownNote, error) {
	id = domain.CanonicalID(id)
	b, err := cost.NewBinder(cacheDir, repoDir)
	if err != nil {
		return nil, err
	}
	sessions := b.Sessions(id)
	if len(sessions) == 0 {
		return nil, nil
	}
	log := sessionNoteLog(cacheDir, sessions)
	seen := shownTo(b, log, id, sessions)
	addUnshown(cacheDir, b, log, id, sessions, seen)
	if len(seen) == 0 {
		return nil, nil
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, err
	}
	born := b.FirstBind(id)
	for _, x := range notes {
		key := domain.CanonicalID(x.ID)
		switch n := seen[key]; {
		case n == nil:
		case n.Unshown && x.CreatedAt.After(born): // the card may have written it
			delete(seen, key)
		default:
			n.Title, n.Active = x.Title, x.State == domain.NoteActive
		}
	}
	var out []ShownNote
	for _, n := range seen {
		slices.Sort(n.Contexts)
		out = append(out, *n)
	}
	slices.SortFunc(out, func(x, y ShownNote) int {
		if x.Read != y.Read {
			if x.Read {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(y.Shown, x.Shown), cmp.Compare(x.ID, y.ID))
	})
	return out, nil
}

// addUnshown adds the notes the card's sessions read and cerne did not deliver
// to it, as found by search: a help in one is a note the card missed (F-0824).
// One that cerne had brought to the session for an earlier card keeps that
// context: it was not missing. A base's note comes with its base's name. A log
// that cannot be read adds none.
func addUnshown(cacheDir string, b *cost.Binder, log []noteDelivery, id string, sessions []string, seen map[string]*ShownNote) {
	add := func(read, session string, at time.Time) {
		note := domain.CanonicalID(read)
		bare := note
		if _, inBase, ok := domain.SplitQualifiedID(note); ok {
			bare = inBase
		}
		if seen[note] == nil && noteIDRe.MatchString(bare) && slices.Contains(sessions, session) && cardOf(b, "", session, "", at) == id {
			found := contextSearch
			for _, d := range log { // in time order: the latest delivery before the read wins
				if d.Channel != DeliveryUse && d.Session == session && domain.CanonicalID(d.Note) == note && !d.TS.After(at) {
					found = deliveryContext(d)
				}
			}
			seen[note] = &ShownNote{ID: note, Read: true, Unshown: true, Contexts: []string{found}}
		}
	}
	reads, _ := decodeLines(filepath.Join(cacheDir, readLogFile), b.FirstBind(id).Add(-beforeFirstBind), loggedRead)
	for _, r := range reads {
		if r.Actor == "agent" {
			add(r.ID, r.Session, r.TS)
		}
	}
	for _, d := range log { // note show leaves only a use line
		if d.Channel == DeliveryUse {
			add(d.Note, d.Session, d.TS)
		}
	}
}

// cardOf is the card a log line of session belongs to (F-0710, F-0721): the
// one it names (a context delivery, a cut list), else the own one of the
// subagent it went to (F-0823), else the one its session was bound to at that
// instant, else the next it binds. named and agent are "" for a line that names
// none.
func cardOf(b *cost.Binder, named, session, agent string, at time.Time) string {
	card := ""
	if named != "" {
		card = b.CardOf(domain.CanonicalID(named))
	}
	if card == "" {
		card = b.OwnCardAt(session, agent, at)
	}
	if card == "" {
		card = b.EntityAtOrNext(session, at)
	}
	return card
}

// shownTo is the notes log delivered to card id in its sessions, by note id,
// with no title nor state.
func shownTo(b *cost.Binder, log []noteDelivery, id string, sessions []string) map[string]*ShownNote {
	seen := map[string]*ShownNote{}
	deliveries, _ := attributeUses(log)
	for _, d := range deliveries {
		if !slices.Contains(sessions, d.Session) {
			continue
		}
		named := ""
		if d.Channel == DeliveryContext {
			named = d.Target
		}
		if cardOf(b, named, d.Session, d.Agent, d.TS) != id {
			continue
		}
		note := domain.CanonicalID(d.Note)
		n := seen[note]
		hidden := d.Agent != "" && (d.Channel == DeliveryEdit || d.Channel == DeliveryBash)
		if n == nil {
			n = &ShownNote{ID: note, SubagentsOnly: hidden}
			seen[note] = n
		}
		n.SubagentsOnly = n.SubagentsOnly && hidden
		n.deliveredBy(d.NoteRow)
		n.Shown++
		n.Read = n.Read || d.Used
		if c := deliveryContext(d.noteDelivery); !slices.Contains(n.Contexts, c) {
			n.Contexts = append(n.Contexts, c)
		}
	}
	return seen
}

// deliveredBy keeps the row of the first delivery that has one, and for row 9
// the highest score of the ways the note came (F-0819).
func (n *ShownNote) deliveredBy(r NoteRow) {
	if n.Line == 0 {
		n.Line = r.Line
	}
	if n.Line == 9 {
		n.Score = max(n.Score, r.Score)
	}
}

// deliveryContext is the recorded context of d, else path:<file> for an edit
// delivery that has none (a note that only cites the file, or an older line) and
// the channel for the others. The target of a
// bash delivery is a command line and may carry a token: it never leaves here.
func deliveryContext(d noteDelivery) string {
	switch {
	case d.Context != "":
		return d.Context
	case d.Channel == DeliveryEdit && d.Target != "":
		return "path:" + d.Target
	}
	return d.Channel
}

// contextSearch is the context of a note its card found on its own (F-0824).
const contextSearch = "search"

// ContextFeedback is what the cards answered about one note in one context.
type ContextFeedback struct {
	Context string `json:"context"`
	Helped  int    `json:"helped"`
	Noise   int    `json:"noise"`
	Starred int    `json:"starred,omitempty"` // of Helped (F-0824)
}

var (
	errNoteNotShown    = errors.New("the note was not shown to this card, nor read by it, on this machine")
	errNoteOnBothSides = errors.New("the note is on both sides")
	errEmptyFeedback   = errors.New("name at least one note with --helped, --star or --noise")
	errFeedbackEpic    = errors.New("an epic takes no note feedback")
	errFeedbackState   = errors.New("only an implemented or done card takes note feedback")
)

// eventNoteFeedback is one card's answer about the notes it was shown: the
// newest one of a card replaces the earlier ones whole (F-0710).
const eventNoteFeedback = "feature.note_feedback"

// RecordNoteFeedback records which notes shown to card id helped and which
// were noise: one event, one backend commit, with the contexts each cited note
// was shown in. The same commit takes what comes with the answer: a skip that is
// not "", that nothing in the card's learnings is durable, and why (F-0805); the
// subject words of about, on notes it calls noise (F-0816), whose change carries
// the instant of the answer, so that noise does not count to reject the note.
// Any refusal writes nothing and every one is reported. It returns how many
// notes it recorded on each side (a repeated id counts once) and the ones whose
// subject changed.
func RecordNoteFeedback(repoDir, projDir, cacheDir, id string, helped, noise []string, skip string, about map[string][]string, now time.Time, star ...string) (nHelped, nNoise int, changed []string, err error) {
	id = domain.CanonicalID(id)
	helped, noise, star = answerSides(helped, noise, star)
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		changed = nil
		cited, refused := checkAnswers(repoDir, cacheDir, id, helped, noise, skip)
		notes, aboutErr := subjectChanges(repoDir, id, noise, about)
		if skip != "" && refused == nil {
			aboutErr = noneStored(aboutErr)
		}
		if err := errors.Join(refused, aboutErr); err != nil {
			return "", err
		}
		a := cardAnswer{id: id, helped: helped, noise: noise, star: star, skip: skip, contexts: cited, actor: EventActor(), at: now}
		if err := a.record(func(ev domain.Event) error { return store.AppendEvent(repoDir, ev) }); err != nil {
			return "", err
		}
		for _, n := range notes {
			if err := saveNoteWhen(repoDir, n, now.UTC(), ""); err != nil {
				return "", err
			}
			changed = append(changed, n.ID)
		}
		return a.message(), nil
	})
	return len(helped), len(noise), changed, err
}

// checkAnswers is every refusal of the two answers about card id; it returns the
// contexts each cited note was shown in.
func checkAnswers(repoDir, cacheDir, id string, helped, noise []string, skip string) (map[string][]string, error) {
	cited, err := citedContexts(repoDir, cacheDir, id, helped, noise)
	if skip == "" {
		return cited, err
	}
	if len(helped)+len(noise) == 0 {
		err = fmt.Errorf("%w; with no note to name, run %s", err, SkipCommand(id))
	}
	return cited, noneStored(errors.Join(err, checkAnswerSkip(repoDir, id)))
}

// checkAnswerSkip is checkSkips for the skip that comes with a feedback: refused
// for a skip that is there, the reader is told what to do with the other half.
func checkAnswerSkip(repoDir, id string) error {
	err := checkSkips(repoDir, []string{id}, nil)
	if errors.Is(err, ErrAlreadyTriaged) {
		return sendAlone(err)
	}
	return err
}

// SkipCommand answers the learnings of card id alone, when no note is named.
func SkipCommand(id string) string {
	return "cerne feature learnings --skip " + id + ` --reason "<why>"`
}

// sendAlone is a combined answer's refusal for a skip that is already there.
func sendAlone(err error) error {
	return fmt.Errorf("%w; the skip is already in: send the feedback alone, without --skip-learnings", err)
}

// noneStored ends the refusal of a combined answer: the half with no problem
// was not written either.
func noneStored(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w (nothing of this command was stored)", err)
}

// cardAnswer is what a card says about its notes and, with skip, its learnings.
type cardAnswer struct {
	id, skip, actor string
	helped, noise   []string
	star            []string // of helped (F-0824)
	contexts        map[string][]string
	at              time.Time
}

func (a cardAnswer) record(appendEvent func(domain.Event) error) error {
	ev, err := feedbackEvent(a.id, a.helped, a.noise, a.star, a.contexts, a.actor, a.at)
	if err != nil {
		return err
	}
	events := []domain.Event{ev}
	if a.skip != "" {
		events = append(events, skipEvents([]string{a.id}, nil, a.skip, a.actor, a.at)...)
	}
	for _, ev := range events {
		if err := appendEvent(ev); err != nil {
			return err
		}
	}
	return nil
}

// message is the commit of the answer.
func (a cardAnswer) message() string {
	if a.skip != "" {
		return "cerne: note feedback and learnings triage on " + a.id
	}
	return "cerne: note feedback on " + a.id
}

// citedContexts is, for each note of an answer on card id, the contexts it was
// shown in; an answer the card does not take is every one of its refusals.
func citedContexts(repoDir, cacheDir, id string, helped, noise []string) (map[string][]string, error) {
	refusals := []error{checkFeedbackCard(repoDir, id)}
	if len(helped)+len(noise) == 0 {
		refusals = append(refusals, errEmptyFeedback)
	}
	shown, err := ShownNotes(cacheDir, repoDir, id)
	if err != nil {
		return nil, err
	}
	contexts := map[string][]string{}
	for _, n := range shown {
		contexts[n.ID] = n.Contexts
	}
	cited := map[string][]string{}
	for _, n := range canonicalNotes(append(slices.Clone(helped), noise...)) {
		if slices.Contains(helped, n) && slices.Contains(noise, n) {
			refusals = append(refusals, fmt.Errorf("%w: %s", errNoteOnBothSides, n))
		}
		if c, ok := contexts[n]; ok {
			cited[n] = c
		} else {
			refusals = append(refusals, fmt.Errorf("%w: %s", errNoteNotShown, n))
		}
	}
	return cited, errors.Join(refusals...)
}

// feedbackEvent is the event of an answer given at the instant now.
func feedbackEvent(id string, helped, noise, star []string, cited map[string][]string, actor string, now time.Time) (domain.Event, error) {
	raw, err := json.Marshal(cited)
	payload := map[string]string{"helped": strings.Join(helped, ","), "noise": strings.Join(noise, ","), "contexts": string(raw)}
	if len(star) > 0 {
		payload["star"] = strings.Join(star, ",")
	}
	ev := domain.NewEvent(id, eventNoteFeedback, payload, actor)
	ev.At = now.UTC()
	return ev, err
}

// answerSides are the sides of an answer in canonical form: a starred note is
// a help too (F-0824), so helped brings it and an older cerne reads it as one.
func answerSides(helped, noise, star []string) (h, n, s []string) {
	return canonicalNotes(append(slices.Clone(helped), star...)), canonicalNotes(noise), canonicalNotes(star)
}

// canonicalNotes are the ids in canonical form, in order, without repeats.
func canonicalNotes(ids []string) []string {
	var out []string
	for _, id := range ids {
		if id = domain.CanonicalID(id); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// checkFeedbackCard returns the sentinel that refuses feedback on id, or nil.
func checkFeedbackCard(repoDir, id string) error {
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all, func(f store.Feature) bool { return f.ID == id })
	switch {
	case i < 0:
		return fmt.Errorf("%w: %s", ErrNoSuchFeature, id)
	case lint.IsEpic(id, all):
		return fmt.Errorf("%w: %s", errFeedbackEpic, id)
	case all[i].State != domain.StateImplemented && all[i].State != domain.StateDone:
		return fmt.Errorf("%w: %s is %s", errFeedbackState, id, all[i].State)
	}
	return nil
}

// NoteFeedback counts, per context, in how many cards the note helped and in
// how many it was noise, from the newest answer of each card.
func NoteFeedback(repoDir, noteID string) ([]ContextFeedback, error) {
	// The whole log, not the answers' lines alone: 'cerne note show' warns on
	// any line it cannot read.
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	out := countCards(cardAnswers(events))[domain.CanonicalID(noteID)].Feedback
	slices.SortFunc(out, func(a, b ContextFeedback) int { return cmp.Compare(a.Context, b.Context) })
	return out, nil
}

// NoteCards is what the cards answered about one note (F-0730): the totals are
// in cards, one per card however many contexts showed it the note, and the
// lists name those cards by id; Feedback goes by noise, then by context.
type NoteCards struct {
	Helped      int               `json:"helped"`
	HelpedCards []string          `json:"helped_cards,omitempty"`
	Starred     int               `json:"starred,omitempty"` // of Helped (F-0824)
	Noise       int               `json:"noise"`
	NoiseCards  []string          `json:"noise_cards,omitempty"`
	Feedback    []ContextFeedback `json:"feedback,omitempty"`
}

// Line is c as the review request and 'cerne dream pending' write it: the
// first numbers are cards, those of a context the cards of that context.
func (c NoteCards) Line() string {
	side := func(n int, cards []string) string {
		if n == 0 {
			return "0"
		}
		return fmt.Sprintf("%d (%s)", n, strings.Join(cards, ", "))
	}
	line := "helped on " + side(c.Helped, c.HelpedCards) + WithStar(c.Starred) + ", noise on " + side(c.Noise, c.NoiseCards)
	var contexts []string
	for _, f := range c.Feedback {
		contexts = append(contexts, fmt.Sprintf("%s: helped %d%s, noise %d", f.Context, f.Helped, WithStar(f.Starred), f.Noise))
	}
	if len(contexts) > 0 {
		line += ". By context: " + strings.Join(contexts, "; ")
	}
	return line
}

// WithStar follows a count of helps with how many of them had a star (F-0824);
// "" with none.
func WithStar(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(", %d with a star", n)
}

// noteCardCounts is NoteCards of every note some card answered about, from one
// read of the events.
func noteCardCounts(repoDir string) (map[string]NoteCards, error) {
	events, err := store.ReadEventsOfType(repoDir, eventNoteFeedback)
	if err != nil {
		return nil, err
	}
	return countCards(cardAnswers(events)), nil
}

// countCards adds up, per note, the standing answers.
func countCards(answers map[string]noteAnswer) map[string]NoteCards {
	out := map[string]NoteCards{}
	byContext := map[[2]string]ContextFeedback{} // note, context
	for card, a := range answers {
		helped := map[string]bool{} // note -> its side; helped wins
		for _, n := range a.noise {
			helped[n] = false
		}
		for _, n := range a.helped {
			helped[n] = true
		}
		for note, h := range helped {
			c := out[note]
			side := ContextFeedback{Noise: 1}
			if h {
				side = ContextFeedback{Helped: 1}
				if slices.Contains(a.star, note) {
					side.Starred = 1
				}
				c.HelpedCards = append(c.HelpedCards, card)
			} else {
				c.NoiseCards = append(c.NoiseCards, card)
			}
			c.Helped += side.Helped
			c.Starred += side.Starred
			c.Noise += side.Noise
			out[note] = c
			for _, ctx := range a.contexts[note] {
				n := byContext[[2]string{note, ctx}]
				n.Context, n.Helped, n.Starred, n.Noise = ctx, n.Helped+side.Helped, n.Starred+side.Starred, n.Noise+side.Noise
				byContext[[2]string{note, ctx}] = n
			}
		}
	}
	for k, n := range byContext {
		c := out[k[0]]
		c.Feedback = append(c.Feedback, n)
		out[k[0]] = c
	}
	for _, c := range out {
		slices.Sort(c.HelpedCards)
		slices.Sort(c.NoiseCards)
		slices.SortFunc(c.Feedback, func(a, b ContextFeedback) int {
			return cmp.Or(cmp.Compare(b.Noise, a.Noise), cmp.Compare(a.Context, b.Context))
		})
	}
	return out
}
