package app

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// A note sent to the critic is logged, and is no delivery to the builder: an
// older cerne reads the delivery log and does not see it, and the question
// 'cerne feature complete' asks does not list it.
// F-0780 crit. 8
func TestCriticNotesAreNoDeliveryToTheBuilder(t *testing.T) {
	cache, repo := feedbackFixture(t)
	deliver(cache, 11, DeliveryContext, "F-0001", "s1", "link", "N-0001")
	before, _ := os.ReadFile(filepath.Join(cache, deliveryFile))

	RecordCriticNotes(cache, ccAt(12), "F-0001", []string{"N-0001", "N-0002"})
	RecordCriticNotes(cache, ccAt(13), "F-0001", []string{"N-0002"})

	if got, want := CriticDeliveries(cache), map[string]int{"N-0001": 1, "N-0002": 2}; !reflect.DeepEqual(got, want) {
		t.Errorf("CriticDeliveries = %v, want %v", got, want)
	}
	if after, _ := os.ReadFile(filepath.Join(cache, deliveryFile)); string(after) != string(before) {
		t.Errorf("the delivery log changed:\n%s", after)
	}
	shown, err := ShownNotes(cache, repo, "F-0001")
	if err != nil || len(shown) != 1 || shown[0].ID != "N-0001" || shown[0].Shown != 1 {
		t.Errorf("ShownNotes = %+v, %v", shown, err)
	}
}

// F-0780 crit. 8
func TestCardRecordAndStatsKnowTheCriticNotes(t *testing.T) {
	cache, repo := feedbackFixture(t)
	deliver(cache, 11, DeliveryContext, "F-0001", "s1", "link", "N-0001")
	RecordCriticNotes(cache, ccAt(12), "F-0001", []string{"N-0002", "N-0001"})
	RecordCriticNotes(cache, ccAt(13), "F-0001", []string{"N-0001"})
	RecordCriticNotes(cache, ccAt(13), "F-0002", []string{"N-0003"})

	u, err := BuildCardUsage(cache, repo, t.TempDir(), "F-0001")
	if err != nil || u == nil {
		t.Fatal(u, err)
	}
	if want := []string{"N-0001", "N-0002"}; !reflect.DeepEqual(u.Critic, want) || len(u.Shown) != 1 {
		t.Errorf("record: critic %v, shown %v", u.Critic, u.Shown)
	}
	totals := newUsageTotals()
	totals.add(u)
	if totals.NotesCritic != 2 || totals.NotesShown != 1 {
		t.Errorf("totals = %+v", totals)
	}
}

// F-0780 crit. 8
func TestNoteReviewSaysTheNoteWentToTheCritic(t *testing.T) {
	d := dreamNoteData{since: ccAt(1), critic: map[string]int{"N-0001": 3}}
	got := renderDreamNote(store.Note{ID: "N-0001"}, "x", d)
	if !strings.Contains(got, "Use: 0 deliveries, 0 uses") || !strings.Contains(got, "Sent to a critic with the diff: 3 time(s), not counted as delivered\n") {
		t.Errorf("block:\n%s", got)
	}
	if other := renderDreamNote(store.Note{ID: "N-0002"}, "x", d); strings.Contains(other, "critic") {
		t.Errorf("block:\n%s", other)
	}
}
