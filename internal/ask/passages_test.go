package ask

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// longSpec is a spec of n filler words with sentence placed at word `at`.
func longSpec(n, at int, sentence string) string {
	w := make([]string, n)
	for i := range w {
		w[i] = fmt.Sprintf("filler%d", i)
	}
	w[at] = sentence
	return "# Long source\n\n" + strings.Join(w, " ") + "\n"
}

// seedSpecs builds a backend with one approved feature per id->spec.
func seedSpecs(t *testing.T, specs map[string]string) (repoDir, dbPath string) {
	t.Helper()
	repoDir = t.TempDir()
	if err := store.InitLayout(repoDir, store.Project{Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(0, 0).UTC()
	for id, spec := range specs {
		if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: id, State: domain.StateApproved, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(repoDir, "content", "features", id, "spec.md")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(spec), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dbPath = filepath.Join(t.TempDir(), "index.db")
	if err := index.Rebuild(repoDir, dbPath, time.Time{}); err != nil {
		t.Fatal(err)
	}
	return repoDir, dbPath
}

func entitySnippet(t *testing.T, snips []Snippet, id string) Snippet {
	t.Helper()
	for _, s := range snips {
		if s.Source == id {
			return s
		}
	}
	t.Fatalf("no snippet for %s in %+v", id, snips)
	return Snippet{}
}

// F-0532 crit. 2
func TestRetrieveWithDeliversWholePassage(t *testing.T) {
	repoDir, dbPath := seedSpecs(t, map[string]string{"F-0001": longSpec(1000, 520, "zanzibar")})
	snips, err := RetrieveWith(repoDir, dbPath, "zanzibar", false, 10, RetrieveOptions{Passages: true})
	if err != nil {
		t.Fatal(err)
	}
	s := entitySnippet(t, snips, "F-0001")
	if n := len(strings.Fields(s.Text)); n < 250 {
		t.Fatalf("delivered %d words, want a whole window", n)
	}
	if !strings.Contains(s.Text, "zanzibar") {
		t.Fatal("the window must contain the answer")
	}
	// Windows 250 and 500 hold word 520; both are delivered, at most 3.
	if len(s.Passages) < 2 || len(s.Passages) > 3 {
		t.Fatalf("passages = %d, want 2..3", len(s.Passages))
	}
}

// F-0532 crit. 2
func TestRetrieveWithAtMostThreePassagesPerEntity(t *testing.T) {
	body := strings.Repeat("zanzibar ", 3000) // every window matches
	repoDir, dbPath := seedSpecs(t, map[string]string{"F-0001": "# x\n\n" + body})
	snips, err := RetrieveWith(repoDir, dbPath, "zanzibar", false, 10, RetrieveOptions{Passages: true})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(entitySnippet(t, snips, "F-0001").Passages); n != 3 {
		t.Fatalf("passages = %d, want 3", n)
	}
}

// F-0532 crit. 2: --max-snippet cuts each passage, --max-sources counts entities.
func TestTrimCutsEachPassage(t *testing.T) {
	in := []Snippet{
		{Source: "F-0001", Text: "abcdefghij\n[…]\nklmnopqrst", Passages: []Passage{{Text: "abcdefghij"}, {Text: "klmnopqrst"}}},
		{Source: "F-0002", Text: "x"},
	}
	got := Trim(in, 1, 4)
	if len(got) != 1 {
		t.Fatalf("kept %d sources, want 1", len(got))
	}
	if got[0].Passages[0].Text != "abcd…" || got[0].Passages[1].Text != "klmn…" {
		t.Fatalf("passages = %+v", got[0].Passages)
	}
	if got[0].Text != "abcd…\n[…]\nklmn…" {
		t.Fatalf("text = %q", got[0].Text)
	}
	if in[0].Passages[0].Text != "abcdefghij" {
		t.Fatal("Trim mutated its input")
	}
}

// F-0532 crit. 6 (keyword half)
func TestRetrieveWithJSONCarriesPassage(t *testing.T) {
	repoDir, dbPath := seedSpecs(t, map[string]string{"F-0001": longSpec(1000, 700, "zanzibar")})
	snips, err := RetrieveWith(repoDir, dbPath, "zanzibar", false, 10, RetrieveOptions{Passages: true})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(entitySnippet(t, snips, "F-0001"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Passages []struct {
			Text  string `json:"text"`
			Pos   int    `json:"pos"`
			Match string `json:"match"`
		} `json:"passages"`
	}
	if err := json.Unmarshal(b, &got); err != nil || len(got.Passages) == 0 {
		t.Fatalf("json = %s (%v)", b, err)
	}
	p := got.Passages[0]
	if p.Match != "keyword" || p.Pos%250 != 0 || p.Pos < 500 || !strings.Contains(p.Text, "zanzibar") {
		t.Fatalf("passage = %+v", p)
	}
}

func TestRetrievePlainKeepsTheShortSnippet(t *testing.T) {
	repoDir, dbPath := seedSpecs(t, map[string]string{"F-0001": longSpec(1000, 520, "zanzibar")})
	snips, err := Retrieve(repoDir, dbPath, "zanzibar", false, 10)
	if err != nil {
		t.Fatal(err)
	}
	s := entitySnippet(t, snips, "F-0001")
	if len(s.Passages) != 0 || len(strings.Fields(s.Text)) > 20 {
		t.Fatalf("plain Retrieve changed: %+v", s)
	}
}
