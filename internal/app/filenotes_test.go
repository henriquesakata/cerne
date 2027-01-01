package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
)

// F-0823 crit. 6: the file reminder has its own list, one per session and
// agent; an agent id that cannot be a file name gets none.
func TestFileNotesSeen(t *testing.T) {
	cache := t.TempDir()
	if err := MarkFileNotesSeen(cache, "s", "a1", []string{"N-0001"}); err != nil {
		t.Fatal(err)
	}
	if !SeenFileNotes(cache, "s", "a1")["N-0001"] {
		t.Fatal("not kept")
	}
	for _, agent := range []string{"", "a2"} {
		if len(SeenFileNotes(cache, "s", agent)) != 0 {
			t.Fatalf("agent %q sees another's list", agent)
		}
	}
	if len(SeenNotes(cache, "s")) != 0 {
		t.Fatal("the other reminders' list took it")
	}
	for _, agent := range []string{"../../x", "a.b", `a\b`} {
		if err := MarkFileNotesSeen(cache, "s", agent, []string{"N-0001"}); err == nil {
			t.Errorf("agent %q: accepted", agent)
		}
	}
	if _, err := os.Stat(filepath.Join(cache, "x")); !os.IsNotExist(err) {
		t.Fatal("wrote outside its folder")
	}
}

// F-0823 crit. 7: a hook delivery keeps its subagent, and the lines with none
// read as before; the field is added, no other changes.
func TestHookDeliveryKeepsTheAgent(t *testing.T) {
	cache := t.TempDir()
	RecordHookDeliveries(cache, ccAt(1), DeliveryEdit, "a.go", "s", "a1", []string{"N-0001"}, nil)
	RecordHookDeliveries(cache, ccAt(2), DeliveryBash, "git", "s", "", []string{"N-0002"}, nil)
	raw, err := os.ReadFile(filepath.Join(cache, deliveryFile))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if !strings.Contains(lines[0], `"agent":"a1"`) || strings.Contains(lines[1], "agent") {
		t.Fatalf("log:\n%s", raw)
	}
}

// F-0823 crit. 7: a subagent with its own card gets the note on it, not on the
// session's; a note that came by the two hooks, to subagents only, says so.
func TestShownNotesFollowTheSubagent(t *testing.T) {
	cache, repo := feedbackFixture(t) // s2 works on F-0001 from +0m
	if err := cost.AppendBind(cache, cost.Bind{Session: "s2", Agent: "own", Entity: "F-0002", Harness: cost.HarnessClaudeCode, TS: ccAt(1)}); err != nil {
		t.Fatal(err)
	}
	send := func(min int, channel, agent, id string) {
		RecordHookDeliveries(cache, ccAt(min), channel, "t", "s2", agent, []string{id}, nil)
	}
	send(2, DeliveryEdit, "own", "N-0001")  // the subagent's own card
	send(3, DeliveryEdit, "sub", "N-0002")  // no card of its own: the session's
	send(4, DeliveryBash, "sub", "N-0002")  //
	send(5, DeliveryEdit, "sub", "N-0003")  // also to the main agent
	send(6, DeliveryBash, "", "N-0003")     //
	send(7, DeliveryEdit, "sub", "N-0004")  // also by another reminder
	send(8, DeliveryReminder, "", "N-0004") //
	send(9, DeliveryEdit, "", "N-0005")     // an old line has no agent

	subOnly := func(card string) (ids, marked []string) {
		got, err := ShownNotes(cache, repo, card)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range got {
			ids = append(ids, n.ID)
			if n.SubagentsOnly {
				marked = append(marked, n.ID)
			}
		}
		slices.Sort(ids)
		slices.Sort(marked)
		return ids, marked
	}
	ids, marked := subOnly("F-0001")
	if want := []string{"N-0002", "N-0003", "N-0004", "N-0005"}; !slices.Equal(ids, want) || !slices.Equal(marked, []string{"N-0002"}) {
		t.Fatalf("F-0001: %v, subagents only %v", ids, marked)
	}
	ids, marked = subOnly("F-0002")
	if !slices.Equal(ids, []string{"N-0001"}) || !slices.Equal(marked, ids) {
		t.Fatalf("F-0002: %v, subagents only %v", ids, marked)
	}
}
