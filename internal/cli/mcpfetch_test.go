package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// TestMCP_ReferenceNewFetch: F-0531 crit. 2 and 8 — reference_new with fetch
// and neither title nor body records what `reference new --fetch` records,
// and answers with the id; fetch with a body is refused and writes nothing;
// without fetch the F-0530 refusals (no title, no body) still stand.
func TestMCP_ReferenceNewFetch(t *testing.T) {
	projDir, origin, repoDir := mcpFixture(t)
	srv, _ := fetchServer(t)
	cs, _, stop := startMCP(t, projDir)

	if text := callTool(t, cs, "reference_new", map[string]any{"url": srv.URL + "/page", "fetch": true}); !strings.Contains(text, "R-0001 registered") {
		t.Fatalf("reference_new fetch = %q, want the created id", text)
	}
	head, clone := gitHead(t, origin), gitHead(t, repoDir)
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"fetch with a body", map[string]any{"url": srv.URL + "/page?again", "fetch": true, "body": "mine"}, "--fetch"},
		{"no fetch, no title", map[string]any{"url": "https://example.org/n", "body": "x"}, "title"},
		{"no fetch, no body", map[string]any{"title": "T", "url": "https://example.org/n"}, "body"},
	} {
		if text, isErr := mcpCall(t, cs, "reference_new", c.args); !isErr || !strings.Contains(text, c.want) {
			t.Errorf("%s: isError=%v text=%q, want a tool error naming %q", c.name, isErr, text, c.want)
		}
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if gitHead(t, origin) != head || gitHead(t, repoDir) != clone {
		t.Fatal("a refused call changed the origin or the clone")
	}
	doc, err := os.ReadFile(filepath.Join(repoDir, "content", "references", "R-0001.md"))
	if err != nil || !strings.Contains(string(doc), "PKCE protects the code grant.") {
		t.Fatalf("R-0001 = %q, %v; want the page text", doc, err)
	}
	if r, err := store.LoadReference(repoDir, "R-0001"); err != nil || r.Title != "Notes on PKCE" {
		t.Fatalf("R-0001 = %+v, %v; want the <title> as title", r, err)
	}
}

// TestMCP_ReferenceNewSchemaOffersFetch: F-0531 crit. 8 — the published schema
// has fetch, and title and body are no longer required.
func TestMCP_ReferenceNewSchemaOffersFetch(t *testing.T) {
	projDir, _, _ := mcpFixture(t)
	cs, _, stop := startMCP(t, projDir)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "reference_new" {
			continue
		}
		raw, _ := json.Marshal(tool.InputSchema)
		var s struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.Properties["fetch"]; !ok {
			t.Errorf("no fetch property: %s", raw)
		}
		if slices.Contains(s.Required, "title") || slices.Contains(s.Required, "body") || !slices.Contains(s.Required, "url") {
			t.Errorf("required = %v, want url only", s.Required)
		}
	}
	_ = stop()
}
