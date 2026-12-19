package cost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// F-0655: WebCallsSince counts a transcript's web calls from an instant on.
func TestWebCallsSince(t *testing.T) {
	main := []string{
		twUser(0, "go"),
		twUse(10, "t1", "WebSearch", map[string]any{"query": "a"}),
		twUse(10, "t1", "WebSearch", map[string]any{"query": "a"}), // the same id twice
		twUse(20, "t2", "Bash", map[string]any{"command": "ls"}),
		twUse(30, "t3", "WebFetch", map[string]any{"url": "https://x.test"}),
	}
	sub := []string{
		twUse(5, "s1", "WebFetch", map[string]any{"url": "https://y.test"}),
		twUse(25, "s2", "WebSearch", map[string]any{"query": "b"}),
	}
	path := twSession(t, main, sub)
	at := func(sec int) time.Time { return twBase.Add(time.Duration(sec) * time.Second) }
	for name, tc := range map[string]struct {
		since time.Time
		want  int
	}{
		"whole session":       {time.Time{}, 4},
		"before first":        {at(0), 4},
		"exactly on a call":   {at(10), 3},
		"between":             {at(26), 1},
		"after the last call": {at(31), 0},
	} {
		got, err := WebCallsSince(path, tc.since)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %d, %v; want %d", name, got, err, tc.want)
		}
	}
}

func TestWebCallsSinceCopilot(t *testing.T) {
	fx := func(n string) string { return filepath.Join("testdata", "copilot-turn", n) }
	at := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		file  string
		since time.Time
		want  int
	}{
		"with web":            {"synthetic-web-unrecorded.events.jsonl", time.Time{}, 3},
		"on the instant":      {"synthetic-web-unrecorded.events.jsonl", at, 3},
		"after the web calls": {"synthetic-web-unrecorded.events.jsonl", at.Add(time.Second), 0},
		"without web":         {"app-1.8.0-turn-no-work.events.jsonl", time.Time{}, 0},
	} {
		got, err := WebCallsSince(fx(tc.file), tc.since)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %d, %v; want %d", name, got, err, tc.want)
		}
	}
}

func TestWebCallsSinceUnreadable(t *testing.T) {
	dir := t.TempDir()
	junk := filepath.Join(dir, "events.jsonl")
	if err := os.WriteFile(junk, []byte("not json\n{\"type\":\"other\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WebCallsSince(junk, time.Time{}); !errors.Is(err, ErrCopilotNoEvents) {
		t.Errorf("copilot junk: err = %v, want ErrCopilotNoEvents", err)
	}
	for _, p := range []string{"", filepath.Join(dir, "missing.jsonl"), filepath.Join(dir, "events.jsonl", "x")} {
		if _, err := WebCallsSince(p, time.Time{}); err == nil {
			t.Errorf("path %q: want an error", p)
		}
	}
}
