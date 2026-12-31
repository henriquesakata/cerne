package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// roomVariant is a project whose session start carries every line that stays
// when the lists are counted: a long direction title, superseded and rejected
// items, an idle work, a handoff, caveats and a stale fetch.
type roomVariant struct {
	name     string
	gauntlet bool
	linked   bool
	modules  []string
}

var roomVariants = []roomVariant{
	{name: "plain", gauntlet: true},
	{name: "three modules", gauntlet: true, modules: []string{"backend", "frontend", "mobile"}},
	{name: "gauntlet off, six modules", modules: []string{"backend", "frontend", "mobile", "billing", "reports", "gateway"}},
	{name: "linked base", gauntlet: true, linked: true, modules: []string{"backend", "frontend", "mobile"}},
}

// roomProject builds the project of v and returns it with the function that
// gives its direction a Decision section of n characters.
func roomProject(t *testing.T, v roomVariant) (projDir string, direction func(n int)) {
	t.Helper()
	projDir, _, repoDir := setupProject(t, v.modules...)
	if !v.gauntlet {
		setGauntlet(t, projDir, "off")
	}
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("## Decision\n\nWe go north.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"decision", "new", "Where the project goes, what comes first and what it will not be, ever", "--file", body, "--component", "direction"},
		{"decision", "new", "Use one database", "--file", body},
		{"note", "new", "Answer in the language of the reader", "--file", body, "--when", "always"},
		{"pull"},
	} {
		if out, err := execCerne(t, append(args, "--dir", projDir)...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	blockSessionRefresh(t, projDir) // it would reset the clone under the sweep
	now := time.Now().UTC()
	old := now.AddDate(0, 0, -60)
	until := now.AddDate(0, 0, 20).Format(time.DateOnly)
	errs := []error{
		store.SaveDecision(repoDir, store.Decision{ID: "D-0090", Title: "Replaced", State: domain.DecisionSuperseded, CreatedAt: old, UpdatedAt: old}),
		store.SaveFeature(repoDir, store.Feature{ID: "F-0090", Title: "Dropped", State: domain.StateRejected, CreatedAt: old, UpdatedAt: old}),
		store.SaveHandoff(repoDir, store.Handoff{ID: "HO-0001", FromWork: "W-0101", State: domain.HandoffPending, Actor: "agent:x", Next: "go on", CreatedAt: now, UpdatedAt: now}),
	}
	for i := range 3 {
		at := now
		if i == 0 {
			at = old // the idle line
		}
		errs = append(errs,
			store.SaveWork(repoDir, store.Work{ID: fmt.Sprintf("W-%04d", 100+i), Title: strings.Repeat("b", 90), Actor: "agent:x", State: domain.WorkActive, CreatedAt: at, UpdatedAt: at}),
			store.SaveCaveat(repoDir, store.Caveat{ID: fmt.Sprintf("CV-%04d", 100+i), Gist: strings.Repeat("d", 150), Until: until, State: domain.CaveatActive, CreatedAt: now, UpdatedAt: now}))
	}
	fetched := now.Add(-72 * time.Hour)
	errs = append(errs, os.Chtimes(filepath.Join(repoDir, ".git", "FETCH_HEAD"), fetched, fetched))
	if v.linked {
		errs = append(errs, project.SetSettingValue(projDir, project.BasesSetting, project.ScopeProject, []map[string]string{{"name": "company-hub", "backend": filepath.Join(t.TempDir(), "hub.git")}}))
	}
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(repoDir, "content", "decisions", "D-0001.md")
	return projDir, func(n int) {
		t.Helper()
		text := strings.Repeat("north ", n/6+1)[:n]
		if err := os.WriteFile(doc, []byte("## Decision\n\n"+text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// claudeStart is the size of the whole Claude Code session start: the rules as
// the script builds them, then what `hook channel` prints.
func claudeStart(t *testing.T, v roomVariant, projDir, sess string) (int, string) {
	t.Helper()
	t.Setenv("CLAUDE_PROJECT_DIR", projDir)
	t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", "1")
	names, err := execCerne(t, "hook", "command-names")
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	rules := hooks.SessionRules(v.gauntlet, doclang.PT, false) + linkedNoteRule(projDir) + "\n" + names
	rules = hooks.WithModules(rules, sessionModules(cfg, projDir))
	n := utf8.RuneCountInString(rules)
	t.Setenv("CERNE_HOOK_RULES_CHARS", strconv.Itoa(n))
	out, err := execCerneStdin(t, startPayload(t, projDir, sess), "hook", "channel", "--point", "session-start")
	if err != nil {
		t.Fatal(err, out)
	}
	return n + utf8.RuneCountInString(out), rules + out
}

// codexStart is the size of the other agents' session start.
func codexStart(t *testing.T, projDir, sess string) (int, string) {
	t.Helper()
	out, err := execCerneStdin(t, startPayload(t, projDir, sess), "hook", "session-context", "--format", "codex")
	if err != nil {
		t.Fatal(err, out)
	}
	var sc sessionContext
	if err := json.Unmarshal([]byte(out), &sc); err != nil {
		t.Fatal(err, out)
	}
	text := sc.HookSpecificOutput.AdditionalContext
	return utf8.RuneCountInString(text), text
}

func startPayload(t *testing.T, projDir, sess string) string {
	t.Helper()
	return string(mustJSON(t, map[string]any{"session_id": sess, "cwd": projDir, "hook_event_name": "SessionStart", "source": "startup"}))
}

// B-0190: on both sides of the point where the command names give way, with
// every line that stays present, the session start is under the limit.
func TestSessionStartRoomSweep(t *testing.T) {
	for _, v := range roomVariants {
		t.Run(v.name, func(t *testing.T) {
			projDir, direction := roomProject(t, v)
			claudeStart(t, v, projDir, "warm") // the first start installs the guide and says so
			codexStart(t, projDir, "warm")
			var most [2]int
			var named [2]bool
			for n := 800; n <= 2000; n += 40 {
				direction(n)
				sess := "s-" + strconv.Itoa(n)
				for i, start := range []func() (int, string){
					func() (int, string) { return claudeStart(t, v, projDir, sess) },
					func() (int, string) { return codexStart(t, projDir, sess+"-x") },
				} {
					total, text := start()
					most[i] = max(most[i], total)
					named[i] = named[i] || strings.Contains(text, "(names only)")
					if total >= 10000 {
						t.Errorf("builder %d, direction %d: %d characters", i, n, total)
						if n == 2000 {
							t.Log(strings.ReplaceAll(text, "north ", ""))
						}
					}
				}
			}
			t.Logf("highest: claude %d, codex %d; names kept somewhere: %v", most[0], most[1], named)
		})
	}
}

// B-0190: the card notices of a session that comes back give way too, and what
// gave way comes with the next contact.
func TestSessionStartHoldsCardNotices(t *testing.T) {
	v := roomVariants[1]
	projDir, direction := roomProject(t, v)
	claudeStart(t, v, projDir, "warm")
	codexStart(t, projDir, "warm")
	direction(1950)
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cacheDir, "notices"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, sess := range []string{"back", "back-x"} {
		var lines strings.Builder
		for i := range 10 {
			lines.Write(mustJSON(t, map[string]any{"entity": "F-0001", "at": time.Now().UTC(), "line": fmt.Sprintf("F-%04d: draft → approved %s", i, strings.Repeat("x", 120))}))
			lines.WriteString("\n")
		}
		if err := os.WriteFile(filepath.Join(cacheDir, "notices", sess+".ndjson"), []byte(lines.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		start := func() (int, string) { return claudeStart(t, v, projDir, sess) }
		if sess == "back-x" {
			start = func() (int, string) { return codexStart(t, projDir, sess) }
		}
		total, text := start()
		if total >= 10000 || !strings.Contains(text, "card change(s) held for your next prompt: cerne next") {
			t.Errorf("%s: %d characters:\n%s", sess, total, strings.ReplaceAll(text, "north ", ""))
		}
		all := text + app.TakeNotices(cacheDir, sess, time.Now().UTC(), math.MaxInt)
		for i := range 10 {
			if id := fmt.Sprintf("F-%04d: draft", i); strings.Count(all, id) != 1 {
				t.Errorf("%s: %s delivered %d times", sess, id, strings.Count(all, id))
			}
		}
	}
}

// B-0190: the two one-off parts that overflowed. After a compaction the resume
// gives way to the handoff and the commands; in a new worktree the line about
// the installed guide still fits.
func TestSessionStartFitsItsOneOffLines(t *testing.T) {
	v := roomVariants[1]
	projDir, direction := roomProject(t, v)
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")
	claudeStart(t, v, projDir, "warm")
	codexStart(t, projDir, "warm")

	direction(2000)
	if err := os.RemoveAll(filepath.Join(projDir, ".claude", "skills", "cerne-authoring")); err != nil {
		t.Fatal(err)
	}
	if total, text := claudeStart(t, v, projDir, "new-tree"); total >= 10000 || !strings.Contains(text, "authoring guide") {
		t.Errorf("new worktree: %d characters", total)
	}

	now := time.Now().UTC()
	spec := "## Fora de escopo\n\n" + strings.Repeat("- "+strings.Repeat("e", 300)+"\n", 3)
	work, err := store.LoadWork(repoDir, "W-0101")
	if err != nil {
		t.Fatal(err)
	}
	work.Refs = []string{"F-0091"}
	if err := errors.Join(
		os.MkdirAll(filepath.Join(repoDir, "content", "features", "F-0091"), 0o755),
		os.WriteFile(filepath.Join(repoDir, "content", "features", "F-0091", "spec.md"), []byte(spec), 0o644),
		store.SaveFeature(repoDir, store.Feature{ID: "F-0091", Title: strings.Repeat("t", 90), State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}),
		store.SaveWork(repoDir, work),
	); err != nil {
		t.Fatal(err)
	}
	saveHO(t, repoDir, "HO-0009", "W-0101", strings.Repeat("n", 280), now)
	for _, c := range []struct {
		direction int
		whole     bool
	}{{100, true}, {1500, false}, {2000, false}} {
		direction(c.direction)
		sess := "compacted-" + strconv.Itoa(c.direction)
		if err := app.BindSession(filepath.Dir(repoDir), sess, "W-0101"); err != nil {
			t.Fatal(err)
		}
		out, err := execCerneStdin(t, sessionPayload(sess, projDir, "compact"), "hook", "session-context", "--format", "codex")
		if err != nil {
			t.Fatal(err, out)
		}
		var sc sessionContext
		if err := json.Unmarshal([]byte(out), &sc); err != nil {
			t.Fatal(err, out)
		}
		text := sc.HookSpecificOutput.AdditionalContext
		if n := utf8.RuneCountInString(text); n >= 10000 {
			t.Errorf("compacted, direction %d: %d characters", c.direction, n)
		}
		for _, want := range []string{"AFTER COMPACTION", "W-0101", "cerne show HO-0009", "cerne context F-0091"} {
			if !strings.Contains(text, want) {
				t.Errorf("compacted, direction %d: lacks %q", c.direction, want)
			}
		}
		if got := strings.Contains(text, "Out of scope (F-0091 spec):"); got != c.whole {
			t.Errorf("compacted, direction %d: whole resume %v, want %v", c.direction, got, c.whole)
		}
	}
}
