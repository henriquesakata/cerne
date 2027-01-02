package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
)

// askUsageProject is a byo-key project whose provider answers status and body.
func askUsageProject(t *testing.T, status int, body string) (repoDir, projDir string) {
	t.Helper()
	repoDir, projDir = newBackend(t)
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	seedFeature(t, repoDir, "F-0001", "Boletos recorrentes", domain.StateImplemented)
	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "Pagamento de boletos mensais."))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("TEST_ASK_KEY", "sk-x")
	if err := project.SaveConfig(projDir, project.Config{ProjectID: "proj-ask", Backend: "unused",
		LLM: project.LLMConfig{Mode: "byo-key", BaseURL: srv.URL, KeyEnv: "TEST_ASK_KEY"}}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	return repoDir, projDir
}

func uiAnswerLog(t *testing.T, repoDir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "answerlog.ndjson"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(raw)
}

type askUsageBody struct {
	Answered bool `json:"answered"`
	Usage    *struct {
		Model    string `json:"model"`
		Measured bool   `json:"measured"`
		Input    int    `json:"input_tokens"`
		Output   int    `json:"output_tokens"`
	} `json:"usage"`
}

// F-0828 crit. 1, 2: the screen gets the model and tokens with the answer and
// one record holds them; the remote serve answers and records nothing.
func TestAskEndpointSaysAndRecordsTheUsage(t *testing.T) {
	repoDir, projDir := askUsageProject(t, 200, `{"model":"claude-x","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":9,"output_tokens":2}}`)
	var got askUsageBody
	rec := doJSON(t, New(repoDir, projDir, "proj-ask"), http.MethodPost, "/api/ask", `{"query":"boletos"}`, &got)
	if rec.Code != 200 || got.Usage == nil || got.Usage.Model != "claude-x" || !got.Usage.Measured || got.Usage.Input != 9 || got.Usage.Output != 2 {
		t.Fatalf("response %d %s", rec.Code, rec.Body.String())
	}
	log := uiAnswerLog(t, repoDir)
	if strings.Count(log, "\n") != 1 || !strings.Contains(log, `"channel":"ui","model":"claude-x","input_tokens":9,"output_tokens":2,"measured":true`) {
		t.Fatalf("log = %q", log)
	}

	remote := markRemote(func(w http.ResponseWriter, r *http.Request) { handleAsk(w, r, repoDir, projDir, "proj-ask") })
	w := httptest.NewRecorder()
	remote(w, localRequest(http.MethodPost, "/api/ask", strings.NewReader(`{"query":"boletos"}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"claude-x"`) {
		t.Fatalf("remote: %d %s", w.Code, w.Body.String())
	}
	if after := uiAnswerLog(t, repoDir); after != log {
		t.Fatalf("the remote serve recorded: %q", after)
	}
}

// F-0828 crit. 3, 4: no usage travels as not measured; a failing model records
// nothing.
func TestAskEndpointNotMeasuredAndFailure(t *testing.T) {
	repoDir, projDir := askUsageProject(t, 200, `{"content":[{"type":"text","text":"ok"}]}`)
	var got askUsageBody
	rec := doJSON(t, New(repoDir, projDir, "proj-ask"), http.MethodPost, "/api/ask", `{"query":"boletos"}`, &got)
	if got.Usage == nil || got.Usage.Measured || got.Usage.Model == "" {
		t.Fatalf("response %s", rec.Body.String())
	}
	before := uiAnswerLog(t, repoDir)
	repoDir, projDir = askUsageProject(t, 500, "boom") // the same cache folder: both backends sit in the test's temp root
	rec = doJSON(t, New(repoDir, projDir, "proj-ask"), http.MethodPost, "/api/ask", `{"query":"boletos"}`, &map[string]any{})
	if rec.Code != 500 || uiAnswerLog(t, repoDir) != before {
		t.Fatalf("failure: %d %s log %q", rec.Code, rec.Body.String(), uiAnswerLog(t, repoDir))
	}
}

// F-0828 crit. 7, 9, 13: the Ask screen requests ask.model, a failure names
// where it came from, and the config tells the screen which model that is.
func TestAskEndpointUsesAskModel(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	var sent string
	repoDir, projDir := askUsageProject(t, 404, "unknown model")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sent = string(raw)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	if err := project.SaveConfig(projDir, project.Config{ProjectID: "proj-ask", Backend: "unused",
		LLM: project.LLMConfig{Mode: "byo-key", BaseURL: srv.URL, KeyEnv: "TEST_ASK_KEY"}}); err != nil {
		t.Fatal(err)
	}
	h := New(repoDir, projDir, "proj-ask")
	var cfg map[string]any
	doJSON(t, h, http.MethodGet, "/api/config/llm", "", &cfg)
	if _, ok := cfg["ask_model"]; ok {
		t.Errorf("empty ask.model sent: %v", cfg["ask_model"])
	}
	var got map[string]any
	doJSON(t, h, http.MethodPost, "/api/ask", `{"query":"boletos"}`, &got)
	if _, ok := got["ask_model"]; ok {
		t.Errorf("failure without ask.model names one: %v", got)
	}
	if err := project.SetSetting(projDir, "ask.model", project.ScopeProject, "cheap-model"); err != nil {
		t.Fatal(err)
	}
	doJSON(t, h, http.MethodGet, "/api/config/llm", "", &cfg)
	if cfg["ask_model"] != "cheap-model" {
		t.Errorf("config = %v", cfg)
	}
	rec := doJSON(t, h, http.MethodPost, "/api/ask", `{"query":"boletos"}`, &got)
	if rec.Code != 500 || got["ask_model"] != "cheap-model" || !strings.Contains(sent, `"model":"cheap-model"`) {
		t.Errorf("ask = %d %v, sent %s", rec.Code, got, sent)
	}
}
