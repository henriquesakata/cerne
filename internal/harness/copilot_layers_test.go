package harness

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// F-0624 crit. 3
func TestCopilotHomeDir(t *testing.T) {
	t.Setenv("COPILOT_HOME", "")
	if got := CopilotHomeDir("/h"); got != filepath.Join("/h", ".copilot") {
		t.Errorf("no env: %q", got)
	}
	if got := CopilotHomeDir(""); got != "" {
		t.Errorf("no env, no home: %q, want empty", got)
	}
	t.Setenv("COPILOT_HOME", "/elsewhere/cp")
	if got := CopilotHomeDir("/h"); got != "/elsewhere/cp" {
		t.Errorf("env set: %q", got)
	}
	if got := CopilotHomeDir(""); got != "/elsewhere/cp" {
		t.Errorf("env set, no home: %q", got)
	}
}

// F-0624 crit. 3, 6
func TestCopilotLayersAreConfigItemsAndNeverReadConfigJSON(t *testing.T) {
	proj, home, cp := t.TempDir(), t.TempDir(), t.TempDir()
	const sentinel = "SENTINEL-LOGIN-TOKEN"
	writeFile(t, filepath.Join(cp, "config.json"), `{"loggedInUsers":["`+sentinel+`"]}`)
	writeFile(t, filepath.Join(cp, "hooks", "mine.json"), `{"hooks":{}}`)
	writeFile(t, filepath.Join(proj, ".github", "hooks", "team.json"), `{"hooks":{}}`)
	writeFile(t, filepath.Join(proj, ".github", "hooks", "bad.json"), `{not json`)
	writeFile(t, filepath.Join(proj, ".github", "copilot", "settings.json"), `{}`)

	inv := Inspect(Options{ProjDir: proj, Home: home, CopilotHome: cp})
	raw, _ := json.Marshal(inv)
	if strings.Contains(string(raw), sentinel) || strings.Contains(string(raw), "config.json") {
		t.Fatalf("config.json of the Copilot home leaked into the payload: %s", raw)
	}
	want := map[string]struct{ origin, state string }{
		"team.json":     {OriginCopilotProject, StateConfigured},
		"bad.json":      {OriginCopilotProject, StateBroken},
		"settings.json": {OriginCopilotProject, StateConfigured}, // .github/copilot/settings.json
		"mine.json":     {OriginCopilotUser, StateConfigured},
	}
	for _, it := range configClass(inv) {
		w, ok := want[it.Name]
		if !ok {
			continue
		}
		if filepath.Base(filepath.Dir(it.Path)) == ".claude" {
			continue
		}
		if it.Origin != w.origin || it.State != w.state {
			t.Errorf("%s: origin/state %s/%s, want %s/%s", it.Name, it.Origin, it.State, w.origin, w.state)
		}
		if len(it.Consumers) != 1 || it.Consumers[0] != "copilot" {
			t.Errorf("%s: consumers %v", it.Name, it.Consumers)
		}
		if it.Name == "mine.json" && !it.OutsideRepo {
			t.Errorf("copilot home layer must be outside the repo")
		}
		delete(want, it.Name)
	}
	if len(want) != 0 {
		t.Errorf("config items absent: %v", want)
	}
}

// F-0624 crit. 3, 6
func TestNoCopilotLayerWhenAbsentOrHomeEmpty(t *testing.T) {
	proj, home := t.TempDir(), t.TempDir()
	base := Inspect(Options{ProjDir: proj, Home: home})
	withHome := Inspect(Options{ProjDir: proj, Home: home, CopilotHome: filepath.Join(home, ".copilot")})
	if len(base.Layers) != len(withHome.Layers) {
		t.Errorf("absent Copilot files changed the layer count: %d vs %d", len(base.Layers), len(withHome.Layers))
	}
	for _, c := range withHome.Classes {
		for _, it := range c.Items {
			if it.Origin == OriginCopilotUser || it.Origin == OriginCopilotProject {
				t.Errorf("item from an empty Copilot layer: %+v", it)
			}
		}
	}
}

func configClass(inv Inventory) []Item {
	for _, c := range inv.Classes {
		if c.Name == "config" {
			return c.Items
		}
	}
	return nil
}
