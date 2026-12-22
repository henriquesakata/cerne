package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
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
