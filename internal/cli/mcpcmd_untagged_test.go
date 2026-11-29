package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMCP_UntaggedWriteSaysSo: F-0536 crit. 2 — a note_new or reference_new with
// no facet and no component records the entity and its response says it is
// untagged, naming the facets and the tags tool; a tagged write says nothing of
// the kind. The CLI prints the same line.
func TestMCP_UntaggedWriteSaysSo(t *testing.T) {
	projDir, _, _ := mcpFixture(t)
	cs, _, stop := startMCP(t, projDir)
	const hint = "has no tag: next time pass a facet (infra, code, data, process, auth) or a component from cerne tags (MCP: the tags tool)"
	note := callTool(t, cs, "note_new", map[string]any{"title": "Sem etiqueta alguma", "body": "x"})
	ref := callTool(t, cs, "reference_new", map[string]any{"title": "Fonte sem etiqueta", "url": "https://example.org/untagged", "body": "x"})
	tagged := callTool(t, cs, "note_new", map[string]any{"title": "Com faceta", "body": "x", "facets": []any{"code"}})
	taggedRef := callTool(t, cs, "reference_new", map[string]any{"title": "Fonte com componente", "url": "https://example.org/tagged", "body": "x", "components": []any{"mcp"}})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if !strings.Contains(note, "N-0002 created") || !strings.Contains(note, "  N-0002 "+hint) {
		t.Errorf("untagged note_new = %q, want it recorded and the warning", note)
	}
	if !strings.Contains(ref, "R-0001 registered") || !strings.Contains(ref, "  R-0001 "+hint) {
		t.Errorf("untagged reference_new = %q, want it recorded and the warning", ref)
	}
	for _, out := range []string{tagged, taggedRef} {
		if strings.Contains(out, "has no tag") {
			t.Errorf("a tagged write warned: %q", out)
		}
	}
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cli, err := execCerne(t, "note", "new", "Pelo terminal", "--file", body, "--dir", projDir)
	if err != nil || !strings.Contains(cli, "  N-0004 "+hint) {
		t.Errorf("untagged note new = %q (%v), want the same line", cli, err)
	}
}
