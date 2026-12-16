package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// pluginHookInvocations reads the cerne subcommands the plugin's hooks.json
// runs, as the argv after "cerne" (e.g. [hook tool-notes --after --format copilot]).
func pluginHookInvocations(t *testing.T) [][]string {
	t.Helper()
	raw, err := os.ReadFile("../../com.github.copilot/hooks/hooks.json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Hooks map[string][]struct {
			Bash string `json:"bash"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`cerne (hook [a-z-]+(?: --after)? --format copilot)`)
	var out [][]string
	for _, es := range d.Hooks {
		for _, e := range es {
			m := re.FindStringSubmatch(e.Bash)
			if m == nil {
				t.Fatalf("no cerne hook invocation in %q", e.Bash)
			}
			out = append(out, strings.Fields(m[1]))
		}
	}
	if len(out) < 9 {
		t.Fatalf("only %d plugin hook entries", len(out))
	}
	return out
}

// pluginPayload is the camelCase payload of the event that runs sub.
func pluginPayload(t *testing.T, sub, sess, cwd string) string {
	t.Helper()
	edit := map[string]any{"path": filepath.Join(cwd, "src", "probe.txt"), "file_text": "hello"}
	bash := map[string]any{"command": `cerne work start "Investigar erro X"`}
	m := map[string]any{"sessionId": sess, "cwd": cwd}
	switch sub {
	case "session-context":
		m["source"] = "new"
	case "work-gate":
		m["toolName"], m["toolArgs"] = "create", edit
	case "bind-work":
		m["toolName"], m["toolArgs"] = "bash", bash
		m["toolResult"] = map[string]any{"resultType": "success", "textResultForLlm": "W-0001 created (active) — Investigar erro X (actor: agent)"}
	case "provenance":
		m["toolName"], m["toolArgs"] = "bash", bash
	case "tool-notes":
		m["toolName"], m["toolArgs"] = "create", edit
	case "stop-check":
		m["stopReason"] = "end_turn"
	case "prompt-notes":
		m["prompt"] = promptSymptom
	case "precompact", "subagent-context":
	default:
		t.Fatalf("no payload for hook %q: add one", sub)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// treeState lists every file under dirs with its size and mtime.
func treeState(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	st := map[string]string{}
	for _, d := range dirs {
		_ = filepath.Walk(d, func(p string, info os.FileInfo, err error) error {
			if err == nil {
				st[p] = info.ModTime().String() + "/" + strconv.FormatInt(info.Size(), 10)
			}
			return nil
		})
	}
	return st
}

// TestCopilotPluginYieldsToTheProjectInstall (F-0626 crit. 5): with the
// project's .github/hooks/cerne.json present, every plugin hook exits 0,
// prints nothing and touches neither the cache nor the project.
func TestCopilotPluginYieldsToTheProjectInstall(t *testing.T) { // F-0626 crit. 5
	t.Setenv("HOME", t.TempDir())
	r := newLayerRig(t)
	enableWorkGate(t, r.projDir)
	invs := pluginHookInvocations(t)

	// Control: without the project install the plugin's hooks act.
	t.Setenv("CERNE_PLUGIN", "copilot")
	for _, argv := range invs {
		switch argv[1] {
		case "session-context":
			if out := runHook(t, pluginPayload(t, argv[1], "sess-ctl", r.projDir), argv...); out == "" {
				t.Error("control: session-context printed nothing without a project install")
			}
		case "work-gate":
			if out := runHook(t, pluginPayload(t, argv[1], "sess-ctl", r.projDir), argv...); !strings.Contains(out, "deny") {
				t.Errorf("control: work-gate did not deny: %q", out)
			}
		}
	}

	if _, err := hooks.Install(r.projDir, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.projDir, ".github", "hooks", "cerne.json")); err != nil {
		t.Fatal(err)
	}
	before := treeState(t, r.cacheDir, r.projDir)
	for _, argv := range invs {
		if out := runHook(t, pluginPayload(t, argv[1], "sess-yield", r.projDir), argv...); out != "" {
			t.Errorf("%v printed %q under a project install", argv, out)
		}
	}
	if after := treeState(t, r.cacheDir, r.projDir); !reflect.DeepEqual(before, after) {
		t.Errorf("the plugin hooks touched files under a project install")
	}
}

// TestCopilotPluginSilentOutsideAProject (F-0626 crit. 6): no .cernerc, no
// output, no file.
func TestCopilotPluginSilentOutsideAProject(t *testing.T) { // F-0626 crit. 6
	t.Setenv("HOME", t.TempDir())
	cache := t.TempDir()
	t.Setenv("CERNE_CACHE_DIR", cache)
	t.Setenv("CERNE_PLUGIN", "copilot")
	invs := pluginHookInvocations(t)
	dir := t.TempDir()
	t.Chdir(dir)
	for _, argv := range invs {
		if out := runHook(t, pluginPayload(t, argv[1], "sess-out", dir), argv...); out != "" {
			t.Errorf("%v printed %q outside a project", argv, out)
		}
	}
	for _, d := range []string{dir, cache} {
		if ents, _ := os.ReadDir(d); len(ents) != 0 {
			t.Errorf("%s: %d entries created", d, len(ents))
		}
	}
}
