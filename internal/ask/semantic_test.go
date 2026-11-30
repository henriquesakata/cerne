package ask

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fakeEmbed places text on two concepts: "vector search" (also written
// "busca vetorial") and "memory" (also "memória"). It is the stand-in for a
// multilingual model that puts pt-BR and English close together.
func fakeEmbed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, s := range texts {
		s = strings.ToLower(s)
		v := []float32{0.05, 0.05}
		if strings.Contains(s, "vector search") || strings.Contains(s, "busca vetorial") {
			v[0] = 1
		}
		if strings.Contains(s, "memory") || strings.Contains(s, "memória") || strings.Contains(s, "lembrança") {
			v[1] = 1
		}
		out[i] = v
	}
	return out, nil
}

func semOpts(dbPath string, warn *bytes.Buffer) RetrieveOptions {
	return RetrieveOptions{
		Passages: true, Embed: fakeEmbed, Model: "fake",
		VecPath: filepath.Join(filepath.Dir(dbPath), "vectors.db"),
		Budget:  10 * time.Second, Warn: warn,
	}
}

func topSource(t *testing.T, snips []Snippet) Snippet {
	t.Helper()
	for _, s := range snips {
		if s.Kind != "wiki" {
			return s
		}
	}
	t.Fatalf("no entity source in %+v", snips)
	return Snippet{}
}

// F-0532 crit. 3
func TestSemanticPortugueseQuestionFindsEnglishPassage(t *testing.T) {
	repoDir, dbPath := seedSpecs(t, map[string]string{
		"F-0001": longSpec(1000, 520, "an overview of vector search"),
		"F-0002": longSpec(1000, 100, "boletos and other payments"),
	})
	var warn bytes.Buffer
	snips, err := RetrieveWith(repoDir, dbPath, "como funciona a busca vetorial", false, 10, semOpts(dbPath, &warn))
	if err != nil {
		t.Fatal(err)
	}
	top := topSource(t, snips)
	if top.Source != "F-0001" || len(top.Passages) == 0 || !strings.Contains(top.Passages[0].Text, "vector search") || top.Passages[0].Match != "semantic" {
		t.Fatalf("top = %+v", top)
	}
	if warn.Len() != 0 {
		t.Fatalf("unexpected warning %q", warn.String())
	}
}

// F-0532 crit. 3: a short note found only by similarity arrives whole, and --max-snippet cuts it.
func TestSemanticShortNoteArrivesWhole(t *testing.T) {
	body := "# Notes\n\nAgents keep memory between sessions in a file the next session reads back."
	repoDir, dbPath := seedSpecs(t, map[string]string{"F-0001": body, "F-0002": "# Other\n\nPayments only."})
	snips, err := RetrieveWith(repoDir, dbPath, "lembrança", false, 10, semOpts(dbPath, &bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	top := topSource(t, snips)
	if top.Source != "F-0001" || !strings.Contains(top.Text, "next session reads back") {
		t.Fatalf("top = %+v", top)
	}
	if got := Trim([]Snippet{top}, 0, 20)[0].Text; !strings.HasSuffix(got, "…") || len([]rune(got)) > 21 {
		t.Fatalf("trimmed = %q", got)
	}
}

// F-0532 crit. 6
func TestSemanticMatchOriginsInJSON(t *testing.T) {
	repoDir, dbPath := seedSpecs(t, map[string]string{
		"F-0001": longSpec(1000, 100, "vector search"),
	})
	snips, err := RetrieveWith(repoDir, dbPath, "vector search", false, 10, semOpts(dbPath, &bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, p := range topSource(t, snips).Passages {
		got[p.Match] = true
	}
	if !got["both"] {
		t.Fatalf("matches = %v, want a window found by both orders", got)
	}
	// A window only similarity reaches is "semantic".
	snips, err = RetrieveWith(repoDir, dbPath, "busca vetorial", false, 10, semOpts(dbPath, &bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	if p := topSource(t, snips).Passages; len(p) == 0 || p[0].Match != "semantic" {
		t.Fatalf("passages = %+v", p)
	}
}

// F-0532 crit. 4
func TestSemanticFailureFallsBackToKeywordWithOneLine(t *testing.T) {
	repoDir, dbPath := seed(t)
	want, err := RetrieveWith(repoDir, dbPath, "boletos", false, 10, RetrieveOptions{Passages: true})
	if err != nil {
		t.Fatal(err)
	}
	o := semOpts(dbPath, nil)
	var warn bytes.Buffer
	o.Warn = &warn
	o.Embed = func(context.Context, []string) ([][]float32, error) { return nil, errors.New("connection refused") }
	got, err := RetrieveWith(repoDir, dbPath, "boletos", false, 10, o)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fallback order/content differs:\n got %+v\nwant %+v", got, want)
	}
	line := warn.String()
	if strings.Count(line, "\n") != 1 || !strings.HasPrefix(line, "cerne ask: semantic search unavailable (") || !strings.Contains(line, "connection refused") || !strings.HasSuffix(line, "; keyword only\n") {
		t.Fatalf("warning = %q", line)
	}
}

// F-0532 crit. 4
func TestSemanticOffSaysNothing(t *testing.T) {
	repoDir, dbPath := seed(t)
	var warn bytes.Buffer
	if _, err := RetrieveWith(repoDir, dbPath, "boletos", false, 10, RetrieveOptions{Passages: true, Warn: &warn}); err != nil {
		t.Fatal(err)
	}
	if warn.Len() != 0 {
		t.Fatalf("warning with the search off: %q", warn.String())
	}
}

// F-0533 crit. 7
func TestSemanticBudgetSpentReportsProgress(t *testing.T) {
	repoDir, dbPath := seedSpecs(t, map[string]string{"F-0001": longSpec(1000, 100, "vector search")})
	var warn bytes.Buffer
	o := semOpts(dbPath, &warn)
	o.Budget = 50 * time.Millisecond
	o.Embed = func(ctx context.Context, texts []string) ([][]float32, error) {
		if len(texts) == 1 && texts[0] == "vector search" {
			return fakeEmbed(ctx, texts)
		}
		time.Sleep(40 * time.Millisecond * time.Duration(len(texts))) // a slow machine
		return fakeEmbed(ctx, texts)
	}
	if _, err := RetrieveWith(repoDir, dbPath, "vector search", false, 10, o); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(warn.String(), "cerne ask: semantic: ") || strings.HasPrefix(warn.String(), "cerne ask: semantic: 0 of ") || !strings.HasSuffix(warn.String(), " passages embedded; the rest on the next ask, or all now with cerne ask --warm\n") {
		t.Fatalf("warning = %q", warn.String())
	}
}

// Vigency still orders after the fusion: a superseded source similarity puts
// first never outranks a live one.
func TestSemanticKeepsVigencyAfterFusion(t *testing.T) {
	repoDir, dbPath := seed(t) // F-0001 approved, F-0002 superseded; both on "boletos"
	snips, err := RetrieveWith(repoDir, dbPath, "boletos", true, 10, semOpts(dbPath, &bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, s := range snips {
		if s.Kind == "feature" {
			order = append(order, s.Source+":"+s.State)
		}
	}
	if fmt.Sprint(order) != "[F-0001:approved F-0002:superseded]" {
		t.Fatalf("order = %v", order)
	}
}

// Review round 1: a stalled embedder is bounded by the budget for the question too.
func TestSemanticStalledQueryEmbedFallsBackWithinBudget(t *testing.T) {
	repoDir, dbPath := seed(t)
	var warn bytes.Buffer
	o := semOpts(dbPath, &warn)
	o.Budget = 100 * time.Millisecond
	o.Embed = func(ctx context.Context, _ []string) ([][]float32, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	start := time.Now()
	if _, err := RetrieveWith(repoDir, dbPath, "boletos", false, 10, o); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("took %v with a 100ms budget", time.Since(start))
	}
	if strings.Count(warn.String(), "\n") != 1 || !strings.HasPrefix(warn.String(), "cerne ask: semantic search unavailable (") {
		t.Fatalf("warning = %q", warn.String())
	}
}
