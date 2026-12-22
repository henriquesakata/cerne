package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

// The decoder accepts a [permissions.cerne] header over an inline or dotted
// permissions, which TOML forbids and Codex cannot read: the install leaves
// that file as it is. Under another profile's own header it still writes.
// F-0662 crit. 4
func TestInstallCodexSandboxLeavesClosedPermissions(t *testing.T) {
	for body, written := range map[string]bool{
		"permissions = {}\n": false,
		"permissions = { other = { extends = \":workspace\" } }\n": false,
		"permissions.other.extends = \":workspace\"\n":             false,
		"[permissions.other]\nextends = \":workspace\"\n":          true,
		"[permissions.\"my team\"]\nextends = \":workspace\"\n":    true,
		"[tools]\npermissions = \"x\"\n":                           true,
	} {
		dir, _ := codexProject(t, "x")
		path := filepath.Join(dir, ".codex", "config.toml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		rs := installCodexSandbox(dir, false, false)
		after, _ := os.ReadFile(path)
		if changed := string(after) != body; changed != written {
			t.Errorf("%q: written %v, want %v (%+v)\n%s", body, changed, written, rs, after)
		}
	}
}
