package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// feedbackFixture has F-0001 (implemented) and F-0002 (in development): s1
// works on F-0001 from +10m and on F-0002 from +20m, s2 on F-0001 from +0m.
func feedbackFixture(t *testing.T) (cache, repo string) {
	t.Helper()
	cache, repo = t.TempDir(), t.TempDir()
	for id, st := range map[string]domain.FeatureState{"F-0001": domain.StateImplemented, "F-0002": domain.StateInDevelopment} {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, State: st, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
			t.Fatal(err)
		}
	}
	for _, b := range []struct {
		sess, card string
		min        int
	}{{"s1", "F-0001", 10}, {"s1", "F-0002", 20}, {"s2", "F-0001", 0}} {
		if err := cost.AppendBind(cache, cost.Bind{Session: b.sess, Entity: b.card, Harness: cost.HarnessClaudeCode, TS: ccAt(b.min)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"N-0001", "N-0002", "N-0003", "N-0004", "N-0005"} {
		seedInformingNote(t, repo, id, nil, domain.NoteActive, ccT0)
	}
	return cache, repo
}

func deliver(cache string, min int, channel, target, sess, context string, ids ...string) {
	ctx := map[string]string{}
	for _, id := range ids {
		ctx[id] = context
	}
	RecordContextDeliveries(cache, ccAt(min), channel, target, sess, ids, ctx)
}

// F-0710 crit. 1, 2: the notes of a card are those delivered to a main session
// while it was bound to it (or before the card it binds next); read ones come
// first, then the most shown, and a delivery with no context takes the file of
// an edit, else its channel. A bash target never leaves the log.
func TestShownNotesOfACard(t *testing.T) {
	cache, repo := feedbackFixture(t)
	deliver(cache, 1, DeliveryReminder, "", "s1", "", "N-0001")                 // before s1's first bind: counts on it
	deliver(cache, 11, DeliveryEdit, "a/b.go", "s1", "", "N-0002")              // old line, edit
	deliver(cache, 12, DeliveryBash, "curl -H tok", "s2", "", "N-0002")         // second session, same card
	deliver(cache, 13, DeliveryContext, "F-0001", "s2", "", "N-0002", "N-0003") // old line, context pack
	deliver(cache, 14, DeliveryContext, "F-0001", "s2", "link", "n-0003")       // recorded context, lowercase id
	deliver(cache, 21, DeliveryContext, "F-0002", "s1", "link", "N-0004")       // s1 moved on to F-0002
	deliver(cache, 15, DeliveryContext, "F-0001", "", "link", "N-0004")         // no session
	RecordNoteUse(cache, "N-0001", "s1", ccAt(2))
	RecordNoteUse(cache, "N-0005", "s1", ccAt(16)) // read, never delivered
	seedInformingNote(t, repo, "N-0003", nil, domain.NoteSuperseded, ccT0)

	got, err := ShownNotes(cache, repo, "f-0001")
	if err != nil {
		t.Fatal(err)
	}
	want := []ShownNote{
		{ID: "N-0001", Title: "N-0001", Active: true, Shown: 1, Read: true, Contexts: []string{"prompt"}},
		// F-0824 crit. 5: read and never delivered.
		{ID: "N-0005", Title: "N-0005", Active: true, Read: true, Unshown: true, Contexts: []string{"search"}},
		{ID: "N-0002", Title: "N-0002", Active: true, Shown: 3, Contexts: []string{"bash", "context", "path:a/b.go"}},
		{ID: "N-0003", Title: "N-0003", Shown: 2, Contexts: []string{"context", "link"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ShownNotes = %+v\nwant %+v", got, want)
	}
}

// F-0710 crit. 1, 6: no log, or an unreadable one, is no note and no error.
func TestShownNotesWithoutALog(t *testing.T) {
	cache, repo := feedbackFixture(t)
	for range 2 {
		if got, err := ShownNotes(cache, repo, "F-0001"); err != nil || len(got) != 0 {
			t.Fatalf("ShownNotes = %+v, %v", got, err)
		}
		if err := os.Mkdir(filepath.Join(cache, deliveryFile), 0o755); err != nil && !os.IsExist(err) {
			t.Fatal(err)
		}
	}
}

// feedbackBackend is feedbackFixture on a real backend: F-0001 implemented,
// F-0002 in development, F-0003 done and the epic E-0001, with N-0001..3
// shown on F-0001 and on F-0003.
func feedbackBackend(t *testing.T) (cache, repo, proj string) {
	t.Helper()
	repo, proj, _ = newFeatureBackend(t)
	cache = t.TempDir()
	for id, st := range map[string]domain.FeatureState{"F-0001": domain.StateImplemented, "F-0002": domain.StateInDevelopment,
		"F-0003": domain.StateDone, "E-0001": domain.StateImplemented} {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, State: st, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"N-0001", "N-0002", "N-0003", "N-0004"} {
		seedInformingNote(t, repo, id, nil, domain.NoteActive, ccT0)
	}
	if _, err := gitback.CommitAndPush(repo, "fixture"); err != nil {
		t.Fatal(err)
	}
	for i, card := range []string{"F-0001", "F-0003"} {
		sess := "s" + card
		if err := cost.AppendBind(cache, cost.Bind{Session: sess, Entity: card, Harness: cost.HarnessClaudeCode, TS: ccAt(i)}); err != nil {
			t.Fatal(err)
		}
		deliver(cache, 5, DeliveryContext, card, sess, "link", "N-0001", "N-0002")
		deliver(cache, 6, DeliveryEdit, "a.go", sess, "", "N-0001", "N-0003")
	}
	return cache, repo, proj
}

func feedbackEvents(t *testing.T, repo string) []domain.Event {
	t.Helper()
	all, err := store.ReadEvents(repo)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(e domain.Event) bool { return e.Type != "feature.note_feedback" })
}

// F-0710 crit. 3, 5: one event and one commit per answer, with the contexts
// each cited note was shown in; the newest answer of a card replaces the
// earlier one whole, and the counts are per context, in cards.
func TestNoteFeedbackRecordsAndCounts(t *testing.T) {
	cache, repo, proj := feedbackBackend(t)
	before := headCommits(t, repo)
	if _, _, _, err := RecordNoteFeedback(repo, proj, cache, "f-0001", []string{"n-0001", "N-0001"}, []string{"N-0002", "N-0003"}, "", nil, ccAt(30)); err != nil {
		t.Fatal(err)
	}
	if got := headCommits(t, repo) - before; got != 1 {
		t.Fatalf("commits = %d, want 1", got)
	}
	ev := feedbackEvents(t, repo)
	if len(ev) != 1 || ev[0].EntityID != "F-0001" || ev[0].Payload["helped"] != "N-0001" || ev[0].Payload["noise"] != "N-0002,N-0003" {
		t.Fatalf("events = %+v", ev)
	}
	if got := ev[0].Payload["contexts"]; got != `{"N-0001":["link","path:a.go"],"N-0002":["link"],"N-0003":["path:a.go"]}` {
		t.Fatalf("contexts = %s", got)
	}
	// F-0003 says N-0001 helped too; then F-0001 is answered again: N-0002
	// changes side and N-0003 is withdrawn.
	if _, _, _, err := RecordNoteFeedback(repo, proj, cache, "F-0003", []string{"N-0001"}, nil, "", nil, ccAt(31)); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := RecordNoteFeedback(repo, proj, cache, "F-0001", []string{"N-0002"}, []string{"N-0001"}, "", nil, ccAt(32)); err != nil {
		t.Fatal(err)
	}
	for note, want := range map[string][]ContextFeedback{
		"n-0001": {{"link", 1, 1, 0}, {"path:a.go", 1, 1, 0}},
		"N-0002": {{"link", 1, 0, 0}},
		"N-0003": nil,
	} {
		got, err := NoteFeedback(repo, note)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("NoteFeedback(%s) = %+v, %v; want %+v", note, got, err, want)
		}
	}
}

// F-0710 crit. 4: each refusal is all or nothing, every reason reported.
func TestNoteFeedbackRefusals(t *testing.T) {
	cache, repo, proj := feedbackBackend(t)
	before := headCommits(t, repo)
	for name, c := range map[string]struct {
		card          string
		helped, noise []string
		want          []error
	}{
		"not shown":   {"F-0001", []string{"N-0001", "N-0004"}, nil, []error{errNoteNotShown}},
		"both sides":  {"F-0001", []string{"N-0001"}, []string{"n-0001"}, []error{errNoteOnBothSides}},
		"empty":       {"F-0001", nil, nil, []error{errEmptyFeedback}},
		"epic":        {"E-0001", []string{"N-0001"}, nil, []error{errFeedbackEpic}},
		"not done":    {"F-0002", []string{"N-0001"}, nil, []error{errFeedbackState}},
		"no card":     {"F-0099", []string{"N-0001"}, nil, []error{ErrNoSuchFeature}},
		"all at once": {"F-0001", []string{"N-0001", "N-0004"}, []string{"N-0001"}, []error{errNoteNotShown, errNoteOnBothSides}},
	} {
		_, _, _, err := RecordNoteFeedback(repo, proj, cache, c.card, c.helped, c.noise, "", nil, ccAt(30))
		for _, want := range c.want {
			if !errors.Is(err, want) {
				t.Errorf("%s: err = %v, want %v", name, err, want)
			}
		}
	}
	if got := headCommits(t, repo); got != before || len(feedbackEvents(t, repo)) != 0 {
		t.Errorf("a refusal wrote to the backend: %d commits, was %d", got, before)
	}
}

// F-0710 crit. 4: a shown note superseded afterwards is still accepted.
func TestNoteFeedbackAcceptsASupersededNote(t *testing.T) {
	cache, repo, proj := feedbackBackend(t)
	seedInformingNote(t, repo, "N-0001", nil, domain.NoteSuperseded, ccT0)
	if _, err := gitback.CommitAndPush(repo, "supersede"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := RecordNoteFeedback(repo, proj, cache, "F-0001", []string{"N-0001"}, nil, "", nil, ccAt(30)); err != nil {
		t.Fatal(err)
	}
	if ev := feedbackEvents(t, repo); len(ev) != 1 {
		t.Fatalf("events = %+v", ev)
	}
}

func headCommits(t *testing.T, repo string) int {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "rev-list", "--count", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// F-0710 crit. 2: a context delivery belongs to the card it names, though the
// session is still bound to another card or to a work with no ref: the start
// logs its notes before the hook binds. Without a target that names a card, the
// binding decides as for every other channel.
func TestShownNotesContextDeliveryBelongsToItsTarget(t *testing.T) {
	cache, repo := t.TempDir(), t.TempDir()
	for _, id := range []string{"F-0001", "F-0002"} {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, State: domain.StateInDevelopment, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
			t.Fatal(err)
		}
	}
	for id, refs := range map[string][]string{"W-0001": nil, "W-0002": {"F-0002"}} {
		if err := store.SaveWork(repo, store.Work{ID: id, Title: id, State: domain.WorkActive, Refs: refs, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
			t.Fatal(err)
		}
	}
	// a is on F-0001 and b on a work with no ref; both start F-0002 at +10m.
	for _, b := range []struct {
		sess, entity string
		min          int
	}{{"a", "F-0001", 0}, {"a", "F-0002", 10}, {"b", "W-0001", 0}, {"b", "F-0002", 10}} {
		if err := cost.AppendBind(cache, cost.Bind{Session: b.sess, Entity: b.entity, Harness: cost.HarnessClaudeCode, TS: ccAt(b.min)}); err != nil {
			t.Fatal(err)
		}
	}
	deliver(cache, 5, DeliveryContext, "f-0002", "a", "link", "N-0001") // feature start, session on a card
	deliver(cache, 5, DeliveryContext, "F-0002", "b", "link", "N-0002") // feature start, session on a work
	deliver(cache, 6, DeliveryContext, "W-0002", "a", "link", "N-0003") // a work resolves to its card
	deliver(cache, 7, DeliveryContext, "", "a", "link", "N-0004")       // no target: the binding
	deliver(cache, 7, DeliveryContext, "W-0001", "a", "link", "N-0005") // a work with no card: the binding
	deliver(cache, 8, DeliveryEdit, "F-0002", "a", "", "N-0006")        // another channel: the binding
	for card, want := range map[string][]string{
		"F-0002": {"N-0001", "N-0002", "N-0003"},
		"F-0001": {"N-0004", "N-0005", "N-0006"},
	} {
		shown, err := ShownNotes(cache, repo, card)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, n := range shown {
			got = append(got, n.ID)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ShownNotes(%s) = %v, want %v", card, got, want)
		}
	}
}

// answerCard appends one card's answer as the backend keeps it.
func answerCard(t *testing.T, repo, card string, min int, helped, noise, contexts string) {
	t.Helper()
	ev := domain.NewEvent(card, eventNoteFeedback, map[string]string{"helped": helped, "noise": noise, "contexts": contexts}, "human")
	ev.At = ccAt(min)
	if err := store.AppendEvent(repo, ev); err != nil {
		t.Fatal(err)
	}
}

// F-0730 crit. 1: the total is in cards, the newest answer of each, one per
// note however many contexts it was shown in, with their ids in order; an answer with no readable
// contexts counts in the total and shows none. Contexts go by noise, then name.
func TestNoteFeedbackCountsOfEveryNote(t *testing.T) {
	repo := t.TempDir()
	answerCard(t, repo, "F-0001", 1, "n-0001", "", `{"N-0001":["prompt"]}`)
	answerCard(t, repo, "F-0001", 2, "", "n-0001", `{"N-0001":["prompt","link","component:ui"]}`) // replaces the first
	answerCard(t, repo, "F-0002", 3, "N-0001", "N-0002", `{"N-0001":["link"],"N-0002":["prompt","bash"]}`)
	answerCard(t, repo, "F-0003", 4, "", "N-0001", "")
	answerCard(t, repo, "F-0004", 5, "N-0002", "", "not json")
	got, err := noteCardCounts(repo)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]NoteCards{
		"N-0001": {Helped: 1, HelpedCards: []string{"F-0002"}, Noise: 2, NoiseCards: []string{"F-0001", "F-0003"}, Feedback: []ContextFeedback{{"component:ui", 0, 1, 0}, {"link", 1, 1, 0}, {"prompt", 0, 1, 0}}},
		"N-0002": {Helped: 1, HelpedCards: []string{"F-0004"}, Noise: 1, NoiseCards: []string{"F-0002"}, Feedback: []ContextFeedback{{"bash", 0, 1, 0}, {"prompt", 0, 1, 0}}},
	}
	// link and prompt tie on noise with component:ui: name decides
	if !reflect.DeepEqual(got, want) {
		t.Errorf("noteCardCounts = %+v\nwant %+v", got, want)
	}
	// note show keeps the contexts by name
	one, err := NoteFeedback(repo, "n-0001")
	if err != nil || !reflect.DeepEqual(one, []ContextFeedback{{"component:ui", 0, 1, 0}, {"link", 1, 1, 0}, {"prompt", 0, 1, 0}}) {
		t.Errorf("NoteFeedback = %+v, %v", one, err)
	}
}

// F-0730 crit. 1: the ids of each side go in order, however many cards answered.
func TestNoteFeedbackCountsNameTheCardsInOrder(t *testing.T) {
	repo := t.TempDir()
	cards := []string{"B-0001", "F-0002", "F-0003", "F-0004", "F-0005", "F-0006", "T-0007", "T-0008"}
	for i, card := range cards {
		answerCard(t, repo, card, 20-i, "N-0001", "N-0002", "")
	}
	got, err := noteCardCounts(repo)
	if err != nil || !reflect.DeepEqual(got["N-0001"].HelpedCards, cards) || !reflect.DeepEqual(got["N-0002"].NoiseCards, cards) {
		t.Errorf("counts = %+v, %v; want the cards %v on each side", got, err, cards)
	}
}

// F-0730 crit. 1: the context with more noise goes first, whatever its name.
func TestNoteFeedbackCountsPutTheNoisiestContextFirst(t *testing.T) {
	repo := t.TempDir()
	answerCard(t, repo, "F-0001", 1, "", "N-0001", `{"N-0001":["a","z"]}`)
	answerCard(t, repo, "F-0002", 2, "", "N-0001", `{"N-0001":["z"]}`)
	got, err := noteCardCounts(repo)
	if want := []ContextFeedback{{"z", 0, 2, 0}, {"a", 0, 1, 0}}; err != nil || !reflect.DeepEqual(got["N-0001"].Feedback, want) {
		t.Errorf("contexts = %+v, %v; want %+v", got["N-0001"].Feedback, err, want)
	}
	// note show keeps them by name, and a later event of the card that is not an
	// answer replaces none
	later := domain.NewEvent("F-0002", "feature.accepted", nil, "human")
	later.At = ccAt(3)
	if err := store.AppendEvent(repo, later); err != nil {
		t.Fatal(err)
	}
	one, err := NoteFeedback(repo, "N-0001")
	if want := []ContextFeedback{{"a", 0, 1, 0}, {"z", 0, 2, 0}}; err != nil || !reflect.DeepEqual(one, want) {
		t.Errorf("NoteFeedback = %+v, %v; want %+v", one, err, want)
	}
}
