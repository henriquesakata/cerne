package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0674 crit. 2: next puts the holder under an approved card another session
// holds, in the F-0650 format.
func TestNextShowsWhoHoldsAnApprovedCard(t *testing.T) {
	projDir, _ := heldCardIn(t, "F-0001", domain.StateApproved)
	out := mustCerne(t, "next", "--dir", projDir)
	if !strings.Contains(out, "    "+heldBy) {
		t.Fatalf("next lacks the holder line %q:\n%s", heldBy, out)
	}
}

// F-0674 crit. 5: show prints the holder in the header of an approved card.
func TestShowShowsWhoHoldsAnApprovedCard(t *testing.T) {
	projDir, _ := heldCardIn(t, "F-0001", domain.StateApproved)
	out := mustCerne(t, "show", "F-0001", "--dir", projDir)
	if !strings.Contains(out, heldBy+"\n") {
		t.Fatalf("show lacks the holder line %q:\n%s", heldBy, out)
	}
}

// F-0674 crit. 9: --json of next and show carries holders for the approved card.
func TestHoldersInJSONOfAnApprovedCard(t *testing.T) {
	projDir, _ := heldCardIn(t, "F-0001", domain.StateApproved)
	want := app.Holder{Work: "W-0001", Actor: "agent:m-9994a981", Age: "2d", Session: "fedd3bd2", Signal: "2d"}
	var next struct {
		Groups []struct {
			Features []struct {
				Holders []app.Holder `json:"holders"`
			} `json:"features"`
		} `json:"groups"`
	}
	if err := json.Unmarshal([]byte(mustCerne(t, "next", "--json", "--dir", projDir)), &next); err != nil {
		t.Fatal(err)
	}
	if got := next.Groups[0].Features[0].Holders; len(got) != 1 || got[0] != want {
		t.Fatalf("next --json holders = %+v", got)
	}
	var show struct {
		Holders []app.Holder `json:"holders"`
	}
	if err := json.Unmarshal([]byte(mustCerne(t, "show", "F-0001", "--json", "--dir", projDir)), &show); err != nil {
		t.Fatal(err)
	}
	if len(show.Holders) != 1 || show.Holders[0] != want {
		t.Fatalf("show --json holders = %+v", show.Holders)
	}
}
