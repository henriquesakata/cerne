package index

import (
	"context"
	"fmt"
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

// sleepy is an embedder that costs perText per text, the way a slow machine does.
func sleepy(perText time.Duration, maxBatch *int) EmbedFunc {
	return func(ctx context.Context, texts []string) ([][]float32, error) {
		*maxBatch = max(*maxBatch, len(texts))
		select {
		case <-time.After(perText * time.Duration(len(texts))):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		out := make([][]float32, len(texts))
		for i := range out {
			out[i] = []float32{1, 0}
		}
		return out, nil
	}
}

// Review round 3: on slow hardware every call still stores a unit, and repeated
// calls finish the job; no call sends more than 32 texts.
func TestEnsureVectorsProgressesWithASmallBudget(t *testing.T) {
	repoDir := seedBackend(t)
	for i := range 20 {
		saveNoteBody(t, repoDir, fmt.Sprintf("N-01%02d", i), "n", fmt.Sprintf("unit number %d", i))
	}
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	vec := filepath.Join(filepath.Dir(db), "vectors.db")
	var maxBatch int
	embed := sleepy(40*time.Millisecond, &maxBatch)
	done, missing, err := EnsureVectors(context.Background(), db, vec, "m1", embed, 150*time.Millisecond)
	if err != nil || done == 0 || missing == 0 {
		t.Fatalf("first call: done=%d missing=%d err=%v; want progress, not the end", done, missing, err)
	}
	for range 40 {
		if missing == 0 {
			break
		}
		if _, missing, err = EnsureVectors(context.Background(), db, vec, "m1", embed, 150*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if missing != 0 {
		t.Fatalf("still missing %d after repeated calls", missing)
	}
	if maxBatch > 32 {
		t.Fatalf("a call sent %d texts", maxBatch)
	}
}

// Review round 3: the budget decides whether to start a batch; it never
// cancels one already sent.
func TestEnsureVectorsBudgetDoesNotCancelInFlightBatch(t *testing.T) {
	_, db, vec := vectorFixture(t)
	var maxBatch int
	done, _, err := EnsureVectors(context.Background(), db, vec, "m1", sleepy(200*time.Millisecond, &maxBatch), 50*time.Millisecond)
	if err != nil || done == 0 {
		t.Fatalf("done=%d err=%v; the in-flight batch must be stored", done, err)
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
