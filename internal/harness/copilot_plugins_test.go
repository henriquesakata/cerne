package harness

import (
	"os"
	"path/filepath"
	"testing"
)

// F-0624 crit. 9
func TestCopilotInstalledPlugins(t *testing.T) {
	proj, cp := t.TempDir(), t.TempDir()
	const sentinel = "SENTINEL-PLUGIN-FILE"
	writeFile(t, filepath.Join(cp, "installed-plugins", "market", "alpha", "plugin.json"), sentinel)
	writeFile(t, filepath.Join(cp, "installed-plugins", "_direct", "beta", "plugin.json"), sentinel)
	writeFile(t, filepath.Join(cp, "installed-plugins", "stray.txt"), sentinel)
	if err := os.MkdirAll(filepath.Join(cp, "installed-plugins", "emptymarket"), 0o755); err != nil {
		t.Fatal(err)
	}

	inv := Inspect(Options{ProjDir: proj, CopilotHome: cp})
	var names []string
	for _, c := range inv.Classes {
		if c.Name != "plugins" {
			continue
		}
		for _, it := range c.Items {
			names = append(names, it.Name)
			if it.Origin != OriginPlugin || it.State != StateConfigured || !it.OutsideRepo {
				t.Errorf("%s: %+v", it.Name, it)
			}
			copilotOnly(t, it)
		}
	}
	if len(names) != 2 || names[0] != "beta" || names[1] != "alpha@market" {
		t.Errorf("plugins = %v, want [beta alpha@market]", names)
	}
	if got := Inspect(Options{ProjDir: proj}); len(got.Classes[3].Items) != 0 {
		t.Errorf("plugins listed without a Copilot home: %+v", got.Classes[3].Items)
	}
}
