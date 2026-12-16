package hooks

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the generated plugin files")

const pluginHooksPath = "../../com.github.copilot/hooks/hooks.json"

type pluginHooksDoc struct {
	Version int                         `json:"version"`
	Hooks   map[string][]map[string]any `json:"hooks"`
}

func readPluginHooks(t *testing.T) pluginHooksDoc {
	t.Helper()
	raw, err := os.ReadFile(pluginHooksPath)
	if err != nil {
		t.Fatalf("plugin hooks file: %v", err)
	}
	var d pluginHooksDoc
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// TestCopilotPluginHooksFile (F-0626 crit. 4): the root hooks file is exactly
// what the generator renders in plugin mode, and no command leans on a plugin
// root or a packaged script. Regenerate with -update.
func TestCopilotPluginHooksFile(t *testing.T) { // F-0626 crit. 4
	want, err := CopilotPluginHooks()
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.MkdirAll(filepath.Dir(pluginHooksPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pluginHooksPath, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(pluginHooksPath)
	if err != nil {
		t.Fatalf("hooks file missing — generate it with -update: %v", err)
	}
	if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
		t.Fatalf("com.github.copilot/hooks/hooks.json drifted from CopilotPluginHooks() — run: go test ./internal/hooks/ -run TestCopilotPluginHooksFile -update")
	}
	for _, bad := range []string{"PLUGIN_ROOT", ".claude-plugin", "assets/", ".sh"} {
		if strings.Contains(string(got), bad) {
			t.Errorf("plugin hooks mention %q", bad)
		}
	}
}

// TestCopilotPluginHooksMirrorTheProjectFile (F-0626 crit. 4): same events,
// entry counts, matchers and cerne invocations as .github/hooks/cerne.json;
// the env is the project's plus CERNE_PLUGIN=copilot.
func TestCopilotPluginHooksMirrorTheProjectFile(t *testing.T) { // F-0626 crit. 4
	raw, err := copilotHooksBytes()
	if err != nil {
		t.Fatal(err)
	}
	var proj pluginHooksDoc
	if err := json.Unmarshal(raw, &proj); err != nil {
		t.Fatal(err)
	}
	plug := readPluginHooks(t)
	if len(plug.Hooks) != len(proj.Hooks) || plug.Version != proj.Version {
		t.Fatalf("events/version differ: plugin %d/%d, project %d/%d", len(plug.Hooks), plug.Version, len(proj.Hooks), proj.Version)
	}
	inv := regexp.MustCompile(`cerne hook [^']*? --format copilot|cerne hook [a-z-]+ [^']*?--format copilot`)
	for ev, pes := range plug.Hooks {
		ps := proj.Hooks[ev]
		if len(pes) != len(ps) {
			t.Fatalf("%s: %d entries, project has %d", ev, len(pes), len(ps))
		}
		for i := range pes {
			if pes[i]["matcher"] != ps[i]["matcher"] {
				t.Errorf("%s[%d] matcher %v != %v", ev, i, pes[i]["matcher"], ps[i]["matcher"])
			}
			pb, _ := pes[i]["bash"].(string)
			jb, _ := ps[i]["bash"].(string)
			if a, b := inv.FindString(pb), inv.FindString(jb); a == "" || a != b {
				t.Errorf("%s[%d] invocation %q != %q", ev, i, a, b)
			}
			want := map[string]any{"CERNE_PLUGIN": "copilot"}
			for k, v := range ps[i]["env"].(map[string]any) {
				want[k] = v
			}
			if !reflect.DeepEqual(pes[i]["env"], want) {
				t.Errorf("%s[%d] env = %v, want %v", ev, i, pes[i]["env"], want)
			}
		}
	}
}

// runHintEntry runs one hooks.json command the way the Copilot CLI would: a
// bare system PATH, an empty HOME, cwd in dir.
func runHintEntry(t *testing.T, shell, command, dir string) (string, int) {
	t.Helper()
	var cmd *exec.Cmd
	env := []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir()}
	if shell == "bash" {
		cmd = exec.Command("bash", "-c", command)
	} else {
		pwsh, err := exec.LookPath("pwsh")
		if err != nil {
			t.Skip("no pwsh on PATH")
		}
		cmd = exec.Command(pwsh, "-NoProfile", "-Command", command)
		env = append(env, "PATH="+filepath.Dir(pwsh)+":/usr/bin:/bin")
	}
	cmd.Dir, cmd.Env = dir, env
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	code := 0
	if err := cmd.Run(); err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		code = ee.ExitCode()
	}
	return out.String(), code
}

// TestCopilotPluginSessionStartHint (F-0626 crit. 7): with no cerne on the
// PATH, the SessionStart command prints the install hint as one JSON object —
// only in a cerne project, only at session start.
func TestCopilotPluginSessionStartHint(t *testing.T) { // F-0626 crit. 7
	for _, p := range []string{"/usr/local/bin/cerne", "/opt/homebrew/bin/cerne"} {
		if _, err := os.Stat(p); err == nil {
			t.Skipf("%s exists: the fail-open search would find it", p)
		}
	}
	runSh, err := os.ReadFile("../../.claude-plugin/run.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s*echo '(cerne plugin: the cerne CLI is not installed[^']*)'$`).FindSubmatch(runSh)
	if m == nil {
		t.Fatal("hint text not found in .claude-plugin/run.sh")
	}
	wantJSON := map[string]any{"additionalContext": string(m[1])}
	plug := readPluginHooks(t)
	for _, shell := range []string{"bash", "powershell"} {
		t.Run(shell, func(t *testing.T) {
			for ev, es := range plug.Hooks {
				for i, e := range es {
					cmdText, _ := e[shell].(string)
					proj := t.TempDir()
					if err := os.WriteFile(filepath.Join(proj, ".cernerc"), nil, 0o644); err != nil {
						t.Fatal(err)
					}
					out, code := runHintEntry(t, shell, cmdText, proj)
					if code != 0 {
						t.Errorf("%s %s[%d]: exit %d", shell, ev, i, code)
					}
					if ev != "sessionStart" {
						if out != "" {
							t.Errorf("%s %s[%d]: printed %q", shell, ev, i, out)
						}
						continue
					}
					var got map[string]any
					if strings.Count(strings.TrimRight(out, "\r\n"), "\n") != 0 || json.Unmarshal([]byte(out), &got) != nil || !reflect.DeepEqual(got, wantJSON) {
						t.Errorf("%s sessionStart in a project: stdout %q, want the hint object", shell, out)
					}
					if out, _ := runHintEntry(t, shell, cmdText, t.TempDir()); out != "" {
						t.Errorf("%s %s[%d] outside a project printed %q", shell, ev, i, out)
					}
				}
			}
		})
	}
}
