package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// fakeOllama answers /v1/embeddings with one fixed vector per input and
// counts the texts it was sent.
func fakeOllama(t *testing.T) (url string, texts *atomic.Int64) {
	t.Helper()
	texts = &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		texts.Add(int64(len(req.Input)))
		type item struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		resp := struct {
			Data []item `json:"data"`
		}{}
		for i := range req.Input {
			resp.Data = append(resp.Data, item{i, []float32{1, float32(i + 1)}})
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, texts
}

// warmProject is a project with one long spec (several passages), its index
// removed, and the machine's embedding address pointing at a fake Ollama.
// rc is appended to .cernerc (the owner's ask settings).
func warmProject(t *testing.T, rc string) (projDir, indexPath string, texts *atomic.Int64) {
	t.Helper()
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Fonte longa", 1)
	words := make([]string, 1500)
	for i := range words {
		words[i] = fmt.Sprintf("palavra%d", i)
	}
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, strings.Join(words, " ")))
	if _, err := gitback.CommitAndPush(repoDir, "spec"); err != nil {
		t.Fatal(err)
	}
	if rc != "" {
		b, _ := os.ReadFile(projDir + "/.cernerc")
		if err := os.WriteFile(projDir+"/.cernerc", append(b, []byte("\n"+rc)...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	url, texts := fakeOllama(t)
	if err := project.SetSettingValue(projDir, "ask.embed_url", project.ScopeHost, url); err != nil {
		t.Fatal(err)
	}
	indexPath = project.IndexPathForRepo(repoDir)
	if err := os.Remove(indexPath); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return projDir, indexPath, texts
}

// F-0533 crit. 1
func TestAskWarmBuildsTheIndexAndFillsTheCache(t *testing.T) {
	projDir, indexPath, texts := warmProject(t, "[ask]\nsemantic = true\nembed_model = \"bge-m3\"\n")
	stdout, stderr, err := execCerneSplit(t, "ask", "--warm", "--dir", projDir)
	if err != nil {
		t.Fatalf("err = %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	if _, err := os.Stat(indexPath); err != nil {
		t.Fatalf("index not built: %v", err)
	}
	m := regexp.MustCompile(`semantic: all (\d+) passages embedded in \S+\n$`).FindStringSubmatch(stdout)
	if m == nil || m[1] == "0" || m[1] != fmt.Sprint(texts.Load()) {
		t.Fatalf("stdout = %q, fake Ollama got %d texts", stdout, texts.Load())
	}
	// A second run finds the cache complete and sends nothing.
	before := texts.Load()
	if _, _, err := execCerneSplit(t, "ask", "--warm", "--dir", projDir); err != nil || texts.Load() != before {
		t.Fatalf("second run: err = %v, texts %d -> %d", err, before, texts.Load())
	}
}

// F-0533 crit. 5
func TestAskWarmRefusesWithoutTheOwnersSettings(t *testing.T) {
	for _, tc := range []struct{ rc, key string }{
		{"", "ask.semantic"},
		{"[ask]\nsemantic = false\nembed_model = \"bge-m3\"\n", "ask.semantic"},
		{"[ask]\nsemantic = true\n", "ask.embed_model"},
	} {
		projDir, _, texts := warmProject(t, tc.rc)
		out, err := execCerne(t, "ask", "--warm", "--dir", projDir)
		if err == nil || !strings.Contains(err.Error(), tc.key) || !strings.Contains(err.Error(), "project owner") {
			t.Errorf("rc %q: err = %v, want a refusal naming %s and the owner\n%s", tc.rc, err, tc.key, out)
		}
		if n := texts.Load(); n != 0 {
			t.Errorf("rc %q: the refusal sent %d texts to Ollama", tc.rc, n)
		}
	}
}

func TestAskWarmTakesNoQuestion(t *testing.T) {
	dir, _, _ := setupProject(t) // never the project the test runs in
	if _, err := execCerne(t, "ask", "--warm", "parcelas", "--dir", dir); err == nil || !strings.Contains(err.Error(), "--warm takes no question") {
		t.Fatalf("err = %v", err)
	}
	if _, err := execCerne(t, "ask", "--dir", dir); err == nil {
		t.Fatal("ask with neither a question nor --warm ran")
	}
	// The output flags shape an answer --warm never prints: refuse, not ignore.
	for _, f := range []string{"--json", "--history", "--no-preamble", "--max-sources=3", "--max-snippet=80"} {
		if _, err := execCerne(t, "ask", "--warm", f, "--dir", dir); err == nil || !strings.Contains(err.Error(), "warm") {
			t.Errorf("ask --warm %s: err = %v, want a refusal", f, err)
		}
	}
}

// F-0533 crit. 8: the address and the model come only from the owner's
// settings, never from a flag.
// F-0538 crit. 6: nor the batch size or its target.
func TestAskWarmHasNoModelOrAddressFlag(t *testing.T) {
	cmd := newAskCmd()
	if cmd.Flags().Lookup("warm") == nil {
		t.Fatal("no --warm flag")
	}
	for _, name := range []string{"model", "embed-model", "url", "embed-url", "embed-budget", "budget", "batch", "batch-size", "target", "timeout"} {
		if cmd.Flags().Lookup(name) != nil {
			t.Errorf("ask registers --%s", name)
		}
	}
}
