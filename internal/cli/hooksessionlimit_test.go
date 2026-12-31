package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/store"
)

// longestRules is the size, in the characters the script reports, of the longest
// fixed text it can print: every docs language, Gauntlet on, the attended wait,
// the module flag, the linked base line and the command names. It is built from
// the real rules, so lengthening one of them moves it.
func longestRules(t *testing.T, projDir string) int {
	t.Helper()
	t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", "1")
	// What the script's `hook command-names` prints in this project.
	t.Setenv("CLAUDE_PROJECT_DIR", projDir)
	names, err := execCerne(t, "hook", "command-names")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range append(doclang.Langs(), "") {
		rules := hooks.WithModules(hooks.SessionRules(true, l, false), []string{"backend", "frontend", "mobile"})
		n = max(n, utf8.RuneCountInString(rules+hooks.LinkedBaseRule("company-hub")+"\n"+names))
	}
	return n
}

// B-0190: the whole session start stays under the limit whatever the number of
// works, handoffs and caveats, next to the longest rules and a direction of
// 2,000 characters; what does not fit is a count and the command.
func TestSessionStartStaysUnderTheLimit(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	direction := "## Decision\n\n" + strings.Repeat("north ", 333) + "no\n" // 2,000 characters
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte(direction), 0o644); err != nil {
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
	// A checkout that has its .docs/, as a session does.
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatal(err, out)
	}
	now := time.Now().UTC()
	until := now.AddDate(0, 0, 20).Format(time.DateOnly)
	var errs []error
	for i := range 40 {
		errs = append(errs, store.SaveWork(repoDir, store.Work{ID: fmt.Sprintf("W-%04d", 100+i), Title: strings.Repeat("b", 90), Actor: "agent:x", State: domain.WorkActive, CreatedAt: now, UpdatedAt: now}))
	}
	for i := range 12 {
		errs = append(errs,
			store.SaveHandoff(repoDir, store.Handoff{ID: fmt.Sprintf("HO-%04d", 100+i), FromWork: "W-0100", State: domain.HandoffPending, Actor: "agent:x", Next: strings.Repeat("c", 90), CreatedAt: now, UpdatedAt: now}),
			store.SaveCaveat(repoDir, store.Caveat{ID: fmt.Sprintf("CV-%04d", 100+i), Gist: strings.Repeat("d", 150), Until: until, State: domain.CaveatActive, CreatedAt: now, UpdatedAt: now}))
	}
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	rules := longestRules(t, projDir)
	for _, f := range []string{"claude", "codex", "cursor", "gemini", "copilot", "droid"} {
		args := []string{"hook", "channel", "--point", "session-start"}
		if f != "claude" {
			args = []string{"hook", "session-context", "--format", f}
		}
		t.Setenv("CERNE_HOOK_RULES_BYTES", strconv.Itoa(rules+1000)) // the script reports both; characters win
		t.Setenv("CERNE_HOOK_RULES_CHARS", strconv.Itoa(rules))
		out, err := execCerneStdin(t, string(mustJSON(t, map[string]any{"session_id": "s-" + f, "cwd": projDir, "hook_event_name": "SessionStart", "source": "startup"})), args...)
		if err != nil {
			t.Fatalf("%s: %v\n%s", f, err, out)
		}
		total, wants := rules, []string{"cerne work list", "cerne handoff list", "cerne caveat list", strings.Repeat("north ", 333) + "no"}
		if f != "claude" { // no handoff section in this block
			total, wants = 0, []string{"cerne --help", "cerne work list", "cerne caveat list", strings.Repeat("north ", 333) + "no"}
			var m map[string]any
			if err := json.Unmarshal([]byte(out), &m); err != nil {
				t.Fatal(err)
			}
			if h, ok := m["hookSpecificOutput"].(map[string]any); ok {
				m = h
			}
			out, _ = cmp.Or(m["additionalContext"], m["additional_context"]).(string)
		}
		if total += utf8.RuneCountInString(out); total >= 10000 {
			t.Errorf("%s: %d characters, want under 10000:\n%s", f, total, out)
		}
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("%s: lacks %.60q:\n%s", f, want, out)
			}
		}
	}
}

// B-0190: the list of command names is the one fixed part that gives way, and
// only where the rules and the direction leave no room for it.
func TestCommandNamesGiveWayToALongDirection(t *testing.T) {
	projDir, _, _ := setupProject(t)
	t.Setenv("CLAUDE_PROJECT_DIR", projDir)
	names := func() string {
		t.Helper()
		out, err := execCerne(t, "hook", "command-names")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := names(); got != guide.Names(Root())+"\n" {
		t.Errorf("with no direction the names stay whole:\n%s", got)
	}
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("## Decision\n\n"+strings.Repeat("north ", 300)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "decision", "new", "Where we go", "--file", body, "--component", "direction", "--dir", projDir); err != nil {
		t.Fatal(err, out)
	}
	if got := names(); strings.Contains(got, "(names only)") || !strings.Contains(got, "`cerne --help`") || !strings.Contains(got, "`cerne guide ") {
		t.Errorf("with a long direction:\n%s", got)
	}
}
