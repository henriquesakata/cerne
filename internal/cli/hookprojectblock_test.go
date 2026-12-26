package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0749 crit. 1, 8, 9, 10: every agent that gets the session-start context gets
// the project block, from the local clone alone, and a clone that cannot be
// read leaves the block out and still starts the session.
func TestSessionStartBringsTheProject(t *testing.T) {
	projDir, remote, repoDir := setupProject(t)
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("## Decision\n\nWe go north.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"decision", "new", "Where we go", "--file", body, "--component", "direction"},
		{"decision", "new", "Use one database", "--file", body},
		{"note", "new", "Answer in the language of the reader", "--file", body, "--when", "always"},
	} {
		if out, err := execCerne(t, append(args, "--dir", projDir)...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	// No network: the remote of the clone is gone.
	if err := os.Rename(remote, remote+"-gone"); err != nil {
		t.Fatal(err)
	}
	start := func(sess, format string) string {
		t.Helper()
		args := []string{"hook", "channel", "--point", "session-start"}
		if format != "claude" {
			args = []string{"hook", "session-context", "--format", format}
		}
		out, err := execCerneStdin(t, string(mustJSON(t, map[string]any{"session_id": sess, "cwd": projDir, "hook_event_name": "SessionStart", "source": "startup"})), args...)
		if err != nil {
			t.Fatalf("%s: %v\n%s", format, err, out)
		}
		return out
	}
	formats := []string{"claude", "codex", "cursor", "gemini", "copilot", "droid"}
	for _, f := range formats {
		out := start("s1-"+f, f)
		for _, want := range []string{"We go north.", "Use one database", "GENERAL RULES (1)", "Answer in the language of the reader"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: the session start lacks %q:\n%s", f, want, out)
			}
		}
	}
	// crit. 8: with much to say, the block takes only what the rest leaves.
	for i := range 40 {
		d := store.Decision{ID: fmt.Sprintf("D-%04d", 100+i), Title: strings.Repeat("ã", 90), State: domain.DecisionActive}
		w := store.Work{ID: fmt.Sprintf("W-%04d", 100+i), Title: strings.Repeat("b", 60), State: domain.WorkActive}
		if err := errors.Join(store.SaveDecision(repoDir, d), store.SaveWork(repoDir, w)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CERNE_HOOK_RULES_BYTES", "4000")
	for _, f := range formats {
		out, rules := start("s3-"+f, f), 4000
		if f != "claude" {
			var m map[string]any
			if err := json.Unmarshal([]byte(out), &m); err != nil {
				t.Fatal(err)
			}
			if h, ok := m["hookSpecificOutput"].(map[string]any); ok {
				m = h
			}
			out, _ = cmp.Or(m["additionalContext"], m["additional_context"]).(string)
			rules = 0
		}
		if n := utf8.RuneCountInString(out) + rules; n > 10000 && strings.Contains(out, "- D-01") || !strings.Contains(out, "decision") || !strings.Contains(out, "We go north.") {
			t.Errorf("%s: %d characters:\n%.1500s", f, n, out)
		}
	}
	if err := os.WriteFile(filepath.Join(repoDir, "entities", "decisions", "D-0001.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range formats {
		if out := start("s2-"+f, f); strings.Contains(out, "THE PROJECT") || f != "claude" && !strings.Contains(out, "START a session") {
			t.Errorf("%s: a clone that cannot be read:\n%s", f, out)
		}
	}
}
