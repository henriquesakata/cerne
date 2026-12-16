package hooks

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func readJSONMap(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return m
}

// TestCopilotPluginManifest (F-0626 crit. 1): the root plugin.json is an
// Agent Plugins 1.0 manifest, closed-schema fields only, its metadata equal to
// the Claude manifest's so the two cannot drift.
func TestCopilotPluginManifest(t *testing.T) { // F-0626 crit. 1
	m := readJSONMap(t, "../../plugin.json")
	claude := readJSONMap(t, "../../.claude-plugin/plugin.json")
	if m["$schema"] != "https://agent-plugins.org/schemas/1.0.0/plugin.schema.json" || m["name"] != "cerne" || m["name"] != claude["name"] {
		t.Fatalf("$schema/name = %v / %v", m["$schema"], m["name"])
	}
	allowed := map[string]bool{"$schema": true, "name": true, "version": true, "description": true, "author": true, "homepage": true, "repository": true, "license": true, "keywords": true}
	for k := range m {
		if !allowed[k] {
			t.Errorf("field %q is outside the Agent Plugins 1.0 closed schema", k)
		}
	}
	for _, k := range []string{"description", "author", "homepage", "repository", "license", "keywords"} {
		if !reflect.DeepEqual(m[k], claude[k]) {
			t.Errorf("%s = %v, want the Claude manifest's %v", k, m[k], claude[k])
		}
	}
}

// TestCopilotPluginSharesTheMarketplace (F-0626 crit. 2): one marketplace
// entry, cerne at ./, named like both manifests, so cerne@cerne resolves the
// same directory in both CLIs.
func TestCopilotPluginSharesTheMarketplace(t *testing.T) { // F-0626 crit. 2
	mk := readJSONMap(t, "../../.claude-plugin/marketplace.json")
	plugins, _ := mk["plugins"].([]any)
	if len(plugins) != 1 {
		t.Fatalf("marketplace lists %d plugins, want 1", len(plugins))
	}
	p := plugins[0].(map[string]any)
	name := readJSONMap(t, "../../plugin.json")["name"]
	if p["name"] != name || p["name"] != readJSONMap(t, "../../.claude-plugin/plugin.json")["name"] || p["source"] != "./" {
		t.Fatalf("marketplace entry %v, want cerne at ./ matching both manifests (%v)", p, name)
	}
}

// TestCopilotPluginMCPEntry (F-0626 crit. 8): the root mcp.json is the bare
// stdio variant — no tools, no cwd.
func TestCopilotPluginMCPEntry(t *testing.T) { // F-0626 crit. 8
	got := readJSONMap(t, "../../mcp.json")
	want := map[string]any{
		"$schema": "https://agent-plugins.org/schemas/1.0.0/mcp.schema.json",
		"mcpServers": map[string]any{"cerne": map[string]any{
			"type": "stdio", "command": "cerne", "args": []any{"mcp"},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mcp.json = %v, want %v", got, want)
	}
}
