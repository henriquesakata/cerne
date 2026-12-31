package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/store"
)

func sessionStartJSON(t *testing.T, sess, cwd string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"session_id": sess, "cwd": cwd, "hook_event_name": "SessionStart", "source": "startup"})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// TestHookChannelExportsSession (F-0325): session start exports CERNE_SESSION
// through CLAUDE_ENV_FILE so the agent's own commands (msg, next, status) know
// their session. Only an id that is inert when the file is sourced by bash is
// written, appended after whatever other hooks exported.
func TestHookChannelExportsSession(t *testing.T) {
	projDir, _, _ := setupProject(t)
	env := filepath.Join(t.TempDir(), "env.sh")
	if err := os.WriteFile(env, []byte("export OTHER=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_ENV_FILE", env)

	if out, err := execCerneStdin(t, sessionStartJSON(t, "4f1c-9a_b.2", projDir), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatalf("hook channel: %v\n%s", err, out)
	}
	for _, bad := range []string{"a;rm -rf x", "a b", "$(id)", "", "x\nexport Y=1"} {
		if out, err := execCerneStdin(t, sessionStartJSON(t, bad, projDir), "hook", "channel", "--point", "session-start"); err != nil {
			t.Fatalf("hook channel %q: %v\n%s", bad, err, out)
		}
	}
	got, err := os.ReadFile(env)
	if err != nil {
		t.Fatal(err)
	}
	if want := "export OTHER=1\nexport CERNE_SESSION=4f1c-9a_b.2\n"; string(got) != want {
		t.Fatalf("env file = %q, want %q", got, want)
	}

	t.Setenv("CLAUDE_ENV_FILE", "")
	if out, err := execCerneStdin(t, sessionStartJSON(t, "s2", projDir), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatalf("without CLAUDE_ENV_FILE: %v\n%s", err, out)
	}
}

// TestHookChannelSessionStart (F-0325 crit. 15/19, F-0769 crit. 11): session
// start prints the session's card notices as plain text (the script's stdout is
// plain text — JSON would break it), then nothing; a garbage payload is silence.
func TestHookChannelSessionStart(t *testing.T) {
	boardOff(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	projDir, _, block := noticeFixture(t)
	payload := sessionStartJSON(t, "sess-a", projDir)

	if out, err := execCerneStdin(t, payload, "hook", "channel", "--point", "session-start"); err != nil || out != block {
		t.Fatalf("first session start: %v\n%q", err, out)
	}
	if out, err := execCerneStdin(t, payload, "hook", "channel", "--point", "session-start"); err != nil || out != "" {
		t.Fatalf("nothing new: %v %q, want zero bytes", err, out)
	}
	if out, err := execCerneStdin(t, "garbage{", "hook", "channel", "--point", "session-start"); err != nil || out != "" {
		t.Fatalf("garbage payload: %v %q", err, out)
	}
}

// TestHookSessionContextIncludesNotices (F-0769 crit. 11): the
// provider-envelope session start (F-0174 parity: Codex, Cursor, Gemini)
// carries the notices at the end of its context, once.
func TestHookSessionContextIncludesNotices(t *testing.T) {
	projDir, _, block := noticeFixture(t)
	payload := hookJSON(t, "sess-a", projDir, "", nil, nil)

	out, err := execCerneStdin(t, payload, "hook", "session-context", "--format", "codex")
	if err != nil {
		t.Fatalf("session-context: %v\n%s", err, out)
	}
	if c := contextEnvelope(t, out); !strings.HasSuffix(c.HookSpecificOutput.AdditionalContext, "\n\n"+block) {
		t.Fatalf("context does not end with the notices:\n%s", c.HookSpecificOutput.AdditionalContext)
	}
	if out, err = execCerneStdin(t, payload, "hook", "session-context", "--format", "codex"); err != nil || strings.Contains(out, cardLine) {
		t.Fatalf("delivered twice: %v\n%s", err, out)
	}
}

// TestHookChannelSubagentTaskOnly (F-0769 crit. 11 and 13): a subagent shares
// its parent's session id, so it gets its task and takes no notice.
func TestHookChannelSubagentTaskOnly(t *testing.T) {
	boardOff(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	projDir, repoDir, block := noticeFixture(t)
	work := sessionWorkID(t, repoDir, "sess-a")
	payload := sessionStartJSON(t, "sess-a", projDir)

	// F-0661: a work with no card is named too.
	want := "THIS SESSION'S WORK: " + work + " — Mexer no servidor [active] (no card among its refs; details: cerne show " + work + ")\n"
	for i := range 2 {
		if out, err := execCerneStdin(t, payload, "hook", "channel", "--point", "subagent"); err != nil || out != want {
			t.Fatalf("subagent start %d: %v %q", i+1, err, out)
		}
	}
	if out, err := execCerneStdin(t, payload, "hook", "channel", "--point", "session-start"); err != nil || out != block {
		t.Fatalf("parent lost the notice to a subagent: %v %q", err, out)
	}
}

const cardLine = "F-0001: candidate → approved by local"

// noticeFixture: sess-a on a live work, with one card notice pending; block is
// what a contact point prints for it.
func noticeFixture(t *testing.T) (projDir, repoDir, block string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
	seedCardNotice(t, repoDir, "sess-a", cardLine)
	return projDir, repoDir, "cerne: card state changed since this session last looked:\n- " + cardLine + "\n"
}

// sessionWorkID is the work session sess is bound to.
func sessionWorkID(t *testing.T, repoDir, sess string) string {
	t.Helper()
	id, ok, err := app.CurrentBinding(filepath.Dir(repoDir), repoDir, sess, "")
	if err != nil || !ok {
		t.Fatalf("binding of %s: %v %v", sess, ok, err)
	}
	return id
}

func startBoundWork(t *testing.T, projDir, repoDir, sess, title string, extra ...string) string {
	t.Helper()
	out, err := execCerne(t, append([]string{"work", "start", title, "--dir", projDir}, extra...)...)
	if err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	id := workIDRe.FindString(out)
	if id == "" {
		t.Fatalf("no W- id in %q", out)
	}
	if err := app.BindSession(filepath.Dir(repoDir), sess, id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestHookEnvelopeEscapesControlChars (F-0325, critic C1): the subagent hook
// builds its JSON envelope in Go, so a card title carrying ESC or other
// control characters (pasted ANSI build output) still yields valid JSON that
// round-trips the exact text.
func TestHookEnvelopeEscapesControlChars(t *testing.T) {
	text := "rules\n#7 W-0001: build output: \x1b[31mFAIL\x1b[0m \x01\x02\x1f tab\there \"quoted\" \\ back"
	out, err := execCerneStdin(t, text, "hook", "envelope", "--event", "SubagentStart")
	if err != nil {
		t.Fatalf("hook envelope: %v\n%s", err, out)
	}
	c := contextEnvelope(t, out)
	if c.HookSpecificOutput.HookEventName != "SubagentStart" || c.HookSpecificOutput.AdditionalContext != text {
		t.Fatalf("envelope = %+v", c)
	}
	for _, b := range []byte(out[:len(out)-1]) {
		if b < 0x20 {
			t.Fatalf("raw control byte %#x in the JSON:\n%q", b, out)
		}
	}
}

func sessionStart(t *testing.T, projDir string) string {
	t.Helper()
	t.Setenv("CLAUDE_ENV_FILE", "")
	boardOff(t)
	return sessionStartBoard(t, projDir)
}

// boardOff makes the session-start board load fail, so tests of the other
// session-start output see zero bytes of board.
func boardOff(t *testing.T) {
	t.Helper()
	old := loadBoard
	loadBoard = func(string, int, time.Time) (func(int) (string, error), error) { return nil, errors.New("board off") }
	t.Cleanup(func() { loadBoard = old })
}

// sessionStartBoard is sessionStart with the real board loader.
func sessionStartBoard(t *testing.T, projDir string) string {
	t.Helper()
	t.Setenv("CLAUDE_ENV_FILE", "")
	out, err := execCerneStdin(t, sessionStartJSON(t, "sess-f0409", projDir), "hook", "channel", "--point", "session-start")
	if err != nil {
		t.Fatalf("hook channel: %v\n%s", err, out)
	}
	return out
}

func setSyncSkills(t *testing.T, projDir string, on bool) {
	t.Helper()
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.SyncSkills = on
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
}

// TestHookChannelSessionStartStaleSkills (F-0405 crit. 2, 3, 6): a stale
// canonical skill is rewritten with a one-line note when sync_skills is on,
// only flagged (nothing written) when it is off, and an up-to-date project
// prints nothing.
func TestHookChannelSessionStartStaleSkills(t *testing.T) {
	projDir, _, _ := setupProject(t)
	if out := sessionStart(t, projDir); out != "" {
		t.Fatalf("everything current must print nothing, got %q", out)
	}
	stale := filepath.Join(projDir, ".claude", "skills", "cerne-authoring", "SKILL.md")
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	out := sessionStart(t, projDir)
	if !strings.Contains(out, "run `cerne update`") || strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
		t.Fatalf("without sync_skills want one warning line naming the fix, got %q", out)
	}
	if raw, _ := os.ReadFile(stale); string(raw) != "old" {
		t.Fatal("warning mode must not write")
	}

	setSyncSkills(t, projDir, true)
	out = sessionStart(t, projDir)
	if !strings.Contains(out, "cerne-authoring") || !strings.Contains(out, "next session") {
		t.Fatalf("with sync_skills want an updated note, got %q", out)
	}
	if raw, _ := os.ReadFile(stale); string(raw) == "old" {
		t.Fatal("sync_skills must rewrite the skill")
	}
	if out := sessionStart(t, projDir); out != "" {
		t.Fatalf("second start must be silent, got %q", out)
	}
}

// TestHookChannelSessionStartStaleHooks (F-0405 crit. 4): a diverging managed
// hook only produces a counted warning line; the file stays untouched. The
// subagent point does not run the check.
func TestHookChannelSessionStartStaleHooks(t *testing.T) {
	projDir, _, _ := setupProject(t)
	setSyncSkills(t, projDir, true)
	script := filepath.Join(projDir, ".claude", "hooks", hooks.Assets()[1].Script)
	if err := os.WriteFile(script, []byte("#!/bin/sh\n# local\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := sessionStart(t, projDir)
	if !strings.Contains(out, "1 managed hook") || !strings.Contains(out, "run `cerne update`") || strings.Count(out, "\n") != 1 {
		t.Fatalf("want a counted hook warning, got %q", out)
	}
	if raw, _ := os.ReadFile(script); string(raw) != "#!/bin/sh\n# local\n" {
		t.Fatal("the hook script was rewritten at session start")
	}
	sub, err := execCerneStdin(t, sessionStartJSON(t, "s", projDir), "hook", "channel", "--point", "subagent")
	if err != nil || sub != "" {
		t.Fatalf("subagent point: %v %q, want silence", err, sub)
	}
}

// B-0141: in a desktop worktree session Claude Code runs the hooks and reads
// the skills of $CLAUDE_PROJECT_DIR, the main checkout, not of the cwd. The
// session start checks and lists that folder, so a stale hook there is
// flagged and the listing is the one Claude Code read.
func TestSessionStartChecksTheFolderClaudeCodeRuns(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	projDir, _, repoDir := setupProject(t) // the worktree: up to date
	skillFixture(t, projDir, "only-in-worktree", "w")
	main := t.TempDir() // the main checkout of the same project
	raw, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(main, ".cernerc"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := hooks.Install(main); err != nil {
		t.Fatal(err)
	}
	if _, err := skills.Install(main); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(main, ".claude", "hooks", hooks.Assets()[1].Script)
	if err := os.WriteFile(script, []byte("#!/bin/sh\n# old\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	skillFixture(t, main, "only-in-main", "m")
	if out := sessionStart(t, projDir); strings.Contains(out, "managed hook") {
		t.Fatalf("without CLAUDE_PROJECT_DIR the worktree is current, got %q", out)
	}

	t.Setenv("CLAUDE_PROJECT_DIR", main)
	out := sessionStart(t, projDir)
	if !strings.Contains(out, "1 managed hook") || !strings.Contains(out, main) {
		t.Errorf("want the stale hook of %s flagged with its folder, got %q", main, out)
	}
	log, _ := os.ReadFile(skillLogPath(repoDir))
	last := strings.TrimSpace(string(log))
	last = last[strings.LastIndex(last, "\n")+1:]
	if !strings.Contains(last, `"only-in-main"`) || strings.Contains(last, `"only-in-worktree"`) {
		t.Errorf("listing is not the one of %s: %s", main, last)
	}

	// Another project's folder in the variable changes nothing.
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, ".cernerc"), []byte("project_id = \"other\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", other)
	if out := sessionStart(t, projDir); strings.Contains(out, "managed hook") {
		t.Errorf("a foreign CLAUDE_PROJECT_DIR was checked: %q", out)
	}
}

// BenchmarkHookChannelSessionStart (F-0405 crit. 5) measures what the feature
// adds to the session-start contact point: the managed-asset staleness check,
// with everything current and with one stale skill (sync_skills off, so the
// stale case does not write).
func BenchmarkHookChannelSessionStart(b *testing.B) {
	proj := b.TempDir()
	if _, err := skills.Install(proj); err != nil {
		b.Fatal(err)
	}
	if _, err := hooks.Install(proj); err != nil {
		b.Fatal(err)
	}
	b.Run("current", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if staleManagedNotice(proj, false) != "" {
				b.Fatal("unexpected notice")
			}
		}
	})
	b.Run("stale-skill", func(b *testing.B) {
		path := filepath.Join(proj, ".claude", "skills", "cerne-authoring", "SKILL.md")
		if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
			b.Fatal(err)
		}
		for i := 0; i < b.N; i++ {
			if staleManagedNotice(proj, false) == "" {
				b.Fatal("expected notice")
			}
		}
	})
}

// TestHookChannelSessionStartFailOpen (F-0405 crit. 5): with sync_skills on and
// an unwritable skills tree, the rewrite fails silently — empty output, exit 0.
func TestHookChannelSessionStartFailOpen(t *testing.T) {
	projDir, _, _ := setupProject(t)
	setSyncSkills(t, projDir, true)
	skillsDir := filepath.Join(projDir, ".claude", "skills")
	stale := filepath.Join(skillsDir, "cerne-authoring", "SKILL.md")
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(stale)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stale, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755); os.Chmod(stale, 0o644) })
	if out := sessionStart(t, projDir); out != "" {
		t.Fatalf("unwritable skills tree must be silent, got %q", out)
	}
}

// TestHookChannelSessionStartUnreadableIsUnknown (F-0405): a read error other
// than not-exist is not staleness — nothing printed, nothing rewritten.
func TestHookChannelSessionStartUnreadableIsUnknown(t *testing.T) {
	projDir, _, _ := setupProject(t)
	for _, on := range []bool{false, true} {
		setSyncSkills(t, projDir, on)
		skill := filepath.Join(projDir, ".claude", "skills", "cerne-authoring", "SKILL.md")
		if err := os.Chmod(skill, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(skill, 0o644) })
		if out := sessionStart(t, projDir); out != "" {
			t.Fatalf("sync_skills=%v: unreadable skill must be silent, got %q", on, out)
		}
		os.Chmod(skill, 0o644)
	}
}

// boardSection cuts the "In progress" and "Pending handoffs" sections out of a
// generated CONTEXT.md.
func boardSection(t *testing.T, ctx string) string {
	t.Helper()
	a, b := strings.Index(ctx, "## In progress"), strings.Index(ctx, "## Features")
	if a < 0 || b < a {
		t.Fatalf("no board in CONTEXT.md:\n%s", ctx)
	}
	return ctx[a:b]
}

// TestHookChannelSessionStartBoard (F-0409 crit. 1): session start prints the
// board read from the clone, equal as a whole to the CONTEXT.md sections
// generated from the same clone with the same now and the same recent window
// (cfg.RecentWorkWindowDays(), the source `pull` uses), on a fixture with an
// active work, an idle work and pending handoffs.
func TestHookChannelSessionStartBoard(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RecentWorkDays = 3
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
	days := cfg.RecentWorkWindowDays()
	now := time.Now().UTC()
	for _, w := range []store.Work{
		{ID: "W-0001", Title: "Mexer no servidor", State: domain.WorkActive, Actor: "a", CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour)},
		{ID: "W-0002", Title: "Parado", State: domain.WorkActive, Actor: "a", CreatedAt: now.AddDate(0, 0, -5), UpdatedAt: now.AddDate(0, 0, -5)},
	} {
		if err := store.SaveWork(repoDir, w); err != nil {
			t.Fatal(err)
		}
	}
	for i, from := range []string{"W-0001", "W-0009"} {
		at := now.Add(-time.Duration(i+2) * time.Hour)
		h := store.Handoff{ID: fmt.Sprintf("HO-%04d", i+1), State: domain.HandoffPending, FromWork: from, Actor: "agent:a@b", CreatedAt: at, UpdatedAt: at}
		if err := store.SaveHandoff(repoDir, h); err != nil {
			t.Fatal(err)
		}
	}
	old := loadBoard
	loadBoard = func(dir string, d int, _ time.Time) (func(int) (string, error), error) { return old(dir, d, now) }
	t.Cleanup(func() { loadBoard = old })

	docs := filepath.Join(t.TempDir(), ".docs")
	if _, err := materialize.MaterializeAt(repoDir, docs, "", false, days, now); err != nil {
		t.Fatal(err)
	}
	ctx, err := os.ReadFile(filepath.Join(docs, "CONTEXT.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimLeft(boardSection(t, string(ctx)), "\n")
	want = strings.TrimRight(want, "\n") + "\n"
	out := sessionStartBoard(t, projDir)
	if out != want || !strings.Contains(out, "idle for over 3 days") || !strings.Contains(out, "## Pending handoffs") {
		t.Fatalf("board differs from CONTEXT.md sections\nwant:\n%s\ngot:\n%s", want, out)
	}
}

// F-0409 crit. 4: no active work is one line, not silence.
func TestHookChannelSessionStartBoardEmpty(t *testing.T) {
	projDir, _, _ := setupProject(t)
	if out := sessionStartBoard(t, projDir); out != "- no active work\n" {
		t.Fatalf("got %q", out)
	}
}

// F-0409 crit. 3: a failing or stalled load prints no board and exits 0.
func TestHookChannelSessionStartBoardFailOpen(t *testing.T) {
	projDir, _, _ := setupProject(t)
	old, oldD := loadBoard, boardDeadline
	t.Cleanup(func() { loadBoard, boardDeadline = old, oldD })
	loadBoard = func(string, int, time.Time) (func(int) (string, error), error) { return nil, errors.New("boom") }
	if out := sessionStartBoard(t, projDir); out != "" {
		t.Fatalf("error must print no board, got %q", out)
	}
	boardDeadline = 50 * time.Millisecond
	loadBoard = func(string, int, time.Time) (func(int) (string, error), error) {
		time.Sleep(2 * time.Second)
		return func(int) (string, error) { return "late\n", nil }, nil
	}
	start := time.Now()
	if out := sessionStartBoard(t, projDir); out != "" || time.Since(start) > time.Second {
		t.Fatalf("stalled load: out %q after %v", out, time.Since(start))
	}
}

// F-0409 crit. 6: the subagent point prints no board.
func TestHookChannelSubagentNoBoard(t *testing.T) {
	projDir, _, _ := setupProject(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	out, err := execCerneStdin(t, sessionStartJSON(t, "sess-sub", projDir), "hook", "channel", "--point", "subagent")
	if err != nil || out != "" {
		t.Fatalf("subagent: %v %q", err, out)
	}
}

// F-0409 crit. 2: a clone fetched more than 24 h ago is flagged after the
// board; a recent fetch, or none recorded, prints nothing extra.
func TestHookChannelSessionStartBoardFetchAge(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	fh := filepath.Join(repoDir, ".git", "FETCH_HEAD")
	if err := os.WriteFile(fh, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	set := func(age time.Duration) {
		at := time.Now().Add(-age)
		if err := os.Chtimes(fh, at, at); err != nil {
			t.Fatal(err)
		}
	}
	set(time.Hour)
	if out := sessionStartBoard(t, projDir); out != "- no active work\n" {
		t.Fatalf("recent fetch: %q", out)
	}
	set(50 * time.Hour)
	want := "- no active work\ncerne: clone last fetched 2 day(s) ago: `cerne pull`.\n"
	if out := sessionStartBoard(t, projDir); out != want {
		t.Fatalf("old fetch: got %q want %q", out, want)
	}
	os.Remove(fh)
	if out := sessionStartBoard(t, projDir); out != "- no active work\n" {
		t.Fatalf("no FETCH_HEAD: %q", out)
	}
}

// BenchmarkHookChannelSessionStartBoard (F-0409 crit. 3): what the board adds
// to the session-start contact point — load + render — on a fixture backend
// with 300 works (60 active) and 3000 events.
func BenchmarkHookChannelSessionStartBoard(b *testing.B) {
	dir := b.TempDir()
	if err := store.InitLayout(dir, store.Project{Name: "Bench"}); err != nil {
		b.Fatal(err)
	}
	now := time.Now().UTC()
	for i := 1; i <= 300; i++ {
		st := domain.WorkDone
		if i%5 == 0 {
			st = domain.WorkActive
		}
		at := now.Add(-time.Duration(i) * time.Hour)
		w := store.Work{ID: fmt.Sprintf("W-%04d", i), Title: "bench work", State: st, Actor: "agent", CreatedAt: at, UpdatedAt: at}
		if err := store.SaveWork(dir, w); err != nil {
			b.Fatal(err)
		}
	}
	for i := 0; i < 3000; i++ {
		ev := domain.Event{ID: fmt.Sprintf("e-%d", i), At: now.Add(-time.Duration(i) * time.Minute), EntityID: "F-0001", Type: "feature.doc_edited", Actor: "x"}
		if err := store.AppendEvent(dir, ev); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		render, err := loadBoardFromClone(dir, 14, time.Now())
		if err != nil {
			b.Fatal(err)
		}
		if out, err := render(sessionStartRunes); err != nil || out == "" {
			b.Fatalf("%v %q", err, out)
		}
	}
}

// A panic in the loader fails open: no board, exit unchanged.
func TestHookChannelSessionStartBoardPanicFailsOpen(t *testing.T) {
	projDir, _, _ := setupProject(t)
	old := loadBoard
	t.Cleanup(func() { loadBoard = old })
	loadBoard = func(string, int, time.Time) (func(int) (string, error), error) { panic("boom") }
	if out := sessionStartBoard(t, projDir); out != "" {
		t.Fatalf("got %q", out)
	}
}

// F-0409 crit. 2: exactly 24 h is recent, 25 h is not; days round down.
func TestFetchAgeNoticeBoundary(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	fh := filepath.Join(repo, ".git", "FETCH_HEAD")
	if err := os.WriteFile(fh, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for age, want := range map[time.Duration]string{
		24 * time.Hour: "",
		25 * time.Hour: "1 day(s) ago",
		47 * time.Hour: "1 day(s) ago",
		48 * time.Hour: "2 day(s) ago",
	} {
		at := now.Add(-age)
		if err := os.Chtimes(fh, at, at); err != nil {
			t.Fatal(err)
		}
		got := fetchAgeNotice(repo, now)
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Fatalf("age %v: got %q, want it to contain %q", age, got, want)
		}
	}
}

// TestHookChannelSessionStartOrder (F-0409): the F-0405 line, the board, the
// age line and the card notices come out in that order, real loader.
func TestHookChannelSessionStartOrder(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	startBoundWork(t, projDir, repoDir, "sess-f0409", "Mexer no servidor")
	seedCardNotice(t, repoDir, "sess-f0409", cardLine)
	stale := filepath.Join(projDir, ".claude", "skills", "cerne-authoring", "SKILL.md")
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	fh := filepath.Join(repoDir, ".git", "FETCH_HEAD")
	if err := os.WriteFile(fh, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-50 * time.Hour)
	if err := os.Chtimes(fh, at, at); err != nil {
		t.Fatal(err)
	}
	out := sessionStartBoard(t, projDir)
	last := -1
	for _, marker := range []string{"canonical skill(s) out of date", "## In progress", "last fetched 2 day(s) ago", "card state changed"} {
		i := strings.Index(out, marker)
		if i <= last {
			t.Fatalf("%q out of order (at %d, previous %d):\n%s", marker, i, last, out)
		}
		last = i
	}
}

// TestHookChannelPluginMode (F-0454 criterion 7): run from the Claude Code
// plugin (CERNE_PLUGIN=1), session start does not flag the project's hooks and
// skills that are simply absent — the plugin delivers them — nor writes them,
// even with sync_skills; a present copy that diverges is still flagged. It also
// stamps CERNE_ACTOR=agent for the session's Bash calls, which `cerne hook
// install`'s settings.json would otherwise carry, so the human gates hold.
func TestHookChannelPluginMode(t *testing.T) {
	projDir, _, _ := setupProject(t)
	setSyncSkills(t, projDir, true)
	for _, d := range []string{"hooks", "skills"} {
		if err := os.RemoveAll(filepath.Join(projDir, ".claude", d)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CERNE_PLUGIN", "1")
	if out := sessionStart(t, projDir); out != "" {
		t.Fatalf("plugin mode with absent assets must print nothing, got %q", out)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".claude", "skills")); !os.IsNotExist(err) {
		t.Fatalf("plugin mode must not install the skills the plugin delivers (stat err %v)", err)
	}

	script := filepath.Join(projDir, ".claude", "hooks", hooks.Assets()[1].Script)
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/bin/sh\n# local\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out := sessionStart(t, projDir); !strings.Contains(out, "1 managed hook") {
		t.Fatalf("a present diverging hook must still be flagged, got %q", out)
	}

	env := filepath.Join(t.TempDir(), "env.sh")
	t.Setenv("CLAUDE_ENV_FILE", env)
	if out, err := execCerneStdin(t, sessionStartJSON(t, "f9cf13e4-914f-48fb-adfa-0cdced7a210e", projDir), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatalf("hook channel: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(env); string(got) != "export CERNE_SESSION=f9cf13e4-914f-48fb-adfa-0cdced7a210e\nexport CERNE_ACTOR=agent\n" {
		t.Fatalf("env file = %q, want the session and the agent actor", got)
	}
	t.Setenv("CERNE_PLUGIN", "")
	if err := os.Remove(env); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerneStdin(t, sessionStartJSON(t, "s2", projDir), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatalf("hook channel: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(env); string(got) != "export CERNE_SESSION=s2\n" {
		t.Fatalf("outside the plugin the actor comes from settings.json, env file = %q", got)
	}
}

// seedCardNotice leaves a card notice for sess in the project's cache, in the
// file format F-0504's transitions write.
func seedCardNotice(t *testing.T, repoDir, sess, line string) {
	t.Helper()
	dir := filepath.Join(filepath.Dir(repoDir), "notices")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"entity": "F-0001", "line": line, "at": time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, sess+".ndjson"), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestHookNoticesAtContactPoints (F-0504 crit. 5): a card notice comes out at
// the session's first contact point — a prompt, a tool call, an edit, a
// session start — and only once.
func TestHookNoticesAtContactPoints(t *testing.T) {
	boardOff(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	const line = "F-0001: candidate → approved by local"
	for _, c := range []struct {
		name  string
		stdin func(projDir string) string
		args  []string
	}{
		{"prompt", func(p string) string { return promptJSON(t, "sess-a", p, "continua") }, []string{"hook", "prompt-notes"}},
		{"tool", func(p string) string { return bashJSON(t, "sess-a", p, "go test ./...") }, []string{"hook", "tool-notes"}},
		{"edit", func(p string) string {
			return hookJSON(t, "sess-a", p, "Edit", map[string]any{"file_path": filepath.Join(p, "a.go")}, nil)
		}, []string{"hook", "work-gate"}},
		{"session start", func(p string) string { return sessionStartJSON(t, "sess-a", p) }, []string{"hook", "channel", "--point", "session-start"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
			seedCardNotice(t, repoDir, "sess-a", line)

			out, err := execCerneStdin(t, c.stdin(projDir), c.args...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", c.args, err, out)
			}
			if !strings.Contains(out, line) {
				t.Fatalf("%v: want the notice:\n%s", c.args, out)
			}
			if out, err := execCerneStdin(t, c.stdin(projDir), c.args...); err != nil || strings.Contains(out, line) {
				t.Fatalf("%v: notice shown twice (%v):\n%s", c.args, err, out)
			}
		})
	}

	t.Run("subagent tool call leaves it", func(t *testing.T) {
		projDir, _, repoDir := setupProject(t)
		startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
		seedCardNotice(t, repoDir, "sess-a", line)
		var in map[string]any
		if err := json.Unmarshal([]byte(bashJSON(t, "sess-a", projDir, "go test ./...")), &in); err != nil {
			t.Fatal(err)
		}
		in["agent_id"] = "a1b2" // inside a subagent the session_id is still the parent's
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := execCerneStdin(t, string(raw), "hook", "tool-notes"); err != nil || strings.Contains(out, line) {
			t.Fatalf("a subagent's tool call took the session's notice (%v):\n%s", err, out)
		}
		if out, err := execCerneStdin(t, bashJSON(t, "sess-a", projDir, "go test ./..."), "hook", "tool-notes"); err != nil || !strings.Contains(out, line) {
			t.Fatalf("the session lost its notice to a subagent (%v):\n%s", err, out)
		}
	})

	t.Run("subagent peek leaves it", func(t *testing.T) {
		projDir, _, repoDir := setupProject(t)
		startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
		seedCardNotice(t, repoDir, "sess-a", line)
		payload := sessionStartJSON(t, "sess-a", projDir)
		if out, err := execCerneStdin(t, payload, "hook", "channel", "--point", "subagent"); err != nil || strings.Contains(out, line) {
			t.Fatalf("subagent took the session's notice (%v):\n%s", err, out)
		}
		if out, err := execCerneStdin(t, payload, "hook", "channel", "--point", "session-start"); err != nil || !strings.Contains(out, line) {
			t.Fatalf("the session lost its notice to a subagent (%v):\n%s", err, out)
		}
	})
}

// TestNextLeavesCardNotices (F-0504 crit. 5): `cerne next` and `status
// --active` never take the card notices. A subagent inherits its parent's
// CERNE_SESSION and the CLI cannot tell it apart, so taking them there would
// hand the parent's notices to a subagent; the hook before the command shows
// them to the session instead.
func TestNextLeavesCardNotices(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
	const line = "F-0001: candidate → approved by local"
	seedCardNotice(t, repoDir, "sess-a", line)
	t.Setenv("CERNE_SESSION", "sess-a")
	for _, args := range [][]string{{"next", "--dir", projDir}, {"status", "--active", "--dir", projDir}} {
		if out, err := execCerne(t, args...); err != nil || strings.Contains(out, line) {
			t.Fatalf("%v took the card notice (%v):\n%s", args, err, out)
		}
	}
	if out, err := execCerneStdin(t, bashJSON(t, "sess-a", projDir, "cerne next"), "hook", "tool-notes"); err != nil || !strings.Contains(out, line) {
		t.Fatalf("the hook before the command lost the notice (%v):\n%s", err, out)
	}
}
