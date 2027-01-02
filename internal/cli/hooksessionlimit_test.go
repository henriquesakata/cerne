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
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/store"
)

// longestRules is the size, in the characters the script reports, of the longest
// fixed text it can print: every docs language, Gauntlet on, the attended wait,
// the module flag and the linked base line. It is built from
// the real rules, so lengthening one of them moves it.
func longestRules(t *testing.T) int {
	t.Helper()
	t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", "1")
	n := 0
	for _, l := range append(doclang.Langs(), "") {
		rules := hooks.WithModules(hooks.SessionRules(true, l, false), []string{"backend", "frontend", "mobile"})
		n = max(n, utf8.RuneCountInString(rules+hooks.LinkedBaseRule("company-hub")+"\n"))
	}
	return n
}

// B-0190: the whole session start stays under the limit whatever the number of
// works, handoffs and caveats, next to the longest rules and a direction of
// 2,000 characters; what does not fit is a count and the command.
// F-0830 crit. 5: the critic guidance stays out of the session start.
// F-0834 crit. 7: the security review adds nothing here; the limit is unchanged.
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
	rules := longestRules(t)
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

// B-0190: the command names are printed once, whatever the age of the script: a
// script that reports its characters leaves them to the channel and silences
// `hook command-names`, an older one gets them from it alone.
func TestSessionStartNamesOnceForAnOldAndANewScript(t *testing.T) {
	projDir, _, _ := setupProject(t)
	t.Setenv("CLAUDE_PROJECT_DIR", projDir)
	for _, c := range []struct{ name, chars, silence string }{{"new script", "100", "1"}, {"older script", "", ""}} {
		t.Setenv("CERNE_HOOK_RULES_BYTES", "100")
		t.Setenv("CERNE_HOOK_RULES_CHARS", c.chars)
		t.Setenv("CERNE_HOOK_NAMES_BY_CHANNEL", c.silence)
		script, err := execCerne(t, "hook", "command-names")
		if err != nil {
			t.Fatal(err)
		}
		out, err := execCerneStdin(t, sessionPayload("s-"+c.chars, projDir, "startup"), "hook", "channel", "--point", "session-start")
		if err != nil {
			t.Fatal(err, out)
		}
		if n := strings.Count(script+out, "(names only)"); n != 1 {
			t.Errorf("%s: the names are printed %d times:\n%s", c.name, n, script+out)
		}
	}
}

// B-0190: the short resume keeps how to continue for a work with no handoff and
// no card, and the next step, cut, where there is one.
func TestCompactionResumeShortKeepsHowToContinue(t *testing.T) {
	_, _, repoDir := setupProject(t)
	now := time.Now().UTC()
	if err := store.SaveWork(repoDir, store.Work{ID: "W-0001", Title: "x", State: domain.WorkActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	got := compactionResumeShort(repoDir, "W-0001")
	for _, want := range []string{"cerne work handoff W-0001 --next", "cerne show W-0001"} {
		if !strings.Contains(got, want) {
			t.Errorf("no handoff: lacks %q:\n%s", want, got)
		}
	}
	saveHO(t, repoDir, "HO-0001", "W-0001", "fix the parser "+strings.Repeat("n", 280), now)
	got = compactionResumeShort(repoDir, "W-0001")
	for _, want := range []string{"Next: fix the parser n", "…", "cerne show HO-0001"} {
		if !strings.Contains(got, want) {
			t.Errorf("with a handoff: lacks %q:\n%s", want, got)
		}
	}
}
