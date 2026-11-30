package ask

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// warmSeed is a backend with one long source (several passages) and the
// options of a warm pass that embeds one passage per batch: a 1 ns target
// sizes every batch to one.
func warmSeed(t *testing.T) (dbPath string, opts RetrieveOptions) {
	t.Helper()
	_, dbPath = seedSpecs(t, map[string]string{"F-0001": longSpec(1500, 700, "vector search")})
	opts = semOpts(dbPath, nil)
	opts.Budget = time.Nanosecond
	return dbPath, opts
}

// countingEmbed wraps fakeEmbed and records every batch it is sent. With a
// clock, each batch advances it by cost per text: a slow machine, measured on
// a fake clock so a busy runner never changes a batch.
type countingEmbed struct {
	mu      sync.Mutex
	batches [][]string
	cost    time.Duration
	clock   *fakeClock
}

func (c *countingEmbed) fn(ctx context.Context, texts []string) ([][]float32, error) {
	c.mu.Lock()
	c.batches = append(c.batches, append([]string(nil), texts...))
	c.mu.Unlock()
	if c.clock != nil {
		c.clock.advance(c.cost * time.Duration(len(texts)))
	}
	return fakeEmbed(ctx, texts)
}

// fakeClock is the clock Warm measures speed with in these tests.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (k *fakeClock) now() time.Time { k.mu.Lock(); defer k.mu.Unlock(); return k.t }

func (k *fakeClock) advance(d time.Duration) { k.mu.Lock(); k.t = k.t.Add(d); k.mu.Unlock() }

// costed sets opts to embed through a countingEmbed that costs cost per text
// on a fake clock, and to measure on that clock.
func costed(opts *RetrieveOptions, cost time.Duration) *countingEmbed {
	k := &fakeClock{}
	c := &countingEmbed{cost: cost, clock: k}
	opts.Embed, opts.Now = c.fn, k.now
	return c
}

func (c *countingEmbed) texts() (n int) {
	for _, b := range c.batches {
		n += len(b)
	}
	return n
}

var finalLineRE = regexp.MustCompile(`^semantic: all (\d+) passages embedded in \S+$`)

// F-0533 crit. 1, 2
// F-0538 crit. 3
func TestWarmEmbedsEveryPassageInRounds(t *testing.T) {
	dbPath, opts := warmSeed(t)
	c := &countingEmbed{}
	opts.Embed = c.fn
	var out bytes.Buffer
	if err := Warm(context.Background(), dbPath, opts, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	m := finalLineRE.FindStringSubmatch(lines[len(lines)-1])
	if m == nil {
		t.Fatalf("last line = %q", lines[len(lines)-1])
	}
	total := 0
	fmt.Sscan(m[1], &total)
	if total < 3 || c.texts() != total {
		t.Fatalf("total %d, embedded %d texts; want every passage once (>= 3)", total, c.texts())
	}
	// One progress line per batch that left passages behind, each further on.
	if len(lines) != total {
		t.Fatalf("%d lines for %d one-passage rounds:\n%s", len(lines), total, out.String())
	}
	for i, l := range lines[:len(lines)-1] {
		if want := fmt.Sprintf("semantic: %d of %d passages embedded", i+1, total); l != want {
			t.Fatalf("line %d = %q, want %q", i, l, want)
		}
	}
}

// F-0533 crit. 3
// F-0538 crit. 2
func TestWarmBatchesFitTheRoundBudget(t *testing.T) {
	dbPath, opts := warmSeed(t)
	c := costed(&opts, 20*time.Millisecond)
	opts.Budget = 100 * time.Millisecond
	if err := Warm(context.Background(), dbPath, opts, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	largest := 0
	for _, b := range c.batches {
		if time.Duration(len(b))*c.cost > opts.Budget {
			t.Fatalf("a batch of %d at %v each overruns the %v round", len(b), c.cost, opts.Budget)
		}
		largest = max(largest, len(b))
	}
	// Batches of one would pass the bound above without sizing anything.
	if largest < 2 {
		t.Fatalf("every batch held one passage (%d batches): the round never sized a batch to its budget", len(c.batches))
	}
}

// F-0538 crit. 1: the speed is measured once per run, not once per round.
// Rounds of 100 ms at 20 ms a passage gave batches 1, 4, 1, 4…; one pass
// measures on the first passage and then sends batches of exactly 5.
func TestWarmMeasuresOnceNotEveryRound(t *testing.T) {
	_, dbPath := seedSpecs(t, map[string]string{"F-0001": longSpec(4000, 700, "vector search")})
	opts := semOpts(dbPath, nil)
	c := costed(&opts, 20*time.Millisecond)
	opts.Budget = 100 * time.Millisecond
	if err := Warm(context.Background(), dbPath, opts, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if len(c.batches) < 4 || len(c.batches[0]) != 1 {
		t.Fatalf("%d batches, the first of %d: want a 1-passage probe and several batches", len(c.batches), len(c.batches[0]))
	}
	for i, b := range c.batches[1 : len(c.batches)-1] { // the last one holds what is left
		if len(b) != 5 {
			t.Fatalf("batch %d held %d passages: 100ms at 20ms a passage is 5", i+1, len(b))
		}
	}
}

// F-0533 crit. 4
// F-0538 crit. 4
func TestWarmInterruptKeepsVectorsAndResumes(t *testing.T) {
	dbPath, opts := warmSeed(t)
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	opts.Embed = func(c context.Context, texts []string) ([][]float32, error) {
		if calls++; calls == 2 {
			cancel() // Ctrl-C while the second batch is in flight
		}
		return fakeEmbed(c, texts)
	}
	var out bytes.Buffer
	err := Warm(ctx, dbPath, opts, &out)
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "2 of ") || !strings.Contains(err.Error(), "cerne ask --warm") {
		t.Fatalf("err = %v, want context.Canceled with the progress and the resume command", err)
	}

	c := &countingEmbed{}
	opts.Embed = c.fn
	if err := Warm(context.Background(), dbPath, opts, &out); err != nil {
		t.Fatal(err)
	}
	total := 0
	fmt.Sscan(finalLineRE.FindStringSubmatch(lastOutLine(out.String()))[1], &total)
	if c.texts() != total-2 {
		t.Fatalf("resume embedded %d texts, want only the %d missing", c.texts(), total-2)
	}

	c = &countingEmbed{}
	opts.Embed = c.fn
	if err := Warm(context.Background(), dbPath, opts, &out); err != nil {
		t.Fatal(err)
	}
	if len(c.batches) != 0 {
		t.Fatalf("a complete cache still called the embedder %d times", len(c.batches))
	}
}

// F-0533 crit. 6
// F-0538 crit. 4
func TestWarmStopsOnEmbedderFailureKeepingVectors(t *testing.T) {
	dbPath, opts := warmSeed(t)
	calls := 0
	opts.Embed = func(c context.Context, texts []string) ([][]float32, error) {
		if calls++; calls == 3 {
			return nil, errors.New("embedding server unavailable:\nstatus 500")
		}
		return fakeEmbed(c, texts)
	}
	err := Warm(context.Background(), dbPath, opts, &bytes.Buffer{})
	if err == nil || strings.Contains(err.Error(), "\n") || !strings.Contains(err.Error(), "status 500") {
		t.Fatalf("err = %q, want the cause on one line", err)
	}

	c := &countingEmbed{}
	opts.Embed = c.fn
	var out bytes.Buffer
	if err := Warm(context.Background(), dbPath, opts, &out); err != nil {
		t.Fatal(err)
	}
	total := 0
	fmt.Sscan(finalLineRE.FindStringSubmatch(lastOutLine(out.String()))[1], &total)
	if c.texts() != total-2 {
		t.Fatalf("after the failure %d texts were embedded, want the %d the two first rounds left", c.texts(), total-2)
	}
}

// F-0533 crit. 6
func TestWarmStopsWhenARoundStoresNothing(t *testing.T) {
	dbPath, opts := warmSeed(t)
	opts.Embed = func(_ context.Context, texts []string) ([][]float32, error) {
		return make([][]float32, len(texts)), nil // empty vectors are never cached
	}
	done := make(chan error, 1)
	go func() { done <- Warm(context.Background(), dbPath, opts, &bytes.Buffer{}) }()
	select {
	case err := <-done:
		if !errors.Is(err, ErrWarmStalled) {
			t.Fatalf("err = %v, want ErrWarmStalled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Warm kept looping with no progress")
	}
}

// F-0538 crit. 4: a pass whose embedder answers an empty vector for some
// passages keeps the others and says why those stay missing (Gauntlet critic,
// finding 4), instead of reporting a stalled batch.
func TestWarmReportsPassagesLeftWithEmptyVectors(t *testing.T) {
	dbPath, opts := warmSeed(t)
	opts.Budget = 100 * time.Millisecond
	var first string
	opts.Embed = func(ctx context.Context, texts []string) ([][]float32, error) {
		out, err := fakeEmbed(ctx, texts)
		for i, s := range texts {
			if first == "" {
				first = s
			}
			if s == first {
				out[i] = nil
			}
		}
		return out, err
	}
	var out bytes.Buffer
	err := Warm(context.Background(), dbPath, opts, &out)
	if err == nil || errors.Is(err, ErrWarmStalled) || !strings.Contains(err.Error(), "empty vector for 1 of ") {
		t.Fatalf("err = %v, want the one passage left with an empty vector named", err)
	}
}

// F-0533 crit. 8: vectors are computed only by ask, never on a write path.
// F-0538 crit. 7
func TestEnsureVectorsIsCalledOnlyFromAsk(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "ui") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		computes := strings.Contains(string(b), "EnsureVectors(") || strings.Contains(string(b), "WarmVectors(")
		if computes && filepath.Dir(rel) != filepath.Join("internal", "ask") && rel != filepath.Join("internal", "index", "vectors.go") {
			t.Errorf("%s calls index.EnsureVectors or WarmVectors; only internal/ask may compute vectors", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func lastOutLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}
