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
