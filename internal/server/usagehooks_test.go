package server

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

// F-0668 crit. 2, 3: GET /api/usage carries the hook log's block for the
// period: per hook, per session, and the start block's parts.
func TestUsageReportsHooks(t *testing.T) {
	repoDir, projDir := newBackend(t)
	cache, now := filepath.Dir(repoDir), time.Now()
	for _, r := range []app.HookRecord{
		{TS: now.Add(-40 * 24 * time.Hour), Session: "old", Hook: app.HookSessionStart, Event: "SessionStart", Bytes: 999},
		{TS: now, Session: "s1", Hook: app.HookSessionStart, Event: "SessionStart", Bytes: 100, Parts: &app.HookParts{Rules: 80, Work: 20}},
		{TS: now, Session: "s2", Hook: app.HookSessionStart, Event: "SessionStart", Bytes: 300, Parts: &app.HookParts{Rules: 300}},
		{TS: now, Session: "s1", Hook: app.HookToolNotes, Event: "PreToolUse", Bytes: 10, Notes: []string{"N-0001"}},
		{TS: now, Hook: app.HookToolNotes, Event: "PreToolUse", Bytes: 30},
	} {
		app.RecordHook(cache, r)
	}
	var got app.UsageReport
	rec := doJSON(t, New(repoDir, projDir, "proj-usage"), http.MethodGet, "/api/usage", "", &got)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	h := got.Hooks
	if h.Sessions != 2 || h.Median != 205 || h.Max != 300 || h.Total != 440 || h.NoSession != 1 || h.LogSince == nil ||
		len(h.Hooks) != 2 || h.Hooks[0] != (app.HookStat{Name: app.HookSessionStart, Sessions: 2, Median: 200, Max: 300, Total: 400}) ||
		h.Hooks[1] != (app.HookStat{Name: app.HookToolNotes, Sessions: 1, Median: 10, Max: 10, Total: 40, NoSession: 1}) ||
		len(h.Parts) != 2 || h.Parts[0].Name != "rules" || h.Parts[0].Total != 380 || h.Parts[1].Name != "work" {
		t.Fatalf("hooks = %+v", h)
	}
	for _, key := range []string{`"hooks"`, `"parts"`, `"no_session"`, `"log_since"`} {
		if !strings.Contains(rec.Body.String(), key) {
			t.Fatalf("body lacks %s: %s", key, rec.Body.String())
		}
	}
}
