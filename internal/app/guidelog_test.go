package app

import (
	"strings"
	"testing"
	"time"
)

// F-0666 crit. 5: the query log keeps a text with secrets redacted and cut at
// 300 characters, for every command; an ordinary query stays as typed.
func TestQueryLogRedactsAndCapsText(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	token := "ghp_" + "Abcdefghijklmnopqrstuvwxyz0123456789"
	RecordSessionQuery(dir, now, "s", "guide", "cli", "agent", "push failed with "+token, 0, nil)
	RecordSessionQuery(dir, now, "s", "search", "cli", "agent", strings.Repeat("a", 400), 0, nil)
	RecordSessionQuery(dir, now, "s", "search", "cli", "agent", "deploy no gitea", 0, nil)
	got := readQueries(dir)
	if len(got) != 3 {
		t.Fatalf("lines = %+v", got)
	}
	if !strings.Contains(got[0].Query, "[redacted]") || strings.Contains(got[0].Query, token) {
		t.Errorf("secret kept: %q", got[0].Query)
	}
	if n := len([]rune(got[1].Query)); n != 300 {
		t.Errorf("long query has %d characters, want 300", n)
	}
	if got[2].Query != "deploy no gitea" {
		t.Errorf("plain query changed: %q", got[2].Query)
	}
}
