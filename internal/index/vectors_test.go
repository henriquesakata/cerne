package index

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

// unitsFixture is an index with n one-passage notes.
func unitsFixture(t *testing.T, n int) (db, vec string) {
	t.Helper()
	repoDir := seedBackend(t)
	for i := range n {
		saveNoteBody(t, repoDir, fmt.Sprintf("N-01%02d", i), "n", fmt.Sprintf("unit number %d", i))
	}
	db = filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	return db, filepath.Join(filepath.Dir(db), "vectors.db")
}

// fakeClock is the clock WarmVectors measures speed with in these tests: the
// fake embedders advance it by what a batch would cost, so the sizing never
// reads real time and a busy runner cannot change a batch.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

func (c *fakeClock) advance(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

// overhead charges, on clk, a fixed cost per request plus perText per text,
// the way Ollama does on a CPU, and records the size of every batch.
func overhead(clk *fakeClock, fixed, perText time.Duration, sizes *[]int) EmbedFunc {
	return func(ctx context.Context, texts []string) ([][]float32, error) {
		*sizes = append(*sizes, len(texts))
		clk.advance(fixed + perText*time.Duration(len(texts)))
		out := make([][]float32, len(texts))
		for i := range out {
			out[i] = []float32{1, 0}
		}
		return out, nil
	}
}

// F-0538 crit. 1
func TestWarmVectorsOnlyTheFirstBatchMeasures(t *testing.T) {
	db, vec := unitsFixture(t, 30)
	var sizes []int
	clk := &fakeClock{}
	done, missing, err := WarmVectors(context.Background(), db, vec, "m1", overhead(clk, 10*time.Millisecond, 40*time.Millisecond, &sizes), 200*time.Millisecond, clk.now, nil)
	if err != nil || missing != 0 || done < 30 { // seedBackend adds its own passages
		t.Fatalf("done=%d missing=%d err=%v; want every passage in one call", done, missing, err)
	}
	if sizes[0] != 1 {
		t.Fatalf("first batch %d, want 1 to measure", sizes[0])
	}
	for i, n := range sizes[1 : len(sizes)-1] { // the last one holds what is left
		if n < 3 {
			t.Fatalf("batch %d held %d passages (%v): only the first batch may be small", i+1, n, sizes)
		}
	}
}

// F-0538 crit. 2
func TestWarmVectorsBatchesFitTheTarget(t *testing.T) {
	db, vec := unitsFixture(t, 40)
	clk := &fakeClock{}
	var fast []int
	if _, _, err := WarmVectors(context.Background(), db, vec, "fast", overhead(clk, 0, time.Millisecond, &fast), time.Second, clk.now, nil); err != nil {
		t.Fatal(err)
	}
	if m := slices.Max(fast); m != embedBatch {
		t.Fatalf("a fast embedder got batches %v, want them capped at %d", fast, embedBatch)
	}
	var slow []int
	if _, _, err := WarmVectors(context.Background(), db, vec, "slow", overhead(clk, 0, 30*time.Millisecond, &slow), 100*time.Millisecond, clk.now, nil); err != nil {
		t.Fatal(err)
	}
	// 100ms at 30ms a passage fits 3: no batch more, and a sizer stuck at one
	// passage fails too.
	if m := slices.Max(slow); m != 3 {
		t.Fatalf("batches %v at 30ms each against a 100ms target, want them at 3", slow)
	}
}

// F-0538 crit. 2: a machine that slows down mid-pass gets smaller batches at
// once, not after the whole-pass mean catches up (Gauntlet critic, finding 2).
func TestWarmVectorsShrinksAtOnceOnASlowdown(t *testing.T) {
	db, vec := unitsFixture(t, 60)
	var sizes []int
	clk := &fakeClock{}
	calls := 0
	embed := func(ctx context.Context, texts []string) ([][]float32, error) {
		calls++
		per := time.Millisecond
		if calls > 2 {
			per = 25 * time.Millisecond // the load spike, from the third batch
		}
		sizes = append(sizes, len(texts))
		clk.advance(per * time.Duration(len(texts)))
		out := make([][]float32, len(texts))
		for i := range out {
			out[i] = []float32{1, 0}
		}
		return out, nil
	}
	if _, _, err := WarmVectors(context.Background(), db, vec, "m1", embed, 50*time.Millisecond, clk.now, nil); err != nil {
		t.Fatal(err)
	}
	// Batches 1 and 2 run at 1ms (sizes 1, 32), batch 3 at 25ms. The whole-pass
	// mean is then about 13ms (a batch of 3); the last batch's 25ms gives 2.
	if len(sizes) < 4 || sizes[3] != 2 {
		t.Fatalf("batches %v: after the first slow batch the next must fit 50ms at 25ms each (<= 2)", sizes)
	}
}

// F-0538 crit. 3
func TestWarmVectorsReportsEveryBatch(t *testing.T) {
	db, vec := unitsFixture(t, 12)
	var sizes []int
	clk := &fakeClock{}
	type report struct{ done, missing int }
	var got []report
	_, _, err := WarmVectors(context.Background(), db, vec, "m1", overhead(clk, 0, 5*time.Millisecond, &sizes), 20*time.Millisecond, clk.now, func(done, missing int) error {
		got = append(got, report{done, missing})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(sizes) || len(got) < 2 {
		t.Fatalf("%d reports for %d batches", len(got), len(sizes))
	}
	total := got[0].done + got[0].missing
	for i, r := range got {
		if r.done+r.missing != total || (i > 0 && r.done <= got[i-1].done) {
			t.Fatalf("reports %v: done must grow every batch, over the same total", got)
		}
	}
	if last := got[len(got)-1]; last.missing != 0 {
		t.Fatalf("last report %v, want nothing missing", last)
	}
}

// F-0538 crit. 4
func TestWarmVectorsCancelKeepsStoredVectors(t *testing.T) {
	db, vec := unitsFixture(t, 10)
	ctx, cancel := context.WithCancel(context.Background())
	var sizes []int
	clk := &fakeClock{}
	reports := 0
	done, missing, err := WarmVectors(ctx, db, vec, "m1", overhead(clk, 0, time.Millisecond, &sizes), time.Nanosecond, clk.now, func(int, int) error {
		if reports++; reports == 2 {
			cancel() // Ctrl-C after the second batch
		}
		return nil
	})
	if err != nil || done != 2 || missing == 0 {
		t.Fatalf("done=%d missing=%d err=%v; want the 2 stored passages kept", done, missing, err)
	}
	left := missing
	var c counting
	if _, missing, err := WarmVectors(context.Background(), db, vec, "m1", c.fn, time.Second, nil, nil); err != nil || missing != 0 || len(c.texts) != left {
		t.Fatalf("resume: missing=%d err=%v, embedded %d texts; want only the %d left", missing, err, len(c.texts), left)
	}
}

// WarmVectors counts what was stored: a batch of empty vectors is no progress,
// so the caller's progress check can stop instead of looping.
func TestWarmVectorsCountsOnlyStoredVectors(t *testing.T) {
	db, vec := unitsFixture(t, 3)
	empty := func(_ context.Context, texts []string) ([][]float32, error) {
		return make([][]float32, len(texts)), nil
	}
	var dones []int
	stop := fmt.Errorf("stop")
	_, _, err := WarmVectors(context.Background(), db, vec, "m1", empty, time.Second, nil, func(done, _ int) error {
		dones = append(dones, done)
		return stop
	})
	if err != stop || len(dones) != 1 || dones[0] != 0 {
		t.Fatalf("err=%v dones=%v; want the progress error back and 0 stored", err, dones)
	}
}

// sleeper costs perText of real time per text and records every batch:
// EnsureVectors reads the real clock. What the test below asserts holds at any
// speed: the first batch is one by construction, and a slower machine only
// stops the budget earlier.
func sleeper(perText time.Duration, sizes *[]int) EmbedFunc {
	return func(ctx context.Context, texts []string) ([][]float32, error) {
		*sizes = append(*sizes, len(texts))
		time.Sleep(perText * time.Duration(len(texts)))
		out := make([][]float32, len(texts))
		for i := range out {
			out[i] = []float32{1, 0}
		}
		return out, nil
	}
}

// F-0538 crit. 5: the ask's own completion still measures with one passage on
// every call and stops at its budget.
func TestEnsureVectorsStillStartsEachCallWithOne(t *testing.T) {
	db, vec := unitsFixture(t, 20)
	for call := range 2 {
		var sizes []int
		_, missing, err := EnsureVectors(context.Background(), db, vec, "m1", sleeper(40*time.Millisecond, &sizes), 150*time.Millisecond)
		if err != nil || missing == 0 {
			t.Fatalf("call %d: missing=%d err=%v; want the budget to stop it early", call, missing, err)
		}
		if sizes[0] != 1 {
			t.Fatalf("call %d batches %v: the first one must be 1", call, sizes)
		}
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
