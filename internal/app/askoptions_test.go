package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func askProject(t *testing.T, cernerc string) string {
	t.Helper()
	projDir := t.TempDir()
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte("project_id = \"p\"\nbackend = \"b\"\n"+cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	return projDir
}

// F-0532 crit. 7: with the setting absent or off, no embedder is built.
func TestAskRetrieveOptionsOffBuildsNoEmbedder(t *testing.T) {
	for _, rc := range []string{"", "[ask]\nsemantic = false\nembed_model = \"bge-m3\"\n"} {
		o := AskRetrieveOptions(askProject(t, rc), "p", &bytes.Buffer{})
		if !o.Passages || o.Embed != nil {
			t.Fatalf("rc %q: passages=%v embed set=%v", rc, o.Passages, o.Embed != nil)
		}
	}
}

func TestAskRetrieveOptionsOnBuildsEmbedder(t *testing.T) {
	o := AskRetrieveOptions(askProject(t, "[ask]\nsemantic = true\nembed_model = \"bge-m3\"\n"), "p", &bytes.Buffer{})
	if o.Embed == nil || o.Model != "bge-m3" || filepath.Base(o.VecPath) != "vectors.db" || o.Budget == 0 {
		t.Fatalf("options = %+v", o)
	}
}

// F-0533 crit. 8: --warm runs rounds of the plain ask's budget, which stays 20 s.
// F-0538 crit. 5: the plain ask keeps its 20 s; --warm uses it as the batch target.
func TestAskRetrieveOptionsBudgetStaysTwentySeconds(t *testing.T) {
	o := AskRetrieveOptions(askProject(t, "[ask]\nsemantic = true\nembed_model = \"bge-m3\"\n"), "p", &bytes.Buffer{})
	if o.Budget != 20*time.Second {
		t.Fatalf("budget = %v, want 20s", o.Budget)
	}
}

// F-0532 crit. 4: on with no model, the embedder fails with the cause the
// fallback line names.
func TestAskRetrieveOptionsOnWithoutModelFails(t *testing.T) {
	o := AskRetrieveOptions(askProject(t, "[ask]\nsemantic = true\n"), "p", &bytes.Buffer{})
	if o.Embed == nil {
		t.Fatal("want an embedder that reports the missing model")
	}
	if _, err := o.Embed(context.Background(), []string{"x"}); err == nil || !strings.Contains(err.Error(), "ask.embed_model is not set") {
		t.Fatalf("err = %v", err)
	}
}
