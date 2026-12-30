package app

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// epicFixture has the open epic E-0001 with F-0001..F-0003 delivered, F-0004
// in development, F-0005 rejected and F-0009 the current card; the log's use
// measure starts at +0.
func epicFixture(t *testing.T) (cache, repo string) {
	t.Helper()
	cache, repo = t.TempDir(), t.TempDir()
	epicCard(t, repo, "E-0001", "", domain.StateInDevelopment)
	epicCard(t, repo, "F-0001", "E-0001", domain.StateImplemented)
	epicCard(t, repo, "F-0002", "E-0001", domain.StateDone)
	epicCard(t, repo, "F-0003", "E-0001", domain.StateDone)
	epicCard(t, repo, "F-0004", "E-0001", domain.StateInDevelopment)
	epicCard(t, repo, "F-0005", "E-0001", domain.StateRejected)
	epicCard(t, repo, "F-0009", "E-0001", domain.StateInDevelopment)
	for _, id := range []string{"N-0001", "N-0002", "N-0003", "N-0004", "N-0005", "N-0006"} {
		seedInformingNote(t, repo, id, nil, domain.NoteActive, ccT0)
	}
	RecordNoteUse(cache, "N-0099", "start", ccAt(0))
	return cache, repo
}

func epicCard(t *testing.T, repo, id, parent string, st domain.FeatureState) {
	t.Helper()
	if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, Parent: parent, State: st, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
}

// received logs a context delivery of the notes to card at +min, one session
// per card.
func received(cache, card string, min int, ids ...string) {
	deliver(cache, min, DeliveryContext, card, "s-"+card, "link", ids...)
}

func opened(cache, card string, min int, note string) {
	RecordNoteUse(cache, note, "s-"+card, ccAt(min))
}

func answer(t *testing.T, repo, card string, min int, helped, noise string) {
	t.Helper()
	ev := domain.NewEvent(card, eventNoteFeedback, map[string]string{"helped": helped, "noise": noise}, "agent")
	ev.At = ccAt(min)
	if err := store.AppendEvent(repo, ev); err != nil {
		t.Fatal(err)
	}
}

func wantCut(t *testing.T, cache, repo, card string, want ...string) {
	t.Helper()
	cut, epic := NoteCut(cache, repo, card, nil, ccAt(1000))
	got := slices.Sorted(maps.Keys(cut))
	if !slices.Equal(got, want) {
		t.Fatalf("cut of %s = %v, want %v", card, got, want)
	}
	if len(want) > 0 && epic != "E-0001" {
		t.Fatalf("epic = %q, want E-0001", epic)
	}
}

// F-0717 crit. 1, 4: the newest standing answer of the siblings that cite the
// note decides, and a sibling reading it after a noise answer brings it back.
func TestEpicNoteCutDeclaredNoise(t *testing.T) {
	cache, repo := epicFixture(t)
	answer(t, repo, "F-0001", 10, "", "N-0001,N-0002,N-0003,N-0004,N-0006")
	answer(t, repo, "F-0002", 20, "N-0002", "")      // another card: helped, later
	answer(t, repo, "F-0004", 30, "N-0001", "")      // in development: counts for nothing
	answer(t, repo, "F-0003", 5, "", "N-0005")       // replaced below
	answer(t, repo, "F-0003", 15, "N-0006", "")      // the whole answer: N-0005 is gone
	answer(t, repo, "F-0009", 40, "", "N-0005")      // the card itself is no sibling
	received(cache, "F-0002", 2, "N-0003", "N-0004") // then:
	opened(cache, "F-0002", 12, "N-0003")            // read after the noise: back
	opened(cache, "F-0002", 9, "N-0004")             // read before the noise: still out
	wantCut(t, cache, repo, "F-0009", "N-0001", "N-0004")

	answer(t, repo, "F-0001", 50, "N-0001", "N-0004") // the same card changes its answer
	wantCut(t, cache, repo, "F-0009", "N-0004")
}

// F-0717 crit. 1, 4: at one instant helped wins over noise, and a read is not
// after the noise answer, so the note stays cut.
func TestEpicNoteCutTies(t *testing.T) {
	cache, repo := epicFixture(t)
	answer(t, repo, "F-0001", 10, "", "N-0001,N-0002")
	answer(t, repo, "F-0002", 10, "N-0001", "")
	received(cache, "F-0003", 2, "N-0002")
	opened(cache, "F-0003", 10, "N-0002")
	wantCut(t, cache, repo, "F-0009", "N-0002")
}

// F-0717 crit. 1, 4: with no answer, the two siblings that received the note
// last must both have left it unread.
func TestEpicNoteCutIgnored(t *testing.T) {
	cache, repo := epicFixture(t)
	received(cache, "F-0001", 1, "N-0001", "N-0002", "N-0003", "N-0004", "N-0005")
	received(cache, "F-0002", 2, "N-0002", "N-0003", "N-0004", "N-0005")
	received(cache, "F-0003", 3, "N-0003")
	opened(cache, "F-0003", 4, "N-0003") // a third one read it: back
	// Read after a later delivery of another card or channel in the same
	// session: still a read of the sibling.
	deliver(cache, 5, DeliveryEdit, "a.go", "s-F-0001", "", "N-0004")
	deliver(cache, 6, DeliveryContext, "F-0009", "s-F-0002", "link", "N-0005")
	opened(cache, "F-0001", 7, "N-0004")
	opened(cache, "F-0002", 8, "N-0005")
	// Not siblings that count.
	received(cache, "F-0004", 9, "N-0001")
	received(cache, "F-0005", 9, "N-0001")
	wantCut(t, cache, repo, "F-0009", "N-0002")
}

// F-0717 crit. 1: the two latest decide, even after an older read.
func TestEpicNoteCutTwoLatest(t *testing.T) {
	cache, repo := epicFixture(t)
	received(cache, "F-0001", 1, "N-0001")
	opened(cache, "F-0001", 2, "N-0001")
	received(cache, "F-0002", 3, "N-0001")
	received(cache, "F-0003", 4, "N-0001")
	wantCut(t, cache, repo, "F-0009", "N-0001")
}

// F-0717 crit. 1: the siblings are ordered by the last delivery each received,
// not the first.
func TestEpicNoteCutOrdersByLastDelivery(t *testing.T) {
	cache, repo := epicFixture(t)
	received(cache, "F-0001", 1, "N-0001")
	received(cache, "F-0002", 2, "N-0001")
	received(cache, "F-0003", 3, "N-0001")
	received(cache, "F-0001", 10, "N-0001")
	opened(cache, "F-0001", 11, "N-0001")
	wantCut(t, cache, repo, "F-0009")
}

// F-0717 crit. 1: a delivery whose reading could not be measured is not one
// received; a lowercase target is the same card.
func TestEpicNoteCutUnmeasurableDeliveries(t *testing.T) {
	cache, repo := epicFixture(t)
	deliver(cache, -5, DeliveryContext, "F-0001", "old", "link", "N-0001")
	deliver(cache, -4, DeliveryContext, "F-0002", "old2", "link", "N-0001")
	deliver(cache, 1, DeliveryContext, "F-0001", "", "link", "N-0002")
	deliver(cache, 2, DeliveryContext, "F-0002", "", "link", "N-0002")
	deliver(cache, 3, DeliveryContext, "f-0001", "a", "link", "n-0003")
	deliver(cache, 4, DeliveryContext, "f-0002", "b", "link", "n-0003")
	wantCut(t, cache, repo, "f-0009", "N-0003")
}

// F-0717 crit. 3: what the card links itself stays; what only the epic links
// may leave.
func TestEpicNoteCutKeepsTheCardsOwnNotes(t *testing.T) {
	cache, repo := epicFixture(t)
	noisy := []string{"N-0001", "N-0002", "N-0003", "N-0004", "N-0005", "N-0006"}
	answer(t, repo, "F-0001", 10, "", strings.Join(noisy, ","))
	writeSlot(t, repo, "F-0009", "spec", "Segue [[N-0001]] no problema.")
	writeSlot(t, repo, "F-0009", "plan", "Passo 1 conforme [[N-0002]].")
	writeSlot(t, repo, "F-0009", "result", "Aprendizado em [[N-0003]].")
	seedInformingNote(t, repo, "N-0004", []string{"F-0009"}, domain.NoteActive, ccT0)
	seedInformingNote(t, repo, "N-0006", []string{"E-0001"}, domain.NoteActive, ccT0)
	if err := store.SaveLinkSuggestions(repo, []store.LinkSuggestion{
		{N: 1, From: "N-0005", To: "F-0009", Status: store.LinkAccepted},
	}); err != nil {
		t.Fatal(err)
	}
	wantCut(t, cache, repo, "F-0009", "N-0006")
	if err := store.SaveLinkSuggestions(repo, []store.LinkSuggestion{
		{N: 1, From: "F-0009", To: "N-0005", Status: store.LinkAccepted},
	}); err != nil {
		t.Fatal(err)
	}
	wantCut(t, cache, repo, "F-0009", "N-0006")
}

func writeSlot(t *testing.T, repo, id, slot, text string) {
	t.Helper()
	p := FeatureDocPath(repo, id, slot+".md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# "+id+"\n\n## Problema\n\n"+text+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F-0717 crit. 1, 6: a closed epic, a card with no parent and a card of
// another epic are cut nothing.
func TestEpicNoteCutOnlyWithinAnOpenEpic(t *testing.T) {
	cache, repo := epicFixture(t)
	answer(t, repo, "F-0001", 10, "", "N-0001")
	epicCard(t, repo, "F-0010", "", domain.StateInDevelopment)
	epicCard(t, repo, "E-0002", "", domain.StateApproved)
	epicCard(t, repo, "F-0011", "E-0002", domain.StateInDevelopment)
	wantCut(t, cache, repo, "F-0009", "N-0001")
	wantCut(t, cache, repo, "F-0010")
	wantCut(t, cache, repo, "F-0011")
	for _, st := range []domain.FeatureState{domain.StateImplemented, domain.StateDone, domain.StateRejected, domain.StateSuperseded} {
		epicCard(t, repo, "E-0001", "", st)
		wantCut(t, cache, repo, "F-0009")
	}
}

// F-0717 crit. 7: a missing log still applies the declared noise; a log, an
// event file or an answer that cannot be read cuts nothing; a torn line of
// another type holds no answer.
func TestEpicNoteCutUnreadable(t *testing.T) {
	cache, repo := epicFixture(t)
	answer(t, repo, "F-0001", 10, "", "N-0001")
	log := filepath.Join(cache, deliveryFile)
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	wantCut(t, cache, repo, "F-0009", "N-0001")
	if err := os.Mkdir(log, 0o755); err != nil {
		t.Fatal(err)
	}
	wantCut(t, cache, repo, "F-0009")
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	RecordNoteUse(cache, "N-0099", "start", ccAt(0))
	received(cache, "F-0001", 1, "N-0002") // ignored by two: a cut the events do not feed
	received(cache, "F-0002", 2, "N-0002")
	wantCut(t, cache, repo, "F-0009", "N-0001", "N-0002")
	torn := filepath.Join(repo, "events", "9999-99.ndjson")
	write := func(line string) {
		if err := os.WriteFile(torn, []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"type":"feature.started",` + "\n")
	wantCut(t, cache, repo, "F-0009", "N-0001", "N-0002")
	write(`{"type":"feature.note_feedback",` + "\n")
	wantCut(t, cache, repo, "F-0009")
	if err := os.Remove(torn); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "gone"), torn); err != nil {
		t.Skip(err)
	}
	wantCut(t, cache, repo, "F-0009")
}

// F-0743 crit. 1: a group that rejects by a noise answer marks the rejection;
// two unread deliveries do not; one group of each still marks it.
func TestNoteCutSaysNoise(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	receivedIn(cache, "F-0101", 1, "path:a.go", "N-0001", "N-0002", "N-0003")
	receivedIn(cache, "F-0102", 2, "path:a.go", "N-0002")
	answerIn(t, repo, "F-0101", 3, "", "N-0001,N-0003", map[string][]string{"N-0001": {"path:a.go"}})
	received(cache, "F-0001", 4, "N-0003") // the siblings, unread
	received(cache, "F-0002", 5, "N-0003")
	answer(t, repo, "F-0003", 6, "", "N-0004")
	cut, _ := NoteCut(cache, repo, "F-0009", inPath, ccAt(100))
	want := map[string]NoteRejection{
		"N-0001": {Context: true, Noise: true},
		"N-0002": {Context: true},
		"N-0003": {Epic: true},
		"N-0004": {Epic: true, Noise: true},
	}
	if !maps.Equal(cut, want) {
		t.Fatalf("cut = %+v, want %+v", cut, want)
	}
	// One group by answer, the other by unread deliveries.
	answerIn(t, repo, "F-0101", 7, "", "N-0003", map[string][]string{"N-0003": {"path:a.go"}})
	cut, _ = NoteCut(cache, repo, "F-0009", inPath, ccAt(100))
	if got, both := cut["N-0003"], (NoteRejection{Epic: true, Context: true, Noise: true}); got != both {
		t.Fatalf("N-0003 = %+v, want %+v", got, both)
	}
}

// F-0743 crit. 4: the notes a delivered card said helped it, in the same
// component; a path, another card state or the card itself does not count.
func TestPackNoteCutHelped(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	contexts := map[string]string{"N-0001": "component:x", "N-0002": "component:x"}
	answerIn(t, repo, "F-0101", 1, "N-0001,N-0003", "", map[string][]string{"N-0001": {"component:x"}, "N-0003": {"path:a.go"}})
	answerIn(t, repo, "F-0104", 2, "N-0002", "", map[string][]string{"N-0002": {"component:x"}}) // in development
	answerIn(t, repo, "F-0009", 3, "N-0004", "", map[string][]string{"N-0004": {"component:x"}}) // itself
	got := PackNoteCut(cache, repo, "F-0009", contexts, ccAt(100)).Helped
	if want := map[NoteContext]bool{{Note: "N-0001", Context: "component:x"}: true}; !maps.Equal(got, want) {
		t.Fatalf("helped = %v, want %v", got, want)
	}
}

// F-0743 crit. 7: a log or events that cannot be read reject nothing.
func TestPackNoteCutUnreadable(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	contexts := map[string]string{"N-0001": "component:x"}
	answerIn(t, repo, "F-0101", 1, "", "N-0001", map[string][]string{"N-0001": {"component:x"}})
	if got := PackNoteCut(cache, repo, "F-0009", contexts, ccAt(100)); !got.Cut["N-0001"].Noise {
		t.Fatalf("cut = %+v", got)
	}
	log := filepath.Join(cache, deliveryFile)
	_ = os.Remove(log)
	if err := os.Mkdir(log, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := PackNoteCut(cache, repo, "F-0009", contexts, ccAt(100)); len(got.Cut)+len(got.Helped) != 0 {
		t.Fatalf("unreadable log: %+v", got)
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "events", "9999-99.ndjson"), []byte(`{"type":"feature.note_feedback",`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := PackNoteCut(cache, repo, "F-0009", contexts, ccAt(100)); len(got.Cut)+len(got.Helped) != 0 {
		t.Fatalf("unreadable events: %+v", got)
	}
}

// F-0800: the history of the notes decodes the use and context lines alone, and
// every other reader still gets the whole log.
func TestLoadNoteLogOfSomeChannels(t *testing.T) {
	cache := t.TempDir()
	for i, channel := range []string{DeliveryContext, DeliveryReminder, "bash", DeliveryUse, "edit"} {
		deliver(cache, i, channel, "F-0001", "s", "", "N-0001")
	}
	channels := func(want ...string) (got []string) {
		log, err := loadNoteLog(cache, want...)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range log {
			got = append(got, d.Channel)
		}
		return got
	}
	if got := channels(DeliveryUse, DeliveryContext); !slices.Equal(got, []string{DeliveryContext, DeliveryUse}) {
		t.Errorf("two channels: %v", got)
	}
	if got := channels(); len(got) != 5 {
		t.Errorf("no channel named is the whole log: %v", got)
	}
}
