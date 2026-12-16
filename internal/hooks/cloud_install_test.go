package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const sshBackend = "git@github.com:acme/docs.git"

func cloudLine(rs []Result, asset string) (Result, bool) {
	for _, r := range rs {
		if r.Asset == asset {
			return r, true
		}
	}
	return Result{}, false
}

// F-0627 crit. 3 and 9
func TestInstallCopilotCloudFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, cloudWorkflowFile)
	const asset = "copilot: cloud setup steps"

	r, ok := cloudLine(InstallCopilotCloud(dir, sshBackend, "v0.9.0"), asset)
	if !ok || r.Status != StatusCreated {
		t.Fatalf("first run = %+v", r)
	}
	r, _ = cloudLine(InstallCopilotCloud(dir, sshBackend, "v0.9.0"), asset)
	if r.Status != StatusUnchanged {
		t.Fatalf("second run = %+v", r)
	}

	if err := os.WriteFile(path, []byte(cloudMarker+"\nold\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, _ = cloudLine(InstallCopilotCloud(dir, sshBackend, "v0.9.0"), asset)
	want, _ := copilotCloudWorkflow(sshBackend, "v0.9.0")
	got, _ := os.ReadFile(path)
	if r.Status != StatusUpdated || string(got) != string(want) {
		t.Fatalf("marked file: status %v, rewritten whole = %v", r.Status, string(got) == string(want))
	}

	mine := "name: mine\non: push\n"
	if err := os.WriteFile(path, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	r, _ = cloudLine(InstallCopilotCloud(dir, sshBackend, "v0.9.0"), asset)
	got, _ = os.ReadFile(path)
	if r.Status != StatusSkipped || string(got) != mine {
		t.Fatalf("user file: status %v, content %q", r.Status, got)
	}
	for _, w := range []string{"Install cerne", "Mount the backend credential", "Materialize .docs/", "steps:"} {
		if !strings.Contains(r.Note, w) {
			t.Errorf("merge note lacks %q:\n%s", w, r.Note)
		}
	}
}

// F-0627 crit. 11
func TestInstallCopilotCloudMCPBlock(t *testing.T) {
	cases := []struct {
		name, backend string
		env           map[string]any
		notes         []string
	}{
		{"ssh", sshBackend, map[string]any{
			"CERNE_SSH_DIR": "/opt/cerne/ssh", "CERNE_CACHE_DIR": "/opt/cerne/cache", "CERNE_DATA_DIR": "/opt/cerne/data"},
			[]string{"CERNE_DOCS_DEPLOY_KEY", "deploy key with write access"}},
		{"https", "https://git.example.com/docs.git", map[string]any{
			"CERNE_GIT_TOKEN": "$COPILOT_MCP_CERNE_GIT_TOKEN", "CERNE_CACHE_DIR": "/opt/cerne/cache", "CERNE_DATA_DIR": "/opt/cerne/data"},
			[]string{"COPILOT_MCP_CERNE_GIT_TOKEN", "CERNE_GIT_TOKEN"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, ok := cloudLine(InstallCopilotCloud(t.TempDir(), c.backend, ""), "copilot: cloud agent MCP")
			if !ok || r.Status != StatusSkipped {
				t.Fatalf("line = %+v", r)
			}
			i := strings.Index(r.Note, "{")
			if i < 0 {
				t.Fatalf("no JSON block:\n%s", r.Note)
			}
			var doc struct {
				MCPServers map[string]map[string]any `json:"mcpServers"`
			}
			if err := json.Unmarshal([]byte(r.Note[i:]), &doc); err != nil {
				t.Fatalf("block is not JSON: %v\n%s", err, r.Note[i:])
			}
			s := doc.MCPServers["cerne"]
			if s["type"] != "local" || s["command"] != "cerne" || !reflect.DeepEqual(s["args"], []any{"mcp"}) {
				t.Errorf("server = %v", s)
			}
			if !reflect.DeepEqual(s["tools"], copilotMCPServer()["tools"]) {
				t.Errorf("tools differ from copilotMCPServer")
			}
			if !reflect.DeepEqual(s["env"], c.env) {
				t.Errorf("env = %v, want %v", s["env"], c.env)
			}
			for _, w := range c.notes {
				if !strings.Contains(r.Note, w) {
					t.Errorf("note lacks %q:\n%s", w, r.Note)
				}
			}
		})
	}
}

// F-0627 crit. 12
func TestInstallCopilotCloudNotes(t *testing.T) {
	for backend, host := range map[string]string{
		sshBackend: "github.com",
		"ssh://git@git.example.com:2222/docs.git": "git.example.com",
	} {
		rs := InstallCopilotCloud(t.TempDir(), backend, "")
		fw, ok := cloudLine(rs, "copilot: cloud firewall")
		if !ok || fw.Status != StatusSkipped || !strings.Contains(fw.Note, host) ||
			!strings.Contains(fw.Note, "commands the agent runs through Bash") {
			t.Errorf("%s: firewall line = %+v", backend, fw)
		}
		sb, ok := cloudLine(rs, "copilot: cloud sandbox")
		if !ok || sb.Status != StatusSkipped || !strings.Contains(sb.Note, "only in GitHub Actions sessions") ||
			!strings.Contains(sb.Note, "default cloud sandbox starts without cerne") {
			t.Errorf("%s: sandbox line = %+v", backend, sb)
		}
	}
}
