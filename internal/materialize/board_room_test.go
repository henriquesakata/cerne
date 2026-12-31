package materialize

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// B-0190: the session board takes the room it is given: the oldest works and the
// newest handoffs give way first, the caveats last, and each list counts what
// it left out, down to the counts alone.
func TestBoardFitsItsRoom(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	var works []store.Work
	var handoffs []store.Handoff
	var caveats []store.Caveat
	for i := range 8 {
		works = append(works, store.Work{ID: fmt.Sprintf("W-%04d", i), Title: strings.Repeat("a", 60), State: domain.WorkActive, CreatedAt: now, UpdatedAt: now})
		handoffs = append(handoffs, store.Handoff{ID: fmt.Sprintf("HO-%04d", i), State: domain.HandoffPending, CreatedAt: now.Add(time.Duration(i) * time.Minute)})
		caveats = append(caveats, store.Caveat{ID: fmt.Sprintf("CV-%04d", i), Gist: strings.Repeat("b", 60), Until: "2026-12-01", State: domain.CaveatActive})
	}
	board := func(room int) string {
		out, err := RenderBoard(works, nil, handoffs, caveats, now, 14, room)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	whole := board(1 << 20)
	if strings.Contains(whole, "not shown") || !strings.Contains(whole, "W-0000") || !strings.Contains(whole, "CV-0007") {
		t.Fatalf("with room nothing gives way:\n%s", whole)
	}
	room := utf8.RuneCountInString(whole) - 300
	got := board(room)
	if utf8.RuneCountInString(got) > room || strings.Contains(got, "W-0000") || !strings.Contains(got, "W-0007") || !strings.Contains(got, "CV-0007") || !strings.Contains(got, "active work(s) not shown: cerne work list") {
		t.Errorf("room %d:\n%s", room, got)
	}
	want := "\n## Caveats\n\n- 8 caveat(s) not shown: cerne caveat list\n\n## In progress\n\n- 8 active work(s) not shown: cerne work list\n\n## Pending handoffs\n\n- 8 more: cerne handoff list\n"
	if got := board(0); got != strings.TrimPrefix(want, "\n") {
		t.Errorf("no room:\n%q", got)
	}
	cv, err := RenderCaveats(caveats, now, 0)
	if err != nil || cv != "## Caveats\n\n- 8 caveat(s) not shown: cerne caveat list\n" {
		t.Errorf("caveats with no room: %q, %v", cv, err)
	}
}
