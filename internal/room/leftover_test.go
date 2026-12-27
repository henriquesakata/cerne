package room

import (
	"os"
	"path/filepath"
	"testing"
)

// F-0769 crit. 12: the manager opens and lists rooms as before with the folder
// of the old project channel on disk, and leaves it alone.
func TestManagerIgnoresLeftoverChannelFolder(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "channel", "messages.jsonl")
	const body = `{"seq":1,"type":"message","nick":"Pessoa","body":"leftover","time":"2026-12-27T12:00:00Z","human":true}` + "\n"
	if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	opened, _, err := m.Open("topic")
	if err != nil {
		t.Fatal(err)
	}
	if rooms := m.List(); len(rooms) != 1 || rooms[0].ID != opened.ID || opened.ID != "R1" {
		t.Fatalf("rooms = %+v, want R1 alone", rooms)
	}
	if got, err := os.ReadFile(log); err != nil || string(got) != body {
		t.Fatalf("leftover log changed (%v): %s", err, got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(log)); len(entries) != 1 {
		t.Fatalf("channel/ = %v, want the seeded log only", entries)
	}
}
