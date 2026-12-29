package lint

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0777 crit. 4: two accepted links with the same ends are equal on every key
// of Sort and differ in Fix. Sort is not stable, so they keep the order they
// had before the reuse only while the findings reach it in the same order.
func TestAcceptedLinkTwinsKeepTheirOrder(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().UTC().AddDate(-2, 0, 0)
	var queue []store.LinkSuggestion
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(store.SaveFeature(dir, store.Feature{ID: "F-0900", Title: "Gone", State: domain.StateSuperseded, SupersededBy: "F-0001", CreatedAt: old, UpdatedAt: old}))
	for i := 1; i <= 20; i++ {
		id := fmt.Sprintf("F-%04d", i)
		must(store.SaveFeature(dir, store.Feature{ID: id, Title: "Live " + id, State: domain.StateCandidate, CreatedAt: old, UpdatedAt: old}))
		writeDoc(t, dir, "content/features/"+id+"/spec.md", "see [x](./none.md)\n")
		must(store.SaveNote(dir, store.Note{ID: fmt.Sprintf("N-%04d", i), Title: "Old " + id, State: domain.NoteActive, CreatedAt: old}))
		must(store.SavePending(dir, store.Pending{ID: fmt.Sprintf("P-%04d", i), Title: "Old " + id, State: domain.PendingOpen, CreatedAt: old}))
		for range 2 {
			queue = append(queue, store.LinkSuggestion{N: len(queue) + 1, From: id, To: "F-0900", Status: store.LinkAccepted})
		}
	}
	must(store.SaveLinkSuggestions(dir, queue))
	found, err := RunConfig(dir, 1, 1, 1)
	must(err)
	var got []string
	for _, f := range found {
		if n, ok := strings.CutPrefix(f.Fix, "a person runs: cerne links reject "); ok {
			got = append(got, n)
		}
	}
	if order := strings.Join(got, " "); order != wantTwinOrder {
		t.Fatalf("%d findings in all, twins in order:\n%s\nwant:\n%s", len(found), order, wantTwinOrder)
	}
}

// wantTwinOrder is what main prints over this backend.
const wantTwinOrder = "2 1 4 3 5 6 8 7 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30 31 32 33 34 36 35 37 38 39 40"
