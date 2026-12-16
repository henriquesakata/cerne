package cost

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// Synthetic ids of the fixtures under testdata/copilot: the session folder, a
// subagent's agentId and its native shell id.
const (
	cpFolder = "11111111-1111-4111-8111-111111111111"
	cpAgent  = "22222222-2222-4222-8222-222222222222"
	cpNative = "33333333-3333-4333-8333-333333333333"
)

// copilotHome writes content as <home>/session-state/<folder>/events.jsonl,
// last modified age ago, and returns the root.
func copilotHome(t *testing.T, folder string, content []byte, age time.Duration) string {
	t.Helper()
	root := t.TempDir()
	return addCopilotSession(t, root, folder, content, age)
}

func addCopilotSession(t *testing.T, root, folder string, content []byte, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(root, "session-state", folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "events.jsonl")
	if err := os.WriteFile(p, content, 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
	return root
}

func copilotFixture(t *testing.T, version string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "copilot", version, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// F-0628 crit. 2, 3
func TestCopilotLocate(t *testing.T) {
	root := copilotHome(t, cpFolder, copilotFixture(t, "1.0.126-4"), time.Minute)
	for _, tc := range []struct {
		name, id string
		want     CopilotPlace
		ok       bool
	}{
		{"folder", cpFolder, CopilotPlace{Folder: cpFolder, Native: cpFolder}, true},
		{"native by owner or usage record", cpNative, CopilotPlace{Folder: cpFolder, Agent: cpAgent, Native: cpNative}, true},
		{"agent id", cpAgent, CopilotPlace{Folder: cpFolder, Agent: cpAgent, Native: cpAgent}, true},
		{"unknown id", "44444444-4444-4444-8444-444444444444", CopilotPlace{}, false},
		{"empty id", "", CopilotPlace{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := CopilotLocate([]string{root}, tc.id)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("CopilotLocate(%q) = %+v, %v; want %+v, %v", tc.id, got, ok, tc.want, tc.ok)
			}
		})
	}
}

// F-0628 crit. 12
func TestCopilotLocateBounds(t *testing.T) {
	line := func(id string) []byte {
		return []byte(`{"type":"tool.execution_start","agentId":"` + cpAgent + `","data":{"ownerNativeSessionId":"` + id + `"}}` + "\n")
	}
	t.Run("an id never becomes a path", func(t *testing.T) {
		root := t.TempDir()
		addCopilotSession(t, root, "escape", []byte("{}\n"), time.Minute)
		if got, ok := CopilotLocate([]string{filepath.Join(root, "session-state", "escape")}, "../escape"); ok {
			t.Fatalf("found %+v for a path-like id", got)
		}
		if got, ok := CopilotLocate([]string{root}, "../escape"); ok {
			t.Fatalf("found %+v for a path-like id", got)
		}
	})
	t.Run("a match past the 1 MiB tail is not found", func(t *testing.T) {
		content := append(line(cpNative), bytes.Repeat([]byte(`{"type":"x"}`+"\n"), (1<<20)/12+10)...)
		root := copilotHome(t, cpFolder, content, time.Minute)
		if got, ok := CopilotLocate([]string{root}, cpNative); ok {
			t.Fatalf("found %+v beyond the tail", got)
		}
	})
	t.Run("a file older than 12 h is not scanned, its folder is still listed", func(t *testing.T) {
		root := copilotHome(t, cpFolder, line(cpNative), 13*time.Hour)
		if got, ok := CopilotLocate([]string{root}, cpNative); ok {
			t.Fatalf("scanned a 13 h old file: %+v", got)
		}
		if got, ok := CopilotLocate([]string{root}, cpFolder); !ok || got.Folder != cpFolder {
			t.Fatalf("the listing must show a 13 h old folder: %+v, %v", got, ok)
		}
	})
	t.Run("the newest file wins", func(t *testing.T) {
		root := copilotHome(t, "aaaaaaaa-0000-4000-8000-000000000001", line(cpNative), time.Hour)
		addCopilotSession(t, root, "bbbbbbbb-0000-4000-8000-000000000002", line(cpNative), time.Minute)
		got, ok := CopilotLocate([]string{root}, cpNative)
		if !ok || got.Folder != "bbbbbbbb-0000-4000-8000-000000000002" {
			t.Fatalf("got %+v, %v; want the newer folder", got, ok)
		}
	})
	t.Run("nothing is written under the root", func(t *testing.T) {
		root := copilotHome(t, cpFolder, copilotFixture(t, "1.0.126-4"), time.Minute)
		before := copilotTree(t, root)
		CopilotLocate([]string{root}, cpNative)
		CopilotLocate([]string{root}, cpFolder)
		if after := copilotTree(t, root); after != before {
			t.Fatalf("tree changed:\n%s\n--- after\n%s", before, after)
		}
	})
}

// copilotTree lists every path under root with its size and mtime.
func copilotTree(t *testing.T, root string) string {
	t.Helper()
	var b bytes.Buffer
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		info, _ := d.Info()
		b.WriteString(p + " " + info.ModTime().String() + " " + strconv.FormatInt(info.Size(), 10) + "\n")
		return nil
	})
	return b.String()
}
