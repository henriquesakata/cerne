package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/project"
)

// leftoverChannel is a room server whose cache still holds rooms/channel/ as
// cerne 0.23.1 wrote it.
func leftoverChannel(t *testing.T, projectID string) (h http.Handler, log, body string) {
	t.Helper()
	h = newRoomServer(t, projectID)
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		t.Fatal(err)
	}
	log = filepath.Join(cacheDir, "rooms", "channel", "messages.jsonl")
	body = `{"seq":1,"type":"message","nick":"Pessoa","body":"leftover-human","time":"` + time.Now().UTC().Format(time.RFC3339Nano) + `","human":true}` + "\n"
	if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return h, log, body
}

// TestRoomSayRefusesCrossOrigin (F-0491 review, security high): a page of
// another origin must not post into a room; the UI's own JSON post still does.
func TestRoomSayRefusesCrossOrigin(t *testing.T) { // F-0769 crit. 12
	h := newRoomServer(t, "proj-say-csrf")
	var open openJSON
	doJSON(t, h, http.MethodPost, "/api/rooms", `{"topic":"t"}`, &open)
	join := joinAs(t, h, "R1", "bob")
	body := `{"session_id":"` + join.SessionID + `","body":"oi"}`
	for _, tc := range []struct {
		name    string
		headers map[string]string
	}{
		{"text/plain from another origin", map[string]string{"Origin": "http://evil.example", "Content-Type": "text/plain;charset=UTF-8"}},
		{"JSON from another origin", map[string]string{"Origin": "http://evil.example", "Content-Type": "application/json"}},
		{"text/plain from this origin", map[string]string{"Origin": "http://127.0.0.1:7717", "Content-Type": "text/plain"}},
	} {
		var refused map[string]string
		if rec := doJSONWith(t, h, http.MethodPost, "/api/rooms/R1/messages", body, tc.headers, &refused); rec.Code != http.StatusForbidden {
			t.Errorf("%s = %d %s, want 403", tc.name, rec.Code, rec.Body.String())
		}
	}
	var ok map[string]any
	if rec := doJSONWith(t, h, http.MethodPost, "/api/rooms/R1/messages", body,
		map[string]string{"Origin": "http://127.0.0.1:7717", "Content-Type": "application/json"}, &ok); rec.Code != http.StatusCreated {
		t.Fatalf("the UI's own post = %d %s, want 201", rec.Code, rec.Body.String())
	}
}

// F-0769 crit. 1, 12: the room list holds the formal rooms only, the leftover
// folder on disk notwithstanding.
func TestRoomListIgnoresLeftoverChannel(t *testing.T) {
	h, _, _ := leftoverChannel(t, "proj-leftover-list")
	doJSON(t, h, http.MethodPost, "/api/rooms", `{"topic":"t"}`, &openJSON{})
	rec := doJSON(t, h, http.MethodGet, "/api/rooms", "", &map[string]any{})
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"R1"`) || strings.Count(body, `"id":`) != 1 || strings.Contains(body, "permanent") || strings.Contains(body, "channel") {
		t.Fatalf("list = %d %s, want R1 alone", rec.Code, body)
	}
}

// F-0769 crit. 3: the channel routes answer like any room that does not exist,
// write nothing, and keep the cross-origin refusal.
func TestChannelRoutesAreAnUnknownRoom(t *testing.T) {
	h, log, seeded := leftoverChannel(t, "proj-leftover-routes")
	for _, c := range []struct {
		method, path, body string
		code               int
	}{
		{http.MethodGet, "/messages", "", http.StatusNotFound},
		{http.MethodGet, "/messages?follow=1&ref=F-0001", "", http.StatusNotFound},
		{http.MethodPost, "/messages", `{"session_id":"sess-a","body":"x"}`, http.StatusNotFound},
		{http.MethodPost, "/messages", `{"body":"x"}`, http.StatusUnauthorized},
		{http.MethodPost, "/messages", `{"body":"x","ref":"F-0001","to":["s-dev"]}`, http.StatusUnauthorized},
		{http.MethodPost, "/join", `{"nick":"x"}`, http.StatusNotFound},
		{http.MethodPost, "/close", `{}`, 0},
	} {
		answer := func(id string) (int, string) {
			rec := doJSON(t, h, c.method, "/api/rooms/"+id+c.path, c.body, &map[string]any{})
			return rec.Code, rec.Body.String()
		}
		code, body := answer("channel")
		wantCode, want := answer("R99")
		if code != wantCode || body != want || c.code != 0 && code != c.code {
			t.Errorf("%s %s = %d %s, want %d as R99 %s", c.method, c.path, code, body, c.code, want)
		}
	}
	req := localRequest(http.MethodPost, "/api/rooms/channel/messages", strings.NewReader(`{"session_id":"sess-a","body":"x"}`))
	req.Header.Set("Origin", "http://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-origin post = %d, want 403", rec.Code)
	}
	if got, err := os.ReadFile(log); err != nil || string(got) != seeded {
		t.Errorf("the leftover log changed (%v): %s", err, got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(log)); len(entries) != 1 {
		t.Errorf("rooms/channel/ = %v, want the seeded log only", entries)
	}
}
