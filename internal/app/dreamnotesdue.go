package app

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// The short pass over the notes (F-0801) reads again the ones the cards showed
// in the wrong place since their last review, and then the ones that have no
// condition (F-0820).

// dreamNotesDueMax is the most notes one short pass takes.
const dreamNotesDueMax = 15

// dueNote is a note that waits for a review of its place, and why. reviewed is
// zero when nothing reviewed it.
type dueNote struct {
	note          store.Note
	reviewed      time.Time
	noise, helped []string // the cards since reviewed
	early         []string // the cards whose noise came before its moment (F-0825)
	miss          noteMiss
}

// missing is the cards the note was missed on or learned again by.
func (d dueNote) missing() []string {
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(d.miss.Missed, d.miss.Relearned))))
}

// noisy reports two cards or more that called the note noise, and more than
// the ones it helped.
func (d dueNote) noisy() bool { return len(d.noise) >= 2 && len(d.noise) > len(d.helped) }

func (d dueNote) waits() bool { return d.noisy() || len(d.missing()) >= 2 }

func (d dueNote) signals() int { return len(d.noise) + len(d.missing()) }

// notesReviewed is when each note was last reviewed: a collected pass read it,
// or its condition or components changed. The date of a pass is the one of its
// request: the agent did not see an answer given while it was open.
func notesReviewed(events []domain.Event, notes []store.Note) map[string]time.Time {
	out := map[string]time.Time{}
	seen := func(note string, at time.Time) {
		if at.After(out[note]) {
			out[note] = at
		}
	}
	comps := map[string]string{} // note -> the last ones an event told
	for _, e := range events {
		switch e.Type {
		case "note.when":
			seen(e.EntityID, e.At)
		case "note.retagged":
			// Not told at all: taken as a change, so a note that just moved is not read again.
			if movedComponents(e, comps) {
				seen(e.EntityID, e.At)
			}
		case "dream.notes_ingested":
			at := e.At
			if t, err := time.Parse(time.RFC3339Nano, e.Payload["pass"]); err == nil {
				at = t
			}
			read, told := e.Payload["notes_read"]
			for _, id := range canonicalList(read) {
				seen(id, at)
			}
			if told || payloadInt(e, "answered") < payloadInt(e, "parts") {
				continue
			}
			for _, n := range notes { // an older cerne's, complete: every note there was
				if !n.CreatedAt.After(at) {
					seen(n.ID, at)
				}
			}
		}
	}
	return out
}

// dueNotes is the active notes that wait for their signals, the ones with most
// first.
func dueNotes(notes []store.Note, queue []store.DreamProposal, events []domain.Event, signs []missSign) []dueNote {
	return bySignal(noteSignals(notes, queue, events, signs))
}

// bySignal is the notes of all whose signals make them wait.
func bySignal(all map[string]*dueNote) []dueNote {
	var due []dueNote
	for _, d := range all {
		if d.waits() {
			due = append(due, *d)
		}
	}
	slices.SortFunc(due, func(a, b dueNote) int {
		return cmp.Or(cmp.Compare(b.signals(), a.signals()), cmp.Compare(a.note.ID, b.note.ID))
	})
	return due
}

// noteSignals is what the cards said, since its last review, of each active
// note. A note with an open proposal waits for a person already, and is none.
func noteSignals(notes []store.Note, queue []store.DreamProposal, events []domain.Event, signs []missSign) map[string]*dueNote {
	reviewed := notesReviewed(events, notes)
	since := func(note string, at time.Time) bool {
		r, ok := reviewed[note]
		return !ok || at.After(r)
	}
	misses := groupMisses(slices.DeleteFunc(slices.Clone(signs), func(s missSign) bool { return !since(s.note, s.at) }))
	byID := map[string]*dueNote{}
	for _, n := range notes {
		if n.State == domain.NoteActive {
			byID[n.ID] = &dueNote{note: n, reviewed: reviewed[n.ID], miss: misses[n.ID]}
		}
	}
	for _, p := range queue {
		if p.Status == store.DreamOpen {
			for _, id := range dreamTargets(p) {
				delete(byID, id)
			}
		}
	}
	for card, a := range cardAnswers(events) {
		for _, id := range slices.Compact(slices.Sorted(slices.Values(a.helped))) {
			if d := byID[id]; d != nil && since(id, a.at) {
				d.helped = append(d.helped, card)
			}
		}
		for _, id := range slices.Compact(slices.Sorted(slices.Values(a.noise))) {
			d := byID[id]
			if d == nil || !since(id, a.at) || slices.Contains(a.helped, id) {
				continue
			}
			if beforeMoment(d.note, a.contexts[id]) {
				d.early = append(d.early, card)
				continue
			}
			d.noise = append(d.noise, card)
		}
	}
	for _, d := range byID {
		slices.Sort(d.noise)
		slices.Sort(d.early)
		slices.Sort(d.helped)
	}
	return byID
}

// beforeMoment reports noise about a note with a moment of its own (edit: or
// bash:) that neither the file nor the command reminder brought to the card
// (F-0825). An older answer says path: for a file, and bash for a command.
func beforeMoment(n store.Note, contexts []string) bool {
	return len(contexts) > 0 && holdsAtMoment(n) && !slices.ContainsFunc(contexts, func(c string) bool {
		kind, _, _ := strings.Cut(c, ":")
		return kind == DeliveryEdit || kind == DeliveryBash
	})
}

// NotesDue is how many notes wait, by the signals that are events. The misses
// only the documents say take about a second to read, so they count when the
// pass runs, not here.
func NotesDue(repoDir string) (int, error) {
	signal, _, err := NotesWaiting(repoDir)
	return signal, err
}

// NotesWaiting is NotesDue and, apart, how many notes wait for a condition
// (F-0820). One note may be in both.
func NotesWaiting(repoDir string) (signal, bare int, err error) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return 0, 0, err
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return 0, 0, err
	}
	queue, err := store.LoadDreamProposals(repoDir)
	if err != nil {
		return 0, 0, err
	}
	return len(dueNotes(notes, queue, events, eventMissSigns(events))), len(lint.ConditionQueue(notes, queue, events)), nil
}

// DueCounts says why the notes of a short pass are in it, and how many are left
// for the next one (F-0820).
type DueCounts struct{ Signal, Bare, Left int }

// BuildDreamNotesDue writes the request of the short pass, answered into the
// path answer, and counts its notes. No note in the pass means none waits. Nothing is written.
func BuildDreamNotesDue(repoDir, projDir, cacheDir, focus, answer string, now time.Time) (pass DreamNotesPass, request string, counts DueCounts, err error) {
	due, signs, counts, err := pickDue(repoDir, cacheDir)
	if err != nil || len(due) == 0 {
		return pass, "", counts, err
	}
	picked := make([]store.Note, len(due))
	for i, d := range due {
		picked[i] = d.note
	}
	if pass, err = newDreamNotesPass(repoDir, picked, now); err != nil {
		return pass, "", counts, err
	}
	blocks, cardsErr, err := dreamNoteBlocks(repoDir, projDir, cacheDir, picked, pass.Hashes, dreamNoteData{misses: groupMisses(signs), place: duePlaces(repoDir, due)})
	if err != nil {
		return pass, "", counts, err
	}
	use, err := ComponentUsage(repoDir)
	if err != nil {
		return pass, "", counts, err
	}
	pass.Due, pass.Parts, pass.PartNotes = true, 1, [][]string{dreamBlockIDs(blocks)}
	return pass, dreamNotesDuePrompt(store.DocsLanguage(repoDir), blocks, cardsErr != nil, slices.Sorted(maps.Keys(use)), focus, answer), counts, nil
}

// pickDue is the notes of a short pass: the ones with signals first, then the
// ones that wait for a condition (F-0820), and their count.
func pickDue(repoDir, cacheDir string) (due []dueNote, signs []missSign, counts DueCounts, err error) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, nil, counts, err
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, nil, counts, err
	}
	queue, err := store.LoadDreamProposals(repoDir)
	if err != nil {
		return nil, nil, counts, err
	}
	cited, err := citedMissSigns(repoDir, cacheDir, events)
	if err != nil {
		return nil, nil, counts, err
	}
	signs = append(eventMissSigns(events), cited...)
	all := noteSignals(notes, queue, events, signs)
	due = bySignal(all)
	counts.Signal = len(due)
	bare, err := byReach(repoDir, lint.ConditionQueue(notes, queue, events), events)
	if err != nil {
		return nil, nil, counts, err
	}
	for _, n := range bare {
		if d := all[n.ID]; d != nil && !d.waits() {
			due = append(due, *d)
		}
	}
	counts.Left = max(len(due)-dreamNotesDueMax, 0)
	due = due[:len(due)-counts.Left]
	counts.Signal = min(counts.Signal, len(due))
	counts.Bare = len(due) - counts.Signal
	return due, signs, counts, nil
}

// byReach sorts the notes that wait for a condition: the ones more cards got,
// by the record of their complete, which every machine reads alike; then the
// ones whose components more cards carry; then the newest.
func byReach(repoDir string, notes []store.Note, events []domain.Event) ([]store.Note, error) {
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, err
	}
	reach, use := map[string]int{}, map[string]int{}
	for _, got := range cardGot(events) {
		for id := range got {
			reach[id]++
		}
	}
	for _, f := range features {
		for _, c := range f.Components {
			use[c]++
		}
	}
	weight := func(n store.Note) (sum int) {
		for _, c := range n.Components {
			sum += use[c]
		}
		return sum
	}
	slices.SortFunc(notes, func(a, b store.Note) int {
		return cmp.Or(cmp.Compare(reach[b.ID], reach[a.ID]), cmp.Compare(weight(b), weight(a)),
			b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(b.ID, a.ID))
	})
	return notes, nil
}

// duePlaces is, per note, why it waits and where it showed up before.
func duePlaces(repoDir string, due []dueNote) map[string][]string {
	out := map[string][]string{}
	titles := cardTitles(repoDir)
	ids := make([]string, len(due))
	for i, d := range due {
		ids[i] = d.note.ID
		line := "Since it was written: "
		if !d.reviewed.IsZero() {
			line = "Since its last review, on " + d.reviewed.Format(time.DateOnly) + ": "
		}
		var said []string
		atMoment := "noise on"
		if holdsAtMoment(d.note) {
			atMoment = "noise at its moment on"
		}
		for _, x := range []struct {
			what  string
			cards []string
		}{{atMoment, d.noise}, {"noise before its moment on", d.early}, {"helped on", d.helped}, {"missed on", d.miss.Missed}, {"learned again by", d.miss.Relearned}} {
			if len(x.cards) > 0 {
				said = append(said, x.what+" "+strings.Join(titled(x.cards, titles), ", "))
			}
		}
		if len(said) > 0 {
			out[d.note.ID] = []string{line + strings.Join(said, "; ")}
		}
		if len(domain.WithoutAbout(d.note.When)) == 0 {
			ask := "It does not say when it holds yet: propose its condition in \"when\""
			if d.note.Gist == "" {
				ask += ", and its \"gist\""
			}
			out[d.note.ID] = append(out[d.note.ID], ask+".")
		}
	}
	before, err := notePlacesBefore(repoDir, ids)
	for _, id := range ids {
		if err != nil {
			out[id] = append(out[id], "Its places before: not read (git log failed)")
			continue
		}
		out[id] = append(out[id], before[id]...)
	}
	return out
}

// cardTitles is the title of each card of the project; unread, none has one.
func cardTitles(repoDir string) map[string]string {
	features, _ := store.LoadAllFeatures(repoDir) // unread: the ids go alone (N-0021)
	out := map[string]string{}
	for _, f := range features {
		out[f.ID] = RedactSecrets(oneLine(f.Title))
	}
	return out
}

// titled is cards, each with its title.
func titled(cards []string, titles map[string]string) []string {
	out := make([]string, len(cards))
	for i, c := range cards {
		if out[i] = c; titles[c] != "" {
			out[i] = c + " (" + titles[c] + ")"
		}
	}
	return out
}

// notePlacesBefore is, per note, one line for each place it left, the oldest
// first, from the history of its file: the events do not tell the place a note
// was born with.
func notePlacesBefore(repoDir string, ids []string) (map[string][]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), noteCitationsTimeout)
	defer cancel()
	args := []string{"-C", repoDir, "log", "--reverse", "--format=%x00%H %cs", "--name-only", "--"}
	for _, id := range ids {
		args = append(args, "entities/notes/"+id+".json")
	}
	done := telemetry.Git()
	raw, err := exec.CommandContext(ctx, "git", args...).Output()
	done()
	if err != nil {
		return nil, err
	}
	type version struct{ id, day string }
	var versions []version
	var ask bytes.Buffer
	for _, commit := range strings.Split(string(raw), "\x00")[1:] {
		head, files, _ := strings.Cut(commit, "\n")
		sha, day, _ := strings.Cut(head, " ")
		for _, f := range strings.Fields(files) {
			versions = append(versions, version{strings.TrimSuffix(strings.TrimPrefix(f, "entities/notes/"), ".json"), day})
			fmt.Fprintf(&ask, "%s:%s\n", sha, f)
		}
	}
	cat := exec.CommandContext(ctx, "git", "-C", repoDir, "cat-file", "--batch")
	cat.Stdin = &ask
	done = telemetry.Git()
	blobs, err := cat.Output()
	done()
	if err != nil {
		return nil, err
	}
	out, last := map[string][]string{}, map[string]*store.Note{}
	r := bufio.NewReader(bytes.NewReader(blobs))
	for _, v := range versions {
		n, err := nextNoteBlob(r)
		if err != nil {
			return nil, err
		}
		if n == nil { // deleted in that commit
			continue
		}
		if was := last[v.id]; was != nil && !(sameItems(was.When, n.When) && sameItems(was.Components, n.Components)) {
			out[v.id] = append(out[v.id], fmt.Sprintf("Until %s it showed up on triggers: %s; components: %s", v.day, cmp.Or(strings.Join(was.When, ", "), "none"), cmp.Or(strings.Join(was.Components, ", "), "none")))
		}
		last[v.id] = n
	}
	return out, nil
}

// nextNoteBlob reads one answer of git cat-file --batch; nil for a missing one.
func nextNoteBlob(r *bufio.Reader) (*store.Note, error) {
	head, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	var sha, kind string
	var size int
	if n, _ := fmt.Sscanf(head, "%s %s %d", &sha, &kind, &size); n != 3 {
		return nil, nil
	}
	data := make([]byte, size+1) // git closes it with a line break
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	var note store.Note
	if err := json.Unmarshal(data, &note); err != nil {
		return nil, err
	}
	return &note, nil
}

// dreamDueCriterion is how to judge the place of a note (F-0801).
const dreamDueCriterion = `Read each note below whole and open the code it talks about. Then ask who needs it, and what that person or agent is doing at that moment: the place of the note is that moment. The text is not under review here, and no note leaves.

`

// dreamDueReading is how to read what the request says of each note.
const dreamDueReading = `- The line "Since its last review" (or "Since it was written") says what the cards answered about the place the note has now. Noise before its moment is listed there and did not put it here. An answer the "Cards:" line has and that one does not is about an earlier place, or was seen in that review.
- A note that "does not say when it holds yet" is here for that: give "when" with the moment of whoever needs it. When no moment fits, say why in left_out.
- A note with no edit: or bash: condition has no moment: noise in a context means it showed up where it did not serve, so take that context out. Keep every context where it helped.
- A card that missed the note, or learned again what it says, shows a moment the note does not cover: add it.
- A line "Until <date> it showed up on" is a place the note already left. Do not propose to go back to it, unless the answers since then show that leaving it was the mistake, and then say so in "reason".
- When the place is right and the answers are about something else, change nothing and say why in left_out.
`

// dreamNotesDuePrompt is the request of the short pass: only what a change of
// place needs.
func dreamNotesDuePrompt(l doclang.Lang, notes []dreamNoteBlock, cardsUnread bool, components []string, focus, answer string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are reviewing where %d notes of one project show up. A note is durable knowledge every agent of the project is shown when it matters. Some are here because delivered cards say they arrive where they do not serve, or do not arrive where they are needed; the others do not say yet when they hold. For each one, say where it should show up. A person accepts or rejects each proposal, and no note changes before that.\n\n", len(notes))
	b.WriteString(dreamDueCriterion + dreamCardsRead(cardsUnread) + dreamDueReading)
	if focus = strings.TrimSpace(focus); focus != "" {
		fmt.Fprintf(&b, "\nFocus of this project, from its owner:\n%s\n", focus)
	}
	b.WriteString("\nThe one kind of proposal (field \"kind\"), with \"target\" the N- id it changes and \"reason\" why, in a sentence, for the person who decides:\n" + dreamTriggerAnswer)
	fmt.Fprintf(&b, "\nComponents the project uses: %s\n", orNone(strings.Join(components, ", ")))
	fmt.Fprintf(&b, `
Answer with ONE JSON array, written to %s, and nothing else in it. Each element is one of:
{"kind": "trigger", "target": "N-0001", "when": ["edit:path/from/the/root/**"], "components": ["name"], "gist": "", "reason": ""}
{"kind": "left_out", "target": "N-0001", "text": "N-0001: what you considered", "reason": "why its place stays, or why no condition fits"}
Give one element for each note. cerne drops any other kind.

The notes, the ones with signals first:

`, answer)
	for _, n := range notes {
		b.WriteString(n.block)
	}
	b.WriteString(doclang.Reply(l))
	return b.String()
}
