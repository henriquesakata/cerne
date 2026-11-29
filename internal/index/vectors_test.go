package index

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// counting is an EmbedFunc that records every text it is sent. The vector is
// [1,0] for a text mentioning "alpha", [0,1] otherwise.
type counting struct {
	mu    sync.Mutex
	texts []string
}

func (c *counting) fn(_ context.Context, texts []string) ([][]float32, error) {
	c.mu.Lock()
	c.texts = append(c.texts, texts...)
	c.mu.Unlock()
	out := make([][]float32, len(texts))
	for i, s := range texts {
		if strings.Contains(s, "alpha") {
			out[i] = []float32{1, 0}
		} else {
			out[i] = []float32{0, 1}
		}
	}
	return out, nil
}

func (c *counting) reset() { c.mu.Lock(); c.texts = nil; c.mu.Unlock() }

func vectorFixture(t *testing.T) (repoDir, db, vec string) {
	t.Helper()
	repoDir = seedBackend(t)
	saveNoteBody(t, repoDir, "N-0060", "A", "alpha particles everywhere")
	saveNoteBody(t, repoDir, "N-0061", "B", "beta rays only")
	db = filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	return repoDir, db, filepath.Join(filepath.Dir(db), "vectors.db")
}

// F-0532 crit. 5
func TestEnsureVectorsRecomputesOnlyWhatChanged(t *testing.T) {
	repoDir, db, vec := vectorFixture(t)
	var c counting
	done, missing, err := EnsureVectors(context.Background(), db, vec, "m1", c.fn, 0)
	if err != nil || missing != 0 || done == 0 {
		t.Fatalf("first: done=%d missing=%d err=%v", done, missing, err)
	}
	all := len(c.texts)
	c.reset()

	saveNoteBody(t, repoDir, "N-0061", "B", "gamma rays now")
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := EnsureVectors(context.Background(), db, vec, "m1", c.fn, 0); err != nil {
		t.Fatal(err)
	}
	if len(c.texts) != 1 || !strings.Contains(c.texts[0], "gamma") {
		t.Fatalf("after one edit the embedder got %d texts: %q", len(c.texts), c.texts)
	}
	c.reset()

	if _, _, err := EnsureVectors(context.Background(), db, vec, "m2", c.fn, 0); err != nil {
		t.Fatal(err)
	}
	if len(c.texts) != all {
		t.Fatalf("new model: embedder got %d texts, want all %d", len(c.texts), all)
	}
	if _, err := os.Stat(vec); err != nil {
		t.Fatal(err)
	}
}

// F-0532 crit. 5: vectors.db is a file beside the index, outside the backend clone.
func TestVectorsSurviveRebuildAndStayOutOfRepo(t *testing.T) {
	repoDir, db, vec := vectorFixture(t)
	var c counting
	if _, _, err := EnsureVectors(context.Background(), db, vec, "m1", c.fn, 0); err != nil {
		t.Fatal(err)
	}
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	c.reset()
	if _, _, err := EnsureVectors(context.Background(), db, vec, "m1", c.fn, 0); err != nil {
		t.Fatal(err)
	}
	if len(c.texts) != 0 {
		t.Fatalf("a plain Rebuild lost the vectors: %d texts re-embedded", len(c.texts))
	}
	if strings.HasPrefix(vec, repoDir) {
		t.Fatalf("vectors.db %s is inside the backend clone %s", vec, repoDir)
	}
}

func TestEnsureVectorsHonorsBudget(t *testing.T) {
	_, db, vec := vectorFixture(t)
	slow := func(ctx context.Context, texts []string) ([][]float32, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	done, missing, err := EnsureVectors(context.Background(), db, vec, "m1", slow, 50*time.Millisecond)
	if err != nil || done != 0 || missing == 0 {
		t.Fatalf("done=%d missing=%d err=%v; a spent budget is progress, not an error", done, missing, err)
	}
}

func TestEnsureVectorsConcurrent(t *testing.T) {
	_, db, vec := vectorFixture(t)
	var c counting
	var fails atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := EnsureVectors(context.Background(), db, vec, "m1", c.fn, 0); err != nil {
				t.Errorf("concurrent EnsureVectors: %v", err)
				fails.Add(1)
			}
		}()
	}
	wg.Wait()
}

func TestNearestOrdersByCosine(t *testing.T) {
	_, db, vec := vectorFixture(t)
	var c counting
	if _, _, err := EnsureVectors(context.Background(), db, vec, "m1", c.fn, 0); err != nil {
		t.Fatal(err)
	}
	hits, err := Nearest(db, vec, "m1", []float32{1, 0}, 2)
	if err != nil || len(hits) != 2 {
		t.Fatalf("hits=%v err=%v", hits, err)
	}
	if hits[0].EntityID != "N-0060" || hits[0].Score <= hits[1].Score {
		t.Fatalf("order = %+v", hits)
	}
	if other, _ := Nearest(db, vec, "other-model", []float32{1, 0}, 2); len(other) != 0 {
		t.Fatalf("vectors of another model leaked: %v", other)
	}
}
