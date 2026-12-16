package harness

import (
	"path/filepath"
	"strings"
	"testing"
)

func trustItem(inv Inventory) (Item, bool) {
	for _, c := range inv.Classes {
		if c.Name != "providers" {
			continue
		}
		for _, it := range c.Items {
			if it.Name == "copilot folder trust" {
				return it, true
			}
		}
	}
	return Item{}, false
}

// F-0638 crit. 5
func TestCopilotFolderTrustItem(t *testing.T) {
	t.Setenv("COPILOT_ALLOW_ALL", "")
	cases := []struct {
		name, cfg, state, inDetail string
		fix                        bool
	}{
		{"trusted", `{"trustedFolders":["PROJ"]}`, StateConfigured, "", false},
		{"untrusted", `{"trustedFolders":["/elsewhere"]}`, StateBroken, "", true},
		{"unknown", "", StateUnmanaged, "trustedFolders", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			proj, cp := t.TempDir(), t.TempDir()
			real, _ := filepath.EvalSymlinks(proj)
			writeFile(t, filepath.Join(proj, ".github", "hooks", "cerne.json"), `{"version":1,"hooks":{}}`)
			if c.cfg != "" {
				writeFile(t, filepath.Join(cp, "config.json"), strings.ReplaceAll(c.cfg, "PROJ", real))
			}
			it, ok := trustItem(Inspect(Options{ProjDir: proj, CopilotHome: cp}))
			if !ok {
				t.Fatal("no copilot folder trust item")
			}
			if it.State != c.state || it.Path != filepath.Join(cp, "config.json") || it.Origin != OriginUser {
				t.Fatalf("item = %+v", it)
			}
			if (it.Fix != "") != c.fix || !strings.Contains(it.Detail, c.inDetail) {
				t.Fatalf("fix/detail = %+v", it)
			}
		})
	}
}

// F-0638 crit. 5: without the cerne hooks file the item is not there.
func TestCopilotFolderTrustItemNeedsHooksFile(t *testing.T) {
	proj, cp := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(proj, ".github", "copilot", "settings.json"), `{}`)
	if _, ok := trustItem(Inspect(Options{ProjDir: proj, CopilotHome: cp})); ok {
		t.Fatal("item without .github/hooks/cerne.json")
	}
}
