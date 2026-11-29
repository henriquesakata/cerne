package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func fakeOllama(t *testing.T, path *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*path = r.URL.Path
		var req struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Model == "missing" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"model \"missing\" not found, try pulling it first"}}`))
			return
		}
		type item struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		var data []item
		for i, in := range req.Input {
			data = append(data, item{Index: i, Embedding: []float32{float32(len(in)), 1}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestOllamaEmbedderBatchKeepsOrder(t *testing.T) {
	var path string
	srv := fakeOllama(t, &path)
	e := NewOllamaEmbedder(srv.URL, "bge-m3", 5*time.Second)
	got, err := e.Embed(context.Background(), []string{"a", "bbb", "cc"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0][0] != 1 || got[1][0] != 3 || got[2][0] != 2 {
		t.Fatalf("vectors = %v", got)
	}
	if path != "/v1/embeddings" || e.Model() != "bge-m3" {
		t.Fatalf("path %q model %q", path, e.Model())
	}
}

func TestOllamaEmbedderVersionedBase(t *testing.T) {
	var path string
	srv := fakeOllama(t, &path)
	if _, err := NewOllamaEmbedder(srv.URL+"/v1/", "m", time.Second).Embed(context.Background(), []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if path != "/v1/embeddings" {
		t.Fatalf("path = %q, want /v1/embeddings", path)
	}
}

func TestOllamaEmbedderModelMissing(t *testing.T) {
	var path string
	srv := fakeOllama(t, &path)
	_, err := NewOllamaEmbedder(srv.URL, "missing", time.Second).Embed(context.Background(), []string{"a"})
	if !errors.Is(err, ErrEmbedModelMissing) {
		t.Fatalf("err = %v, want ErrEmbedModelMissing", err)
	}
}

func TestOllamaEmbedderRejectsDuplicateIndex(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[1,2]},{"index":0,"embedding":[3,4]}]}`))
	}))
	defer srv.Close()
	_, err := NewOllamaEmbedder(srv.URL, "m", time.Second).Embed(context.Background(), []string{"a", "b"})
	if !errors.Is(err, ErrEmbedUnavailable) {
		t.Fatalf("err = %v, want ErrEmbedUnavailable", err)
	}
}

func TestOllamaEmbedderUnavailable(t *testing.T) {
	var path string
	srv := fakeOllama(t, &path)
	srv.Close()
	_, err := NewOllamaEmbedder(srv.URL, "m", time.Second).Embed(context.Background(), []string{"a"})
	if !errors.Is(err, ErrEmbedUnavailable) {
		t.Fatalf("err = %v, want ErrEmbedUnavailable", err)
	}
}
