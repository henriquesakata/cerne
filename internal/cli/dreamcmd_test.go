package cli

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamCLIProject is a project whose backend queue holds a project proposal
// (#1) and an instruction one (#2); a personal one sits in its cache (p1).
func dreamCLIProject(t *testing.T) (projDir, repoDir, cacheDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	t.Setenv("CERNE_ACTOR", "human")
	cacheDir = filepath.Dir(repoDir)
	if err := os.WriteFile(filepath.Join(projDir, "AGENTS.md"), []byte("# Rules\nRun `make test` before you push.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := store.DreamProposal{Count: 3, Sessions: []string{"s1", "s2", "s3"}, Status: store.DreamOpen, Reason: "repeated",
		Excerpts: []store.DreamExcerpt{{Session: "s1", Text: "always go test"}}}
	one, two, three := base, base, base
	one.N, one.Kind, one.Scope, one.Title, one.Text = 1, "new", "project", "Use go test", "Run go test, never make test."
	two.N, two.Kind, two.Scope, two.Text = 1, "new", "personal", "Answer in Portuguese."
	three.N, three.Kind, three.Scope, three.Target, three.Line, three.Text = 2, "instruction", "project", "AGENTS.md", "Run `make test` before you push.", "Run `go test ./...` before you push."
	err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{one, three})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SavePersonalDream(cacheDir, []store.DreamProposal{two}); err != nil {
		t.Fatal(err)
	}
	return projDir, repoDir, cacheDir
}

// F-0618 crit. 7, 14
func TestDreamPending_ListsBothQueuesAndMarksThePersonalOne(t *testing.T) {
	projDir, _, _ := dreamCLIProject(t)
	out, err := execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil {
		t.Fatalf("pending: %v\n%s", err, out)
	}
	for _, want := range []string{"#1", "new", "3 sessions", "Run go test, never make test.", "#p1", "personal", "this machine only", "#2", "instruction", "AGENTS.md"} {
		if !strings.Contains(out, want) {
			t.Errorf("pending lacks %q:\n%s", want, out)
		}
	}
	var list []store.DreamProposal
	js, err := execCerne(t, "dream", "pending", "--json", "--dir", projDir)
	if err != nil || json.Unmarshal([]byte(js), &list) != nil || len(list) != 3 || list[2].Scope != "personal" {
		t.Fatalf("pending --json = %v\n%s", err, js)
	}
}

// F-0618 crit. 7, 13, 15
func TestDreamAcceptAndReject_ThroughTheCommand(t *testing.T) {
	projDir, repoDir, _ := dreamCLIProject(t)
	out, err := execCerne(t, "dream", "accept", "1", "--dir", projDir)
	if err != nil || !strings.Contains(out, "#1 accepted") || !strings.Contains(out, "N-") {
		t.Fatalf("accept: %v\n%s", err, out)
	}
	if notes, _ := store.LoadAllNotes(repoDir); len(notes) != 1 || notes[0].Title != "Use go test" {
		t.Fatalf("notes = %+v; want the one the proposal made", notes)
	}
	out, err = execCerne(t, "dream", "accept", "2", "--dir", projDir)
	if err != nil || !strings.Contains(out, "-Run `make test` before you push.") || !strings.Contains(out, "+Run `go test ./...` before you push.") || !strings.Contains(out, "nothing was committed") {
		t.Fatalf("accept instruction: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(projDir, "AGENTS.md")); !strings.Contains(string(b), "go test ./...") {
		t.Fatalf("AGENTS.md = %q", b)
	}
	if _, err := execCerne(t, "dream", "accept", "1", "--dir", projDir); !errors.Is(err, app.ErrDreamDecided) {
		t.Errorf("accept twice: %v, want ErrDreamDecided", err)
	}
	if _, err := execCerne(t, "dream", "accept", "x", "--dir", projDir); err == nil {
		t.Error("accept x: no error")
	}
	out, err = execCerne(t, "dream", "reject", "p1", "--reason", "too personal to share", "--dir", projDir)
	if err != nil || !strings.Contains(out, "#p1 rejected") {
		t.Fatalf("reject: %v\n%s", err, out)
	}
	if out, _ := execCerne(t, "dream", "pending", "--dir", projDir); !strings.Contains(out, "No open dream proposals") {
		t.Errorf("pending after every decision:\n%s", out)
	}
}

// F-0618 crit. 14
func TestDreamAccept_PersonalPrintsTheTextAndTheMemoryFolder(t *testing.T) {
	projDir, repoDir, _ := dreamCLIProject(t)
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	mem := filepath.Join(root, "projects", dreamCLISlug(projDir), "memory")
	if err := os.MkdirAll(mem, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "dream", "accept", "p1", "--dir", projDir)
	if err != nil || !strings.Contains(out, "Answer in Portuguese.") || !strings.Contains(out, mem) || !strings.Contains(out, "no note was created") {
		t.Fatalf("accept personal: %v\n%s", err, out)
	}
	if notes, _ := store.LoadAllNotes(repoDir); len(notes) != 0 {
		t.Fatalf("a personal proposal made notes: %+v", notes)
	}
}

// F-0618 crit. 8
func TestDreamDecisionsAreHuman(t *testing.T) {
	projDir, repoDir, _ := dreamCLIProject(t)
	t.Setenv("CERNE_ACTOR", "agent")
	for _, verb := range []string{"accept", "reject"} {
		if _, err := execCerne(t, "dream", verb, "1", "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
			t.Errorf("%s as an agent: %v, want ErrHumanGate", verb, err)
		}
	}
	if q, _ := store.LoadDreamProposals(repoDir); q[0].Status != store.DreamOpen {
		t.Errorf("status = %s, want open", q[0].Status)
	}
}

// dreamCLISlug is the folder name Claude Code gives the project.
func dreamCLISlug(projDir string) string {
	return regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(project.MainCheckout(projDir), "-")
}

// dreamPassProject is a project with dream.enabled on, the given LLM mode and
// three synthetic Claude Code sessions in which the person says the same thing.
// HOME and CLAUDE_CONFIG_DIR point at temp dirs: no test reads a real ~/.claude.
func dreamPassProject(t *testing.T, mode string) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	t.Setenv("CERNE_ACTOR", "human")
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	cfg, dir, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.LLM = project.LLMConfig{Mode: mode}
	if err := project.SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSetting(projDir, "dream.enabled", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSetting(projDir, "dream.focus", project.ScopeProject, "Only build failures matter."); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "AGENTS.md"), []byte("# Rules\nRun `make test` before you push.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"sess-a", "sess-b", "sess-c"} {
		path := filepath.Join(root, "projects", dreamCLISlug(projDir), id+".jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		line := `{"type":"user","message":{"content":"always run go test, never make test"}}` + "\n"
		if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return projDir, repoDir
}

const dreamGoodAnswer = `[{"kind":"new","scope":"project","title":"Use go test","text":"Run go test, never make test.","reason":"said in 3 sessions",` +
	`"excerpts":[{"session":"sess-a","text":"always run go test, never make test"},{"session":"sess-b","text":"always run go test, never make test"},{"session":"sess-c","text":"always run go test, never make test"}]},` +
	`{"kind":"new","scope":"project","text":"a one-session idea","excerpts":[{"session":"sess-a","text":"always run go test, never make test"}]}]`

// F-0618 crit. 2
func TestDreamRefusedWhenOff(t *testing.T) {
	projDir, _ := dreamPassProject(t, "delegation")
	if err := project.SetSetting(projDir, "dream.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "dream", "--dir", projDir)
	if !errors.Is(err, errDreamOff) || !strings.Contains(err.Error(), "cerne settings set dream.enabled true --scope project") {
		t.Fatalf("err = %v, want errDreamOff naming the command that turns it on\n%s", err, out)
	}
	if _, statErr := os.Stat(filepath.Join(projDir, filepath.FromSlash(dreamPromptRel))); statErr == nil {
		t.Error("the prompt was written while the switch was off")
	}
}

// F-0618 crit. 1, 2, 4, 6
func TestDreamDelegationWritesThePromptAndIngestsTheAnswer(t *testing.T) {
	projDir, repoDir := dreamPassProject(t, "delegation")
	if _, err := execCerne(t, "dream", "--ingest", "--dir", projDir); !errors.Is(err, app.ErrNoDreamPass) {
		t.Fatalf("ingest before a pass: %v, want ErrNoDreamPass", err)
	}
	out, err := execCerne(t, "dream", "--days", "3", "--dir", projDir)
	if err != nil || !strings.Contains(out, dreamPromptRel) || !strings.Contains(out, "3 session(s) read") {
		t.Fatalf("dream: %v\n%s", err, out)
	}
	prompt, err := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(dreamPromptRel)))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sess-a", "sess-b", "sess-c", "always run go test, never make test", "Only build failures matter.", "Run `make test` before you push.", "another machine"} {
		if !strings.Contains(string(prompt), want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if n, _ := store.LoadDreamProposals(repoDir); len(n) != 0 {
		t.Fatalf("the pass queued %d proposals before any answer", len(n))
	}

	answer := filepath.Join(projDir, filepath.FromSlash(dreamAnswerRel))
	if err := os.WriteFile(answer, []byte(dreamGoodAnswer), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = execCerne(t, "dream", "--ingest", "--dir", projDir)
	if err != nil || !strings.Contains(out, "Queued 1 project and 0 personal proposal(s) from 2 received") || !strings.Contains(out, "too-few-sessions: 1") {
		t.Fatalf("ingest: %v\n%s", err, out)
	}
	if out, _ := execCerne(t, "dream", "pending", "--dir", projDir); !strings.Contains(out, "Run go test, never make test.") {
		t.Errorf("pending after ingest:\n%s", out)
	}
	if _, err := execCerne(t, "dream", "--days", "0", "--dir", projDir); err == nil {
		t.Error("--days 0: no error")
	}
}

// F-0618 crit. 2
func TestDreamProviderModeCallsTheLLMAfterTheEstimate(t *testing.T) {
	var calls atomic.Int32
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &req)
		calls.Add(1)
		got = req.Messages[0].Content
		body, _ := json.Marshal(dreamGoodAnswer)
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":`+string(body)+`}]}`)
	}))
	t.Cleanup(srv.Close)
	projDir, _ := dreamPassProject(t, "byo-key")
	t.Setenv("TEST_BYO_KEY", "sk-byo")
	enableByoKey(t, projDir, srv.URL, "TEST_BYO_KEY") // rewrites .cernerc: the settings go back in
	for id, v := range map[string]string{"dream.enabled": "true", "dream.focus": "Only build failures matter."} {
		if err := project.SetSetting(projDir, id, project.ScopeProject, v); err != nil {
			t.Fatal(err)
		}
	}
	old := linksInteractive
	linksInteractive = func(io.Reader) bool { return false }
	t.Cleanup(func() { linksInteractive = old })

	out, err := execCerne(t, "dream", "--dir", projDir)
	if err != nil || !strings.Contains(out, "tokens") || !strings.Contains(out, "Nothing sent: add --yes") || calls.Load() != 0 {
		t.Fatalf("without --yes: %v, %d call(s)\n%s", err, calls.Load(), out)
	}
	out, err = execCerne(t, "dream", "--yes", "--dir", projDir)
	if err != nil || calls.Load() != 1 || !strings.Contains(out, "Queued 1 project and 0 personal proposal(s) from 2 received") {
		t.Fatalf("with --yes: %v, %d call(s)\n%s", err, calls.Load(), out)
	}
	if !strings.Contains(got, "sess-b") || !strings.Contains(got, "Only build failures matter.") {
		t.Errorf("the provider's prompt lacks the digests or the focus:\n%s", got)
	}
}

// F-0618 crit. 10
func TestNextRemindsToDreamOnlyWhenDue(t *testing.T) {
	projDir, _ := dreamPassProject(t, "delegation")
	const hint = "run 'cerne dream'"
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil || !strings.Contains(out, hint) {
		t.Fatalf("next with sessions and no pass yet: %v\n%s", err, out)
	}
	if js, _ := execCerne(t, "next", "--json", "--dir", projDir); strings.Contains(js, hint) {
		t.Error("the reminder leaked into the JSON")
	}

	if _, err := execCerne(t, "dream", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, filepath.FromSlash(dreamAnswerRel)), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "dream", "--ingest", "--dir", projDir); err != nil {
		t.Fatalf("ingest: %v\n%s", err, out)
	}
	if out, _ := execCerne(t, "next", "--dir", projDir); strings.Contains(out, hint) {
		t.Errorf("next right after a pass still reminds:\n%s", out)
	}

	if err := project.SetSetting(projDir, "dream.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSetting(projDir, "dream.interval_days", project.ScopeProject, "1"); err != nil {
		t.Fatal(err)
	}
	if out, _ := execCerne(t, "next", "--dir", projDir); strings.Contains(out, hint) {
		t.Errorf("next with dream off reminds:\n%s", out)
	}
}

// F-0618 crit. 10
func TestDream_APassWithNothingToReadSilencesTheReminder(t *testing.T) {
	projDir, _ := dreamPassProject(t, "delegation")
	root := os.Getenv("CLAUDE_CONFIG_DIR")
	files, _ := filepath.Glob(filepath.Join(root, "projects", dreamCLISlug(projDir), "*.jsonl"))
	for _, f := range files {
		if err := os.WriteFile(f, []byte(`{"type":"assistant","message":{"content":"ok"}}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const hint = "run 'cerne dream'"
	if out, _ := execCerne(t, "next", "--dir", projDir); !strings.Contains(out, hint) {
		t.Fatalf("next with unread sessions does not remind:\n%s", out)
	}
	out, err := execCerne(t, "dream", "--dir", projDir)
	if err != nil || !strings.Contains(out, "Nothing to read") {
		t.Fatalf("dream: %v\n%s", err, out)
	}
	if out, _ := execCerne(t, "next", "--dir", projDir); strings.Contains(out, hint) {
		t.Errorf("next still reminds after a pass that found nothing to read:\n%s", out)
	}
}

// F-0618 crit. 16: the ingestion prints what the pass saw and left out, each
// with its reason, and queues none of it.
func TestDreamIngestPrintsWhatWasLeftOut(t *testing.T) {
	projDir, repoDir := dreamPassProject(t, "delegation")
	if out, err := execCerne(t, "dream", "--days", "3", "--dir", projDir); err != nil {
		t.Fatalf("dream: %v\n%s", err, out)
	}
	answer := strings.TrimSuffix(dreamGoodAnswer, "]") +
		`,{"kind":"left_out","text":"asked once to rename the --port flag","reason":"seen in 1 session (sess-b)"}]`
	if err := os.WriteFile(filepath.Join(projDir, filepath.FromSlash(dreamAnswerRel)), []byte(answer), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "dream", "--ingest", "--dir", projDir)
	if err != nil {
		t.Fatalf("ingest: %v\n%s", err, out)
	}
	for _, want := range []string{"from 2 received", "Left out by the pass (1):", "- asked once to rename the --port flag: seen in 1 session (sess-b)"} {
		if !strings.Contains(out, want) {
			t.Errorf("ingest output lacks %q:\n%s", want, out)
		}
	}
	if q, _ := store.LoadDreamProposals(repoDir); len(q) != 1 {
		t.Fatalf("queue holds %d proposals, want 1 (a left-out item is never queued)", len(q))
	}
}

// F-0723 crit. 6: next says how many proposals wait for a person and asks the
// agent to pass it on. F-0723 crit. 19: not with dream.enabled off.
func TestNextCountsTheOpenDreamProposals(t *testing.T) {
	projDir, repoDir := dreamPassProject(t, "delegation")
	seedAcceptEvent(t, repoDir)
	pend := func() int {
		t.Helper()
		js, err := execCerne(t, "next", "--json", "--dir", projDir)
		if err != nil {
			t.Fatalf("next --json: %v\n%s", err, js)
		}
		var q struct {
			DreamPending int `json:"dream_pending"`
		}
		if err := json.Unmarshal([]byte(js[strings.Index(js, "{"):]), &q); err != nil {
			t.Fatalf("%v\n%s", err, js)
		}
		if q.DreamPending == 0 && strings.Contains(js, "dream_pending") {
			t.Error("dream_pending is in the JSON with nothing open")
		}
		return q.DreamPending
	}
	const head = "DREAM PROPOSALS"
	if out, err := execCerne(t, "next", "--dir", projDir); err != nil || strings.Contains(out, head) || !strings.Contains(out, "Nothing pending") || pend() != 0 {
		t.Fatalf("next with an empty queue: %v\n%s", err, out)
	}

	open := func(n int) store.DreamProposal {
		return store.DreamProposal{N: n, Kind: "new", Scope: "personal", Text: "x", Status: store.DreamOpen}
	}
	decided := open(3)
	decided.Status = store.DreamRejected
	cache := filepath.Dir(repoDir)
	if err := store.SavePersonalDream(cache, []store.DreamProposal{open(1), open(2), decided}); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil || pend() != 2 {
		t.Fatalf("next: %v\n%s", err, out)
	}
	for _, want := range []string{head + " (2)", "tell the person", "Knowledge › Notes", "cerne dream accept|reject <n|pN>", "cerne dream pending"} {
		if !strings.Contains(out, want) {
			t.Errorf("next lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Nothing pending") {
		t.Errorf("next says nothing is pending over an open queue:\n%s", out)
	}

	if err := project.SetSetting(projDir, "dream.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "next", "--dir", projDir); err != nil || strings.Contains(out, head) || pend() != 0 {
		t.Errorf("next with the dream off: %v\n%s", err, out)
	}
	if err := project.SetSetting(projDir, "dream.enabled", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(cache, "dream-personal.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "next", "--dir", projDir); err != nil || strings.Contains(out, head) {
		t.Errorf("next with an unreadable queue: %v\n%s", err, out)
	}
}
