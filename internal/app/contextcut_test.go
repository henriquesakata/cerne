package app

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const day = 24 * 60 // minutes

var (
	byEpic    = NoteRejection{Epic: true}
	byContext = NoteRejection{Context: true}
	byBoth    = NoteRejection{Epic: true, Context: true}
	inPath    = map[string]string{"plat:N-0001": "path:a.go", "plat:N-0002": "path:a.go", "plat:N-0003": "path:a.go", "plat:N-0004": "path:a.go", "plat:N-0005": "path:a.go"}
)

// ctxCutFixture is epicFixture with delivered cards outside the epic: F-0101
// to F-0103 (no epic) and F-0201 (another one), and F-0104 in development.
func ctxCutFixture(t *testing.T) (cache, repo string) {
	t.Helper()
	cache, repo = epicFixture(t)
	for _, id := range []string{"F-0101", "F-0102", "F-0103"} {
		epicCard(t, repo, id, "", domain.StateImplemented)
	}
	epicCard(t, repo, "F-0104", "", domain.StateInDevelopment)
	epicCard(t, repo, "E-0002", "", domain.StateInDevelopment)
	epicCard(t, repo, "F-0201", "E-0002", domain.StateDone)
	return cache, repo
}

func receivedIn(cache, card string, min int, context string, ids ...string) {
	deliver(cache, min, DeliveryContext, card, "s-"+card, context, ids...)
}

// answerIn is a feedback event as RecordNoteFeedback writes it, with the
// contexts of each cited note.
func answerIn(t *testing.T, repo, card string, min int, helped, noise string, contexts map[string][]string) {
	t.Helper()
	raw, err := json.Marshal(contexts)
	if err != nil {
		t.Fatal(err)
	}
	ev := domain.NewEvent(card, eventNoteFeedback, map[string]string{"helped": helped, "noise": noise, "contexts": string(raw)}, "agent")
	ev.At = ccAt(min)
	if err := store.AppendEvent(repo, ev); err != nil {
		t.Fatal(err)
	}
}

func wantRejected(t *testing.T, cache, repo, card string, contexts map[string]string, min int, want map[string]NoteRejection) {
	t.Helper()
	cut := groupCut(cache, repo, card, contexts, ccAt(min)).Cut
	for n, r := range cut { // which groups; why they reject is F-0743's
		r.Noise = false
		cut[n] = r
	}
	if !maps.Equal(cut, want) {
		t.Fatalf("cut of %s = %+v, want %+v", card, cut, want)
	}
}

// F-0717 crit. 1: the last two delivered cards of the project that got the
// note in the same context and did not read it reject it, epic or not.
func TestNoteCutContextIgnored(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	receivedIn(cache, "F-0101", 1, "path:a.go", "plat:N-0001", "plat:N-0003", "plat:N-0004")
	receivedIn(cache, "F-0201", 2, "path:a.go", "plat:N-0001")
	receivedIn(cache, "F-0102", 3, "path:a.go", "plat:N-0002")
	receivedIn(cache, "F-0103", 4, "component:x", "plat:N-0002") // another context
	receivedIn(cache, "F-0104", 5, "path:a.go", "plat:N-0003")   // in development
	receivedIn(cache, "F-0009", 6, "path:a.go", "plat:N-0004")   // the card itself
	wantRejected(t, cache, repo, "F-0009", inPath, 100, map[string]NoteRejection{"plat:N-0001": byContext})
	// A card with no epic runs the group too; the reminder, with no context, does not.
	epicCard(t, repo, "F-0010", "", domain.StateApproved)
	wantRejected(t, cache, repo, "F-0010", inPath, 100, map[string]NoteRejection{"plat:N-0001": byContext})
	wantRejected(t, cache, repo, "F-0010", nil, 100, nil)
	// A card under a closed epic too.
	epicCard(t, repo, "E-0001", "", domain.StateDone)
	wantRejected(t, cache, repo, "F-0009", inPath, 100, map[string]NoteRejection{"plat:N-0001": byContext})
}

// F-0717 crit. 1: a card that got the note in two contexts counts in each.
func TestNoteCutContextTwoContexts(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	receivedIn(cache, "F-0101", 1, "path:a.go", "plat:N-0001")
	receivedIn(cache, "F-0101", 2, "component:x", "plat:N-0001")
	receivedIn(cache, "F-0102", 3, "path:a.go", "plat:N-0001")
	wantRejected(t, cache, repo, "F-0009", inPath, 100, map[string]NoteRejection{"plat:N-0001": byContext})
	wantRejected(t, cache, repo, "F-0009", map[string]string{"plat:N-0001": "component:x"}, 100, nil)
}

// F-0717 crit. 1, 4: a noise answer counts in the contexts it recorded for the
// note; helped after it, or a read after it, ends the rejection.
func TestNoteCutContextNoise(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	answerIn(t, repo, "F-0101", 10, "", "plat:N-0001,plat:N-0002,plat:N-0003", map[string][]string{
		"plat:N-0001": {"path:a.go"}, "plat:N-0002": {"component:x"}, "plat:N-0003": {"component:x", "path:a.go"}})
	wantRejected(t, cache, repo, "F-0009", inPath, 100, map[string]NoteRejection{"plat:N-0001": byContext, "plat:N-0003": byContext})
	answerIn(t, repo, "F-0102", 20, "plat:N-0001", "", map[string][]string{"plat:N-0001": {"path:a.go"}})
	receivedIn(cache, "F-0103", 2, "path:a.go", "plat:N-0003")
	opened(cache, "F-0103", 30, "plat:N-0003")
	wantRejected(t, cache, repo, "F-0009", inPath, 100, nil)
}

// F-0717 crit. 4: the context group forgets after 30 days, deliveries and
// answers alike; the epic group does not.
func TestNoteCutContextWindow(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	receivedIn(cache, "F-0101", 1, "path:a.go", "plat:N-0001")
	receivedIn(cache, "F-0102", 1, "path:a.go", "plat:N-0001")
	answerIn(t, repo, "F-0103", 1, "", "plat:N-0002", map[string][]string{"plat:N-0002": {"path:a.go"}})
	receivedIn(cache, "F-0001", 1, "path:a.go", "plat:N-0003")
	receivedIn(cache, "F-0002", 1, "path:a.go", "plat:N-0003")
	wantRejected(t, cache, repo, "F-0009", inPath, 1+29*day, map[string]NoteRejection{"plat:N-0001": byContext, "plat:N-0002": byContext, "plat:N-0003": byBoth})
	wantRejected(t, cache, repo, "F-0009", inPath, 1+31*day, map[string]NoteRejection{"plat:N-0003": byEpic})
}

// F-0717 crit. 1, 4: each group decides alone; a read in one does not clear the
// other, and a sibling is also a card of the context.
func TestNoteCutEachGroupAlone(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	// plat:N-0001: the epic only (another context). plat:N-0002: the context only.
	// plat:N-0003: both, a sibling counting in each. plat:N-0004: ignored by the epic,
	// read lately by the context.
	receivedIn(cache, "F-0001", 1, "component:x", "plat:N-0001")
	receivedIn(cache, "F-0002", 2, "component:x", "plat:N-0001")
	receivedIn(cache, "F-0101", 3, "path:a.go", "plat:N-0002")
	receivedIn(cache, "F-0102", 4, "path:a.go", "plat:N-0002")
	receivedIn(cache, "F-0003", 5, "path:a.go", "plat:N-0003")
	receivedIn(cache, "F-0201", 6, "path:a.go", "plat:N-0003")
	answer(t, repo, "F-0001", 7, "", "plat:N-0003") // a sibling's noise with no context recorded
	receivedIn(cache, "F-0001", 8, "path:a.go", "plat:N-0004")
	receivedIn(cache, "F-0002", 9, "path:a.go", "plat:N-0004")
	receivedIn(cache, "F-0103", 20, "path:a.go", "plat:N-0004")
	opened(cache, "F-0103", 21, "plat:N-0004")
	wantRejected(t, cache, repo, "F-0009", inPath, 100, map[string]NoteRejection{
		"plat:N-0001": byEpic, "plat:N-0002": byContext, "plat:N-0003": byBoth, "plat:N-0004": byEpic})
}

// F-0717 crit. 7: a log or events that cannot
// be read cut nothing in either group.
func TestNoteCutContextOwnAndUnreadable(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	answerIn(t, repo, "F-0101", 10, "", "plat:N-0001,plat:N-0002", map[string][]string{"plat:N-0001": {"path:a.go"}, "plat:N-0002": {"path:a.go"}})
	wantRejected(t, cache, repo, "F-0009", inPath, 100, map[string]NoteRejection{"plat:N-0001": byContext, "plat:N-0002": byContext})
	log := filepath.Join(cache, deliveryFile)
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	wantRejected(t, cache, repo, "F-0009", inPath, 100, map[string]NoteRejection{"plat:N-0001": byContext, "plat:N-0002": byContext}) // missing log
	if err := os.Mkdir(log, 0o755); err != nil {
		t.Fatal(err)
	}
	wantRejected(t, cache, repo, "F-0009", inPath, 100, nil)
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "gone"), filepath.Join(repo, "events", "9999-99.ndjson")); err != nil {
		t.Fatal(err)
	}
	wantRejected(t, cache, repo, "F-0009", inPath, 100, nil)
}

// F-0717 crit. 1: a card read the note when any of its deliveries was followed
// by the read, not only the ones in the context that puts it in the group.
func TestNoteCutContextReadInAnotherContext(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	for i, card := range []string{"F-0101", "F-0102"} {
		deliver(cache, 1+i, DeliveryContext, card, "a-"+card, "path:a.go", "plat:N-0001")
		deliver(cache, 5+i, DeliveryContext, card, "b-"+card, "component:x", "plat:N-0001")
		RecordNoteUse(cache, "plat:N-0001", "b-"+card, ccAt(8+i))
	}
	wantRejected(t, cache, repo, "F-0009", inPath, 100, nil)
}

// F-0717 crit. 4: a read after the noise answer lifts it, whatever the context
// of the delivery it followed.
func TestNoteCutContextNoiseLiftedByReadInAnotherContext(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	answerIn(t, repo, "F-0101", 10, "", "plat:N-0001", map[string][]string{"plat:N-0001": {"path:a.go"}})
	deliver(cache, 2, DeliveryContext, "F-0102", "a", "path:a.go", "plat:N-0001")
	wantRejected(t, cache, repo, "F-0009", inPath, 100, map[string]NoteRejection{"plat:N-0001": byContext})
	deliver(cache, 11, DeliveryContext, "F-0102", "b", "component:x", "plat:N-0001")
	RecordNoteUse(cache, "plat:N-0001", "b", ccAt(12))
	wantRejected(t, cache, repo, "F-0009", inPath, 100, nil)
}

// F-0717 crit. 1: an answer that cites the note, helped too, leaves the ignored
// rule out, in each group.
func TestNoteCutAnswerSuppressesIgnored(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	answer(t, repo, "F-0001", 10, "plat:N-0002", "")
	received(cache, "F-0002", 1, "plat:N-0002")
	received(cache, "F-0003", 2, "plat:N-0002")
	answerIn(t, repo, "F-0101", 10, "plat:N-0001", "", map[string][]string{"plat:N-0001": {"path:a.go"}})
	receivedIn(cache, "F-0102", 3, "path:a.go", "plat:N-0001")
	receivedIn(cache, "F-0103", 4, "path:a.go", "plat:N-0001")
	wantRejected(t, cache, repo, "F-0009", inPath, 100, nil)
}

// F-0717 crit. 1: the asking card, delivered or not, is in neither group.
func TestNoteCutTheAskingCardDoesNotCount(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	received(cache, "F-0001", 1, "plat:N-0002") // a sibling and, below, the asking card
	received(cache, "F-0002", 2, "plat:N-0002")
	wantRejected(t, cache, repo, "F-0001", nil, 100, nil)
	receivedIn(cache, "F-0101", 3, "path:a.go", "plat:N-0001")
	receivedIn(cache, "F-0102", 4, "path:a.go", "plat:N-0001")
	wantRejected(t, cache, repo, "F-0101", inPath, 100, nil)
}

// F-0717 crit. 1: a link groups no cards, so what two delivered cards ignored,
// or called noise, by link stays; only the epic group can reject it.
func TestNoteCutLinkHasNoContextGroup(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	byLink := map[string]string{"plat:N-0001": "link", "plat:N-0002": "link"}
	receivedIn(cache, "F-0101", 1, "link", "plat:N-0001")
	receivedIn(cache, "F-0102", 2, "link", "plat:N-0001")
	answerIn(t, repo, "F-0103", 10, "", "plat:N-0002", map[string][]string{"plat:N-0002": {"link"}})
	wantRejected(t, cache, repo, "F-0009", byLink, 100, nil)
	received(cache, "F-0001", 3, "plat:N-0001")
	received(cache, "F-0002", 4, "plat:N-0001")
	wantRejected(t, cache, repo, "F-0009", byLink, 100, map[string]NoteRejection{"plat:N-0001": byEpic})
	// An answer with an empty context matches no note, not even one without a group.
	answerIn(t, repo, "F-0103", 11, "", "plat:N-0002", map[string][]string{"plat:N-0002": {""}})
	wantRejected(t, cache, repo, "F-0009", map[string]string{"plat:N-0001": "path:x.go", "plat:N-0002": "link"}, 100, map[string]NoteRejection{"plat:N-0001": byEpic})
}
