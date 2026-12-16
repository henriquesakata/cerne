package harness

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// F-0624 crit. 5
func TestAgentsClass(t *testing.T) {
	proj, home, cp := t.TempDir(), t.TempDir(), t.TempDir()
	const sentinel = "SENTINEL-PROMPT-BODY"
	fm := "---\nname: x\nmodel: " + sentinel + "\n---\n" + sentinel + "\n"
	writeFile(t, filepath.Join(proj, ".claude", "agents", "dev.md"), fm)
	writeFile(t, filepath.Join(home, ".claude", "agents", "mine.md"), fm)
	writeFile(t, filepath.Join(proj, ".github", "agents", "rev.agent.md"), fm)
	writeFile(t, filepath.Join(cp, "agents", "cp.agent.md"), fm)

	inv := Inspect(Options{ProjDir: proj, Home: home, CopilotHome: cp})
	raw, _ := json.Marshal(inv)
	if strings.Contains(string(raw), sentinel) {
		t.Fatal("agent profile content leaked into the payload")
	}
	var order []string
	for _, c := range inv.Classes {
		order = append(order, c.Name)
	}
	if !reflect.DeepEqual(order[2:5], []string{"skills", "agents", "plugins"}) {
		t.Errorf("class order %v: agents must sit between skills and plugins", order)
	}
	want := map[string]struct {
		origin    string
		consumers []string
		outside   bool
	}{
		"dev":  {OriginProject, []string{"claude", "copilot"}, false},
		"mine": {OriginUser, []string{"claude"}, true},
		"rev":  {OriginCopilotProject, []string{"copilot"}, false},
		"cp":   {OriginCopilotUser, []string{"copilot"}, true},
	}
	for name, w := range want {
		it, ok := findItem(inv, "agents", name)
		if !ok {
			t.Errorf("agent %q absent", name)
			continue
		}
		if it.Origin != w.origin || it.State != StateConfigured || it.OutsideRepo != w.outside || !reflect.DeepEqual(it.Consumers, w.consumers) {
			t.Errorf("%s: %+v, want origin %s consumers %v outside %v", name, it, w.origin, w.consumers, w.outside)
		}
	}
}
