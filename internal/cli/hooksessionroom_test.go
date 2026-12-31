package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/version"
)

// tableProject is one row group of the session start table: what is fixed in a
// project. The rest of a row changes between two starts.
type tableProject struct {
	modules []string
	linked  bool
	large   bool
}

// startRow is what one session start has beside its project.
type startRow struct {
	direction, notices int
	compacted, oneOff  bool
}

// listedItem is a thing a start lists: each one is in the text, or the text has
// the command that brings the list.
type listedItem struct{ id, command string }

type startTable struct {
	orca              bool // a start in an Orca session (F-0813)
	p                 tableProject
	projDir, repoDir  string
	cacheDir, docText string
	items             []listedItem
}

func newStartTable(t *testing.T, p tableProject) *startTable {
	t.Helper()
	projDir, _, repoDir := setupProject(t, p.modules...)
	tb := &startTable{p: p, projDir: projDir, repoDir: repoDir, cacheDir: filepath.Dir(repoDir)}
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
	blockSessionRefresh(t, projDir) // it would reset the clone under the table
	tb.items = []listedItem{{"D-0002", "cerne decision list"}, {"N-0001", "cerne note list --when always"}}
	tb.fill(t)
	if p.linked {
		if err := project.SetSettingValue(projDir, project.BasesSetting, project.ScopeProject, []map[string]string{{"name": "company-hub", "backend": filepath.Join(t.TempDir(), "hub.git")}}); err != nil {
			t.Fatal(err)
		}
	}
	return tb
}

// fill writes the works, handoffs and caveats of the state, the abandoned
// items and what a compaction resumes.
func (tb *startTable) fill(t *testing.T) {
	t.Helper()
	works, others := 1, 1
	if tb.p.large {
		works, others = 43, 12
	}
	now := time.Now().UTC()
	old := now.AddDate(0, 0, -60)
	until := now.AddDate(0, 0, -20).Format(time.DateOnly) // overdue, the longer line
	errs := []error{
		store.SaveDecision(tb.repoDir, store.Decision{ID: "D-0090", Title: "Replaced", State: domain.DecisionSuperseded, CreatedAt: old, UpdatedAt: old}),
		store.SaveFeature(tb.repoDir, store.Feature{ID: "F-0090", Title: "Dropped", State: domain.StateRejected, CreatedAt: old, UpdatedAt: old}),
	}
	for i := range works + 1 {
		id, at := fmt.Sprintf("W-%04d", 100+i), now
		if i == works {
			at = old // the idle line
		} else {
			tb.items = append(tb.items, listedItem{id, "cerne work list"})
		}
		w := store.Work{ID: id, Title: strings.Repeat("b", 90), Actor: "agent:x", State: domain.WorkActive, CreatedAt: at, UpdatedAt: at}
		if i == 0 {
			w.Refs = []string{"F-0091"}
		}
		errs = append(errs, store.SaveWork(tb.repoDir, w))
	}
	for i := range others {
		ho, cv := fmt.Sprintf("HO-%04d", 100+i), fmt.Sprintf("CV-%04d", 100+i)
		tb.items = append(tb.items, listedItem{ho, "cerne handoff list"}, listedItem{cv, "cerne caveat list"})
		errs = append(errs,
			store.SaveHandoff(tb.repoDir, store.Handoff{ID: ho, FromWork: "W-0101", State: domain.HandoffPending, Actor: "agent:x", Next: strings.Repeat("c", 90), CreatedAt: now, UpdatedAt: now}),
			store.SaveCaveat(tb.repoDir, store.Caveat{ID: cv, Gist: strings.Repeat("d", 150), Until: until, State: domain.CaveatActive, CreatedAt: now, UpdatedAt: now}))
	}
	spec := "## Fora de escopo\n\n" + strings.Repeat("- "+strings.Repeat("e", 300)+"\n", 3)
	errs = append(errs,
		os.MkdirAll(filepath.Join(tb.repoDir, "content", "features", "F-0091"), 0o755),
		os.WriteFile(filepath.Join(tb.repoDir, "content", "features", "F-0091", "spec.md"), []byte(spec), 0o644),
		store.SaveFeature(tb.repoDir, store.Feature{ID: "F-0091", Title: strings.Repeat("t", 90), State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}),
		store.SaveHandoff(tb.repoDir, store.Handoff{ID: "HO-0009", FromWork: "W-0100", State: domain.HandoffPending, Actor: "agent:x", Next: strings.Repeat("n", 280), CreatedAt: now.Add(time.Second), UpdatedAt: now}))
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// prepare puts the project in the state of row r for the session sess of the
// builder whose guide is p.
func (tb *startTable) prepare(t *testing.T, r startRow, sess string, p hooks.Provider) {
	t.Helper()
	tb.docText = strings.Repeat("north ", r.direction/6+1)[:r.direction]
	now := time.Now().UTC()
	fetched := now
	var errs []error
	errs = append(errs, os.WriteFile(filepath.Join(tb.repoDir, "content", "decisions", "D-0001.md"), []byte("## Decision\n\n"+tb.docText+"\n"), 0o644))
	claim := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "update-notified-v1.1.0")
	docs, away := filepath.Join(tb.projDir, ".docs", "CONTEXT.md"), filepath.Join(tb.projDir, ".docs", "away")
	if r.oneOff {
		fetched = now.Add(-72 * time.Hour)
		errs = append(errs, os.RemoveAll(claim), os.RemoveAll(filepath.Dir(filepath.Join(tb.projDir, filepath.FromSlash(skills.GuidePath(tb.projDir, p))))))
		if _, err := os.Stat(docs); err == nil {
			errs = append(errs, os.Rename(docs, away))
		}
	} else {
		errs = append(errs, os.WriteFile(claim, nil, 0o644))
		if _, err := os.Stat(away); err == nil {
			errs = append(errs, os.Rename(away, docs))
		}
	}
	errs = append(errs, os.Chtimes(filepath.Join(tb.repoDir, ".git", "FETCH_HEAD"), fetched, fetched))
	if r.notices > 0 {
		var lines strings.Builder
		for i := range r.notices {
			lines.Write(mustJSON(t, map[string]any{"entity": "F-0001", "at": now, "line": fmt.Sprintf("card %02d: draft → approved %s", i, strings.Repeat("x", 120))}))
			lines.WriteString("\n")
		}
		errs = append(errs, os.MkdirAll(filepath.Join(tb.cacheDir, "notices"), 0o755),
			os.WriteFile(filepath.Join(tb.cacheDir, "notices", sess+".ndjson"), []byte(lines.String()), 0o644))
	}
	if r.compacted {
		errs = append(errs, app.BindSession(tb.cacheDir, sess, "W-0100"))
	}
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// check is what row r owes its agent: the size, the direction and the gates
// whole, and for every thing left out how to get it.
func (tb *startTable) check(t *testing.T, r startRow, builder, sess, text string, total int, warned bool) {
	t.Helper()
	var bad []string
	need := func(ok bool, format string, a ...any) {
		if !ok {
			bad = append(bad, fmt.Sprintf(format, a...))
		}
	}
	need(total < 10000 || warned, "%d characters and no warning", total)
	need(strings.Index(text, "HUMAN GATES") < 2000, "HUMAN GATES past what a cut output shows")
	need(strings.Contains(text, tb.docText), "the direction is cut")
	need(strings.Contains(text, "HUMAN GATES"), "no HUMAN GATES")
	need(strings.Contains(text, "(names only)") || strings.Contains(text, "`cerne --help`"), "neither the command names nor how to get them")
	for _, it := range tb.items {
		if builder == "codex" && it.command == "cerne handoff list" {
			continue // the block of these agents lists no handoff
		}
		need(strings.Contains(text, it.id) || strings.Contains(text, it.command), "%s left out without %q", it.id, it.command)
	}
	if r.notices > 0 {
		all := text + app.TakeNotices(tb.cacheDir, sess, time.Now().UTC())
		for i := range r.notices {
			id := fmt.Sprintf("card %02d: draft", i)
			need(strings.Count(all, id) == 1, "%s delivered %d times", id, strings.Count(all, id))
			need(strings.Contains(text, id) || strings.Contains(text, "cerne next"), "%s held without its command", id)
		}
	}
	if r.compacted && builder == "codex" { // Claude Code gets its resume from another hook
		for _, want := range []string{"AFTER COMPACTION", "W-0100", "ext: nnn", "cerne show HO-0009", "cerne context F-0091"} {
			need(strings.Contains(text, want), "the resume lacks %q", want)
		}
	}
	if r.oneOff {
		need(strings.Contains(text, "cerne-authoring/SKILL.md"), "the installed guide is not said")
		if _, err := os.Stat(filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "update-notified-v1.1.0")); err == nil {
			need(strings.Contains(text, "v1.1.0"), "the update notice is marked as shown and is not in the text")
		}
		// The stale clone, the managed files and the missing .docs/ last until
		// someone acts: a start with no room leaves them for the next one.
	}
	if len(bad) > 0 {
		t.Errorf("%s %+v: %s", builder, r, strings.Join(bad[:min(len(bad), 4)], "; "))
	}
}

// claudeStart is the whole Claude Code session start: the rules as the script
// builds them, then what `hook channel` prints.
func claudeStart(t *testing.T, tb *startTable, sess, source string) (int, string) {
	t.Helper()
	t.Setenv("CLAUDE_PROJECT_DIR", tb.projDir)
	if tb.orca {
		t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", "0")
		t.Setenv("ORCA_STRUCTURED_SESSION", "1")
	} else {
		t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", "1")
	}
	cfg, _, err := project.LoadConfig(tb.projDir)
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join("..", "hooks", "assets", "cerne-register-reminder.sh"))
	if err != nil {
		t.Fatal(err)
	}
	rules := hooks.SessionRules(true, doclang.PT, false) + linkedNoteRule(tb.projDir) + "\n"
	if strings.Contains(string(script), "cerne hook command-names") {
		if strings.Contains(string(script), "CERNE_HOOK_NAMES_BY_CHANNEL=1 cerne") {
			t.Setenv("CERNE_HOOK_NAMES_BY_CHANNEL", "1")
		}
		names, err := execCerne(t, "hook", "command-names")
		if err != nil {
			t.Fatal(err)
		}
		rules += names
	}
	rules = hooks.WithModules(rules, sessionModules(cfg, tb.projDir))
	n := utf8.RuneCountInString(rules)
	t.Setenv("CERNE_HOOK_RULES_CHARS", strconv.Itoa(n))
	out, err := execCerneStdin(t, sessionPayload(sess, tb.projDir, source), "hook", "channel", "--point", "session-start")
	if err != nil {
		t.Fatal(err, out)
	}
	return n + utf8.RuneCountInString(out), rules + out
}

// codexStart is the other agents' session start.
func codexStart(t *testing.T, tb *startTable, sess, source string) (int, string) {
	t.Helper()
	out, err := execCerneStdin(t, sessionPayload(sess, tb.projDir, source), "hook", "session-context", "--format", "codex")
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

// releaseAhead makes a release newer than the running binary known, for the
// update notice.
func releaseAhead(t *testing.T) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/v1.1.0", http.StatusFound)
	})
	mux.HandleFunc("/releases/tag/", func(http.ResponseWriter, *http.Request) {})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	t.Setenv("CERNE_BASE_URL", s.URL)
	t.Setenv("CERNE_NO_UPDATE_NOTIFIER", "")
	t.Setenv("CI", "")
	prev, prevExe := version.Version, updateExecutable
	t.Cleanup(func() { version.Version, updateExecutable = prev, prevExe })
	version.Version = "v1.0.0"
	updateExecutable = func() (string, error) { return "/usr/local/bin/cerne", nil }
}

// B-0190: the session start of both builders is under the limit on every row of
// this table, and what each row leaves out has its command. The directions are
// 800 (the shortest that used to pass the limit), 1,400, 1,640, 1,760 and
// 2,000; the steps between them are left out. A project whose module list or
// linked base leaves less than the direction takes is warned by `cerne lint`,
// and only there may the start pass the limit. A compaction binds the session to a work
// with a card, a handoff and out-of-scope items.
func TestSessionStartTable(t *testing.T) {
	six := []string{"backend", "frontend", "mobile", "billing", "reports", "gateway"}
	rows := 0
	var most [2]int
	for _, modules := range [][]string{nil, six[:3], six} {
		for _, linked := range []bool{false, true} {
			for _, large := range []bool{false, true} {
				p := tableProject{modules, linked, large}
				t.Run(fmt.Sprintf("modules=%d,linked=%v,large=%v", len(modules), linked, large), func(t *testing.T) {
					releaseAhead(t)
					tb := newStartTable(t, p)
					if err := project.SetSetting(tb.projDir, "update.notify", project.ScopeHost, "true"); err != nil {
						t.Fatal(err)
					}
					claudeStart(t, tb, "warm", "startup")
					codexStart(t, tb, "warm", "startup")
					failed := 0
					for _, direction := range []int{800, 1400, 1640, 1760, 2000} {
						tb.prepare(t, startRow{direction: direction}, "lint", hooks.ProviderClaude)
						findings, _ := execCerne(t, "lint", "--dir", tb.projDir)
						warned := strings.Contains(findings, "DIRECTION-TOO-LONG")
						if plain := len(p.modules) == 0 && !p.linked; warned && plain {
							t.Errorf("direction %d: warned in a plain project", direction)
						}
						for _, notices := range []int{0, 3, 30} {
							for _, compacted := range []bool{false, true} {
								for _, oneOff := range []bool{false, true} {
									r := startRow{direction, notices, compacted, oneOff}
									rows++
									for i, b := range []struct {
										name  string
										guide hooks.Provider
										start func(*testing.T, *startTable, string, string) (int, string)
									}{{"claude", hooks.ProviderClaude, claudeStart}, {"codex", hooks.ProviderCodex, codexStart}} {
										sess, source := fmt.Sprintf("%s-%d", b.name, rows), "startup"
										if compacted {
											source = "compact"
										}
										tb.prepare(t, r, sess, b.guide)
										total, text := b.start(t, tb, sess, source)
										if !warned {
											most[i] = max(most[i], total)
										}
										if !t.Failed() {
											tb.check(t, r, b.name, sess, text, total, warned)
										} else if total >= 10000 && !warned {
											failed++
										}
									}
								}
							}
						}
					}
					if failed > 0 {
						t.Logf("and %d more starts at or over the limit", failed)
					}
				})
			}
		}
	}
	t.Logf("%d rows, highest total: claude %d, codex %d", rows, most[0], most[1])
}

// F-0813 crit. 1: an Orca session is told more at the gate. One row holds it to
// the limit, the one of the table above with the least room left. A stand-in ps
// answers cerne's walk up the process tree.
func TestSessionStartOrcaContract(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no ps: always unattended on Windows")
	}
	fake := t.TempDir()
	const ps = "#!/bin/sh\nfor a; do last=$a; done\nif [ \"$last\" = 424242 ]; then echo '1 orca-provider-exec'; else echo '424242 claude'; fi\n"
	if err := os.WriteFile(filepath.Join(fake, "ps"), []byte(ps), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	releaseAhead(t)
	tb := newStartTable(t, tableProject{large: true})
	tb.orca = true
	if err := project.SetSetting(tb.projDir, "update.notify", project.ScopeHost, "true"); err != nil {
		t.Fatal(err)
	}
	claudeStart(t, tb, "warm", "startup")
	r := startRow{direction: 2000, notices: 30, oneOff: true}
	tb.prepare(t, r, "orca", hooks.ProviderClaude)
	total, text := claudeStart(t, tb, "orca", "startup")
	if !strings.Contains(text, "longest Bash `timeout`") {
		t.Fatalf("not an Orca start:\n%.1500s", text)
	}
	tb.check(t, r, "claude", "orca", text, total, false)
	t.Logf("total %d", total)
}
