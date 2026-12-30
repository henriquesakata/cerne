package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/telemetry"
)

// ErrEmbedModelMissing: the embeddings endpoint does not have the model (the
// person has not pulled it).
var ErrEmbedModelMissing = errors.New("embedding model not found on the server")

// ErrEmbedUnavailable: the embeddings endpoint did not answer.
var ErrEmbedUnavailable = errors.New("embedding server unavailable")

// Embedder turns texts into vectors, one per text, in order.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Model() string
}

type ollamaEmbedder struct {
	baseURL, model string
	client         *http.Client
}

// NewOllamaEmbedder talks to Ollama's OpenAI-compatible /v1/embeddings at
// baseURL (the URL rule of chatURL), keyless like a local chat endpoint.
func NewOllamaEmbedder(baseURL, model string, timeout time.Duration) Embedder {
	return &ollamaEmbedder{baseURL: baseURL, model: model, client: &http.Client{Timeout: timeout}}
}

func (e *ollamaEmbedder) Model() string { return e.model }

// embeddingsURL mirrors chatURL: a versioned base gets /embeddings, any other /v1/embeddings.
func embeddingsURL(base string) string {
	base = strings.TrimRight(base, "/")
	if versionedBaseRE.MatchString(base) {
		return base + "/embeddings"
	}
	return base + "/v1/embeddings"
}

func (e *ollamaEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	defer telemetry.Network()()
	body, err := json.Marshal(map[string]any{"model": e.model, "input": texts})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, embeddingsURL(e.baseURL), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrEmbedUnavailable, err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrEmbedUnavailable, err)
	}
	if resp.StatusCode == http.StatusNotFound || bytes.Contains(respBody, []byte("not found")) {
		return nil, fmt.Errorf("%w: %s", ErrEmbedModelMissing, truncate(respBody, maxErrBodyBytes))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: status %d: %s", ErrEmbedUnavailable, resp.StatusCode, truncate(respBody, maxErrBodyBytes))
	}
	var parsed struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil || len(parsed.Data) != len(texts) {
		return nil, fmt.Errorf("%w: unreadable response: %s", ErrEmbedUnavailable, truncate(respBody, maxErrBodyBytes))
	}
	out := make([][]float32, len(texts))
	for _, d := range parsed.Data {
		if d.Index < 0 || d.Index >= len(out) {
			return nil, fmt.Errorf("%w: bad index in response", ErrEmbedUnavailable)
		}
		if len(d.Embedding) == 0 || out[d.Index] != nil {
			return nil, fmt.Errorf("%w: empty or duplicated embedding in response", ErrEmbedUnavailable)
		}
		out[d.Index] = d.Embedding
	}
	return out, nil
}
