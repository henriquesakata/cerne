package harness

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// F-0624 crit. 6
func TestCopilotHookItems(t *testing.T) {
	proj, cp := t.TempDir(), t.TempDir()
	const sentinel = "SENTINEL-HOOK-ENV"
	// PascalCase and camelCase events, as written; bash, command and
	// powershell entries; env, matcher and timeoutSec carry the sentinel.
	writeFile(t, filepath.Join(proj, ".github", "hooks", "cerne.json"), `{"version":1,"hooks":{
	  "SessionStart":[{"type":"command","bash":"cerne hook session-start","env":{"K":"`+sentinel+`"},"matcher":"`+sentinel+`","timeoutSec":99}],
	  "preToolUse":[{"command":"cerne hook pre-tool || true","env":{"K":"`+sentinel+`"}}],
	  "agentStop":[{"powershell":"cerne hook stop"}],
	  "userPromptSubmitted":[{"bash":"/nonexistent/dir/gone.sh"}]
	}}`)
	writeFile(t, filepath.Join(cp, "hooks", "mine.json"), `{"hooks":{"sessionEnd":[{"bash":"cerne hook end"}]}}`)
	writeFile(t, filepath.Join(proj, ".github", "hooks", "bad.json"), `{nope`)

	inv := Inspect(Options{ProjDir: proj, CopilotHome: cp})
	raw, _ := json.Marshal(inv)
	if strings.Contains(string(raw), sentinel) {
		t.Fatalf("hook env, matcher or timeout leaked: %s", raw)
	}
	type key struct{ name, event, origin string }
	got := map[key]Item{}
	for _, c := range inv.Classes {
		if c.Name != "hooks" {
			continue
		}
		for _, it := range c.Items {
			if it.Origin == OriginCopilotProject || it.Origin == OriginCopilotUser {
				got[key{it.Name, it.Path, it.Origin}] = it
				copilotOnly(t, it)
			}
		}
	}
	for _, k := range []key{
		{"cerne", "SessionStart", OriginCopilotProject},
		{"cerne", "preToolUse", OriginCopilotProject},
		{"cerne", "agentStop", OriginCopilotProject},
		{"cerne", "sessionEnd", OriginCopilotUser},
	} {
		it, ok := got[k]
		if !ok || it.State != StateConfigured {
			t.Errorf("hook %v: %+v (found %v)", k, it, ok)
		}
	}
	if it, ok := got[key{"gone.sh", "userPromptSubmitted", OriginCopilotProject}]; !ok || it.State != StateBroken {
		t.Errorf("unresolvable hook binary not broken: %+v (found %v)", it, ok)
	}
	// A malformed file is a broken config line, never an error or a hook.
	var bad Item
	for _, it := range configClass(inv) {
		if it.Name == "bad.json" {
			bad = it
		}
	}
	if bad.State != StateBroken || bad.Detail == "" {
		t.Errorf("malformed hook file: %+v", bad)
	}
}
