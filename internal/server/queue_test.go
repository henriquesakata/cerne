package server

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// setAsideLog queues an entry on a new work and marks it refused; it returns
// the request's code.
func setAsideLog(t *testing.T, repoDir, projDir, text string) string {
	t.Helper()
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(works) == 0 {
		if _, err := app.StartWork(repoDir, projDir, "queued", nil, "", false, nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	code, err := app.EnqueueWorkLog(repoDir, projDir, "W-0001", "", text, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(repoDir), "queue", "*"+code+".json"))
	if len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	data = append(bytes.TrimSuffix(bytes.TrimSpace(data), []byte("}")), []byte(`,"aside":"refused by rule"}`)...)
	if err := os.WriteFile(files[0], data, 0o600); err != nil {
		t.Fatal(err)
	}
	return code
}

// F-0806 crit. 11: the state carries the set aside requests, each with its text
// and reason; retry and discard resolve them, and a discard opens the queue's
// process for what waits.
func TestStateAndSetAsideWrites(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	h := New(repoDir, projDir, "")
	opened := 0
	old := openQueue
	openQueue = func(_, _ string) { opened++ }
	t.Cleanup(func() { openQueue = old })
	var st struct {
		SetAside []app.QueuedRequest `json:"set_aside_writes"`
	}
	if doJSON(t, h, http.MethodGet, "/api/state", "", &st); len(st.SetAside) != 0 {
		t.Fatalf("set aside = %+v", st.SetAside)
	}
	drop, retry := setAsideLog(t, repoDir, projDir, "discard me"), ""
	retry = setAsideLog(t, repoDir, projDir, "write me")
	doJSON(t, h, http.MethodGet, "/api/state", "", &st)
	if len(st.SetAside) != 2 || st.SetAside[0].Text != "discard me" || st.SetAside[0].Aside != "refused by rule" ||
		st.SetAside[0].Kind != "worklog" || st.SetAside[0].Targets[0] != "W-0001" {
		t.Fatalf("set aside = %+v", st.SetAside)
	}
	var res map[string]any
	if rec := doJSON(t, h, http.MethodPost, "/api/queue/"+retry+"/retry", `{}`, &res); rec.Code != http.StatusOK {
		t.Fatalf("retry = %d %v", rec.Code, res)
	}
	if log, err := store.LoadLog(repoDir, "W-0001"); err != nil || len(log) != 1 || log[0].Text != "write me" {
		t.Fatalf("log = %+v, %v", log, err)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/queue/"+drop+"/drop", `{}`, &res); rec.Code != http.StatusOK {
		t.Fatalf("drop = %d %v", rec.Code, res)
	}
	st.SetAside = nil
	if doJSON(t, h, http.MethodGet, "/api/state", "", &st); len(st.SetAside) != 0 || opened != 0 {
		t.Fatalf("left = %+v, opened = %d", st.SetAside, opened)
	}
	// with something still waiting, a discard opens the process
	other := setAsideLog(t, repoDir, projDir, "gone")
	if _, err := app.EnqueueWorkLog(repoDir, projDir, "W-0001", "", "waits", time.Now()); err != nil {
		t.Fatal(err)
	}
	if doJSON(t, h, http.MethodPost, "/api/queue/"+other+"/drop", `{}`, &res); opened != 1 {
		t.Fatalf("opened = %d", opened)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/queue/q-none/drop", `{}`, &res); rec.Code == http.StatusOK {
		t.Fatalf("drop of an unknown code = %v", res)
	}
}

// F-0806 crit. 11: the remote cerne serve has neither route.
func TestQueueRoutesAreLocal(t *testing.T) {
	for _, rt := range dataRoutes() {
		if rt.pattern == "/queue/{code}/retry" || rt.pattern == "/queue/{code}/drop" {
			if rt.remote {
				t.Errorf("%s is remote", rt.pattern)
			}
		}
	}
}

// F-0806 crit. 11: the screen is told that a discarded write was already in the
// backend.
func TestDropOfAWrittenEntryAnswersSo(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	h := New(repoDir, projDir, "")
	old := openQueue
	openQueue = func(_, _ string) {}
	t.Cleanup(func() { openQueue = old })
	code := setAsideLog(t, repoDir, projDir, "landed")
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(repoDir), "queue", "*.json"))
	body, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := app.RetryQueued(repoDir, code); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(files[0], body, 0o600); err != nil {
		t.Fatal(err)
	}
	var res map[string]bool
	if rec := doJSON(t, h, http.MethodPost, "/api/queue/"+code+"/drop", `{}`, &res); rec.Code != http.StatusOK || !res["already_written"] {
		t.Fatalf("drop = %d %v", rec.Code, res)
	}
}
