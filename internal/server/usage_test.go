package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/skills"
)

// uiQueryLog reads the query log beside the clone repoDir.
func uiQueryLog(t *testing.T, repoDir string) []app.QueryRecord {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "querylog.ndjson"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []app.QueryRecord
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var q app.QueryRecord
		if json.Unmarshal([]byte(l), &q) == nil {
			out = append(out, q)
		}
	}
	return out
}

// F-0590 crit. 1: the Search and Ask screens record on the ui channel, as the
// human at the browser; the remote cerne serve records nothing.
func TestSearchAndAskRecordUIQueries(t *testing.T) {
	repoDir, projDir := newBackend(t)
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_ACTOR", "agent") // the process env does not name the person at the browser
	seedFeature(t, repoDir, "F-0001", "Boletos recorrentes", domain.StateImplemented)
	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "Pagamento de boletos mensais no satélite."))
	h := New(repoDir, projDir, "proj-ql")
	var body map[string]any
	if rec := doJSON(t, h, http.MethodGet, "/api/search?q=boletos", "", &body); rec.Code != http.StatusOK {
		t.Fatalf("search: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/ask", `{"query":"zzzz"}`, &body); rec.Code != http.StatusOK {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body.String())
	}
	got := uiQueryLog(t, repoDir)
	if len(got) != 2 {
		t.Fatalf("lines = %+v", got)
	}
	s, a := got[0], got[1]
	if s.Command != "search" || s.Channel != "ui" || s.Actor != "human" || s.Query != "boletos" || s.Results != 1 || strings.Join(s.Top, ",") != "F-0001" {
		t.Fatalf("search line = %+v", s)
	}
	if a.Command != "ask" || a.Channel != "ui" || a.Actor != "human" || a.Query != "zzzz" || a.Results != 0 {
		t.Fatalf("ask line = %+v", a)
	}

	remote := markRemote(func(w http.ResponseWriter, r *http.Request) { handleSearch(w, r, repoDir, "", "proj-ql") })
	rec := httptest.NewRecorder()
	remote(rec, localRequest(http.MethodGet, "/api/search?q=boletos", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("remote search: %d", rec.Code)
	}
	if got := uiQueryLog(t, repoDir); len(got) != 2 {
		t.Fatalf("the remote serve recorded: %+v", got)
	}
}

// F-0590 crit. 3: GET /api/usage?days=N answers the report for N in 1..365,
// 7 by default, and refuses anything else.
func TestUsageEndpoint(t *testing.T) {
	repoDir, projDir := newBackend(t)
	app.RecordQuery(filepath.Dir(repoDir), time.Now(), "search", "mcp", "agent", "deploy", 0, nil)
	h := New(repoDir, projDir, "proj-usage")
	var got app.UsageReport
	if rec := doJSON(t, h, http.MethodGet, "/api/usage", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if got.Days != 7 || got.Queries.Total != 1 || got.Knowledge.Created == nil {
		t.Fatalf("report = %+v", got)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/usage?days=30", "", &got); rec.Code != http.StatusOK || got.Days != 30 {
		t.Fatalf("days=30: %d %+v", rec.Code, got)
	}
	for _, bad := range []string{"0", "366", "abc"} {
		var e map[string]any
		if rec := doJSON(t, h, http.MethodGet, "/api/usage?days="+bad, "", &e); rec.Code != http.StatusBadRequest {
			t.Fatalf("days=%s: status %d", bad, rec.Code)
		}
	}
}

// F-0602 crit. 4, 5: GET /api/usage carries the searches with no read, the
// ones left out for having no session, and the list with the ids returned.
func TestUsageEndpointUnread(t *testing.T) {
	repoDir, projDir := newBackend(t)
	cache, old := filepath.Dir(repoDir), time.Now().Add(-time.Hour)
	app.RecordSessionQuery(cache, old, "sess-1", "search", "mcp", "agent", "deploy", 1, []string{"N-0001"})
	app.RecordQuery(cache, old, "search", "ui", "human", "deploy", 1, []string{"N-0001"})
	var got struct {
		Queries struct {
			Unread        *int `json:"unread"`
			UnreadOutside *int `json:"unread_outside"`
			TopUnread     []struct {
				Query string   `json:"query"`
				Count int      `json:"count"`
				Top   []string `json:"top"`
			} `json:"top_unread"`
		} `json:"queries"`
	}
	if rec := doJSON(t, New(repoDir, projDir, "proj-usage"), http.MethodGet, "/api/usage", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	q := got.Queries
	if q.Unread == nil || *q.Unread != 1 || q.UnreadOutside == nil || *q.UnreadOutside != 1 || len(q.TopUnread) != 1 ||
		q.TopUnread[0].Query != "deploy" || q.TopUnread[0].Count != 1 || strings.Join(q.TopUnread[0].Top, ",") != "N-0001" {
		t.Fatalf("queries = %+v", q)
	}
}

// F-0590 crit. 13: GET /api/usage/recent is the newest twenty, newest first.
func TestUsageRecentEndpoint(t *testing.T) {
	repoDir, projDir := newBackend(t)
	t0 := time.Now().Add(-time.Hour)
	for i := 0; i < 22; i++ {
		app.RecordQuery(filepath.Dir(repoDir), t0.Add(time.Duration(i)*time.Second), "ask", "cli", "agent", "q", i, nil)
	}
	var got []app.QueryRecord
	if rec := doJSON(t, New(repoDir, projDir, "proj-usage"), http.MethodGet, "/api/usage/recent", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if len(got) != 20 || got[0].Results != 21 || got[19].Results != 2 {
		t.Fatalf("recent = %+v", got)
	}
}

// F-0590 crit. 2: the usage routes read this machine's logs; the remote
// cerne serve does not expose them.
func TestUsageRoutesAreLocalOnly(t *testing.T) {
	seen := 0
	for _, rt := range dataRoutes() {
		if rt.pattern == "/usage" || rt.pattern == "/usage/recent" {
			seen++
			if rt.remote {
				t.Fatalf("%s is remote", rt.pattern)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("usage routes = %d, want 2", seen)
	}
}

// F-0590 crit. 13: a query makes no commit, so the HEAD watcher also watches
// the query log and sends its own queries event, never a change that would
// refetch every screen.
func TestWatchEmitsQueriesWhenLogGrows(t *testing.T) {
	repoDir, _, _ := newGitBackendNoClean(t)
	head, err := gitback.HeadSHA(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	app.RecordQuery(filepath.Dir(repoDir), time.Now(), "search", "cli", "agent", "before the watcher", 0, nil)
	hub := newMultiHub(nil)
	sub := hub.subscribe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go watchHeadMulti(ctx, hub, "proj-a", repoDir, 10*time.Millisecond, head)
	time.Sleep(50 * time.Millisecond) // the watcher has its baseline
	select {
	case ev := <-sub:
		t.Fatalf("event before any new query: %+v", ev)
	default:
	}
	app.RecordQuery(filepath.Dir(repoDir), time.Now(), "search", "cli", "agent", "deploy", 0, nil)
	select {
	case ev := <-sub:
		if ev.kind != "queries" || ev.pid != "proj-a" {
			t.Fatalf("event = %+v, want queries for proj-a", ev)
		}
	case <-time.After(broadcastWait):
		t.Fatal("no queries event")
	}
}

// F-0590 crit. 13: the stream writes the queries event with the project id.
func TestMultiHubStreamQueriesEvent(t *testing.T) {
	hub := newMultiHub(nil)
	srv := httptest.NewServer(http.HandlerFunc(hub.handleStream))
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		srv.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		resp.Body.Close()
		srv.Close()
	})
	br := bufio.NewReader(resp.Body)
	if _, err := readSSEData(br); err != nil { // the projects resync
		t.Fatal(err)
	}
	hub.broadcast(liveEvent{kind: "queries", pid: "proj-x"})
	var frame strings.Builder
	for !strings.Contains(frame.String(), "\n\n") {
		l, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("stream: %v (%q)", err, frame.String())
		}
		frame.WriteString(l)
	}
	if frame.String() != "event: queries\ndata: proj-x\n\n" {
		t.Fatalf("frame = %q", frame.String())
	}
}

// F-0591 crit. 6: GET /api/usage carries the call log's block for the period.
func TestUsageReportsCalls(t *testing.T) {
	repoDir, projDir := newBackend(t)
	cache, now := filepath.Dir(repoDir), time.Now()
	for _, c := range []app.CallRecord{
		{TS: now.Add(-40 * 24 * time.Hour), Command: "feature", Actor: "agent", Class: app.CallUnknownCommand, Word: "show"},
		{TS: now, Command: "brief", Actor: "agent", OK: true},
		{TS: now, Command: "feature", Actor: "agent", Class: app.CallUnknownCommand, Word: "show", Suggestion: "cerne show"},
		{TS: now, Command: "feature approve", Actor: "agent", Class: app.CallHumanGate},
		{TS: now, Command: "status", Actor: "human", OK: true},
	} {
		app.RecordCall(cache, c)
	}
	var got app.UsageReport
	if rec := doJSON(t, New(repoDir, projDir, "proj-usage"), http.MethodGet, "/api/usage", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	c := got.Calls
	if c.Total != 4 || c.ByActor != (app.ActorCount{Agent: 3, Human: 1}) || c.AgentErrors != 2 || c.HumanGateHits != 1 ||
		len(c.TopAgentErrors) != 1 || c.TopAgentErrors[0].Word != "show" || c.TopAgentErrors[0].Suggestion != "cerne show" ||
		len(c.HumanGate) != 1 || c.HumanGate[0].Command != "feature approve" || c.LogSince == nil {
		t.Fatalf("calls = %+v", c)
	}
}

// F-0667 crit. 3
func TestUsageEndpointSkills(t *testing.T) {
	repoDir, projDir := newBackend(t)
	cache, now := filepath.Dir(repoDir), time.Now()
	app.RecordSkillListing(cache, now, "s1", []skills.ListedSkill{{Name: "a", Bytes: 30, Scope: "project"}, {Name: "b", Bytes: 5, Scope: "user"}})
	app.RecordSkillCall(cache, now, "s1", "b")
	var got app.UsageReport
	if rec := doJSON(t, New(repoDir, projDir, "proj-skills"), http.MethodGet, "/api/usage", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	s := got.Skills
	if s.Sessions != 1 || s.Unused != 1 || s.UnusedBytes != 30 || len(s.Skills) != 2 || s.Skills[0].Name != "a" || s.Skills[1].Calls != 1 || s.LogSince == nil {
		t.Fatalf("skills = %+v", s)
	}
}

// F-0667 crit. 4
func TestUsageSkillsDemoteFollowsTheCommandTree(t *testing.T) {
	repoDir, projDir := newBackend(t)
	demote := func() bool {
		var got app.UsageReport
		if rec := doJSON(t, New(repoDir, projDir, "proj-demote"), http.MethodGet, "/api/usage", "", &got); rec.Code != http.StatusOK {
			t.Fatalf("status %d", rec.Code)
		}
		return got.Skills.Demote
	}
	noop := func(*cobra.Command, []string) error { return nil }
	skillWith := func(sub string) func() *cobra.Command {
		return func() *cobra.Command {
			root := &cobra.Command{Use: "cerne"}
			sk := &cobra.Command{Use: "skill"}
			sk.AddCommand(&cobra.Command{Use: sub, RunE: noop})
			root.AddCommand(sk)
			return root
		}
	}
	setTree(t, nil)
	if demote() {
		t.Error("nil tree: demote must be false")
	}
	setTree(t, skillWith("sync"))
	if demote() {
		t.Error("tree without skill demote: false expected")
	}
	setTree(t, skillWith("demote <id>"))
	if !demote() {
		t.Error("tree with skill demote: true expected")
	}
}

// F-0664 crit. 2, 3, 4, 5: GET /api/usage carries the session items under
// calls.sessions, with the JSON names the screen reads.
func TestUsageReportsCallSessions(t *testing.T) {
	repoDir, projDir := newBackend(t)
	cache, now := filepath.Dir(repoDir), time.Now()
	at := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	for _, c := range []app.CallRecord{
		{TS: at(50), Command: "next", Actor: "agent", OK: true, Session: "A"},
		{TS: at(49), Command: "feature", Actor: "agent", Class: app.CallUnknownCommand, Word: "show", Session: "A"},
		{TS: at(48), Command: "feature", Actor: "agent", Class: app.CallUnknownCommand, Word: "show", Session: "A"},
		{TS: at(47), Command: "feature approve", Actor: "agent", Class: app.CallHumanGate, Session: "A"},
		{TS: at(46), Command: "feature spec", Actor: "agent", OK: true, Session: "A"},
		{TS: at(40), Command: "status", Actor: "agent", OK: true, Session: "B"},
		{TS: at(30), Command: "status", Actor: "agent", OK: true},
	} {
		app.RecordCall(cache, c)
	}
	var got struct {
		Calls struct {
			Sessions map[string]json.RawMessage `json:"sessions"`
		} `json:"calls"`
	}
	if rec := doJSON(t, New(repoDir, projDir, "proj-usage"), http.MethodGet, "/api/usage", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	s := got.Calls.Sessions
	for k, want := range map[string]string{"no_session": "1", "sessions": "2", "started_right": "1"} {
		if string(s[k]) != want {
			t.Errorf("%s = %s, want %s", k, s[k], want)
		}
	}
	for k, sub := range map[string]string{
		"repeated":      `"cmd":"feature","class":"unknown-command","word":"show","count":2`,
		"after_refusal": `"cmd":"feature approve","class":"human-gate","next":"feature spec","count":1,"last":"`,
		"other_starts":  `{"cmd":"status","count":1}`,
	} {
		var compact bytes.Buffer
		_ = json.Compact(&compact, s[k])
		if !strings.Contains(compact.String(), sub) {
			t.Errorf("%s = %s, want it to carry %s", k, compact.String(), sub)
		}
	}
}

// F-0684 crit. 4
func TestUsageEndpointTools(t *testing.T) {
	repoDir, projDir := newBackend(t)
	cache, now := filepath.Dir(repoDir), time.Now()
	app.RecordToolCalls(cache, now, "s1", []cost.ToolCall{
		{Agent: "main", Tool: "Bash", At: now.Add(-time.Minute)},
		{Agent: "Explore", Tool: "Grep", At: now.Add(-time.Minute), Failed: true},
	})
	var got app.UsageReport
	if rec := doJSON(t, New(repoDir, projDir, "proj-tools"), http.MethodGet, "/api/usage", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	tl := got.Tools
	if len(tl.Agents) != 2 || tl.LogSince == nil || tl.Agents[0].Agent != "Explore" || tl.Agents[0].Failed != 1 || tl.Agents[1].Tools[0].Name != "Bash" {
		t.Fatalf("tools = %+v", tl)
	}
}
