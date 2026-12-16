package harness

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// F-0624 crit. 7
func TestCopilotMCPServers(t *testing.T) {
	proj, cp := t.TempDir(), t.TempDir()
	const sentinel = "SENTINEL-MCP-SECRET"
	writeFile(t, filepath.Join(proj, ".github", "mcp.json"), `{"mcpServers":{"wrapped":{"type":"http","url":"https://x","headers":{"Authorization":"`+sentinel+`"}}}}`)
	writeFile(t, filepath.Join(cp, "mcp-config.json"), `{"direct":{"command":"/nonexistent/bin","env":{"TOKEN":"`+sentinel+`"}}}`)

	inv := Inspect(Options{ProjDir: proj, CopilotHome: cp})
	raw, _ := json.Marshal(inv)
	if strings.Contains(string(raw), sentinel) {
		t.Fatalf("env or header value leaked: %s", raw)
	}
	w, ok := findItem(inv, "mcp", "wrapped")
	if !ok || w.Origin != OriginCopilotProject || w.State != StateConfigured || !strings.Contains(w.Detail, "http") {
		t.Errorf("wrapped server: %+v (found %v)", w, ok)
	}
	copilotOnly(t, w)
	d, ok := findItem(inv, "mcp", "direct")
	if !ok || d.Origin != OriginCopilotUser || !d.OutsideRepo || d.State != StateBroken {
		t.Errorf("direct-map server: %+v (found %v)", d, ok)
	}
	copilotOnly(t, d)
}

// F-0624 crit. 7: a direct server map with a non-server top-level value (a
// version number) still lists its servers; the layer is not unreadable.
func TestCopilotMCPDirectMapSkipsNonServerValues(t *testing.T) {
	proj, cp := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(cp, "mcp-config.json"), `{"version":1,"direct":{"type":"http","url":"https://x"}}`)

	inv := Inspect(Options{ProjDir: proj, CopilotHome: cp})
	if _, ok := findItem(inv, "mcp", "direct"); !ok {
		t.Fatalf("direct server not listed")
	}
	if _, ok := findItem(inv, "mcp", "version"); ok {
		t.Errorf("a non-object value became a server")
	}
	for _, l := range inv.Layers {
		if strings.HasSuffix(l.Path, "mcp-config.json") && !l.Readable {
			t.Errorf("layer marked unreadable: %+v", l)
		}
	}
}
