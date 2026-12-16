package hooks

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v2"
)

type cloudStep struct {
	Name  string            `yaml:"name"`
	Uses  string            `yaml:"uses"`
	Shell string            `yaml:"shell"`
	Env   map[string]string `yaml:"env"`
	Run   string            `yaml:"run"`
}

type cloudWorkflowDoc struct {
	On   map[string]map[string][]string `yaml:"on"`
	Jobs map[string]map[string]any      `yaml:"jobs"`
}

type cloudJob struct {
	RunsOn      string            `yaml:"runs-on"`
	Timeout     int               `yaml:"timeout-minutes"`
	Permissions map[string]string `yaml:"permissions"`
	Steps       []cloudStep       `yaml:"steps"`
}

func decodeCloud(t *testing.T, backend, tag string) (raw []byte, doc cloudWorkflowDoc, job cloudJob) {
	t.Helper()
	raw, err := copilotCloudWorkflow(backend, tag)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("not YAML: %v\n%s", err, raw)
	}
	var jobs struct {
		Jobs map[string]cloudJob `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &jobs); err != nil {
		t.Fatal(err)
	}
	return raw, doc, jobs.Jobs["copilot-setup-steps"]
}

func stepByRun(job cloudJob, run string) *cloudStep {
	for i := range job.Steps {
		if job.Steps[i].Run == run {
			return &job.Steps[i]
		}
	}
	return nil
}

// F-0627 crit. 3
func TestCopilotCloudWorkflow(t *testing.T) {
	raw, doc, job := decodeCloud(t, "git@github.com:acme/docs.git", "v0.9.0")
	if first, _, _ := strings.Cut(string(raw), "\n"); first != "# Managed by cerne hook install --cloud" {
		t.Errorf("first line = %q", first)
	}
	if len(doc.Jobs) != 1 || doc.Jobs["copilot-setup-steps"] == nil {
		t.Fatalf("jobs = %v, want only copilot-setup-steps", doc.Jobs)
	}
	for k := range doc.Jobs["copilot-setup-steps"] {
		switch k {
		case "runs-on", "timeout-minutes", "permissions", "steps":
		default:
			t.Errorf("job carries key %q", k)
		}
	}
	if len(doc.Jobs["copilot-setup-steps"]) != 4 {
		t.Errorf("job keys = %v, want exactly 4", doc.Jobs["copilot-setup-steps"])
	}
	if job.RunsOn != "ubuntu-latest" || job.Timeout < 1 || job.Timeout > 59 {
		t.Errorf("runs-on %q timeout %d", job.RunsOn, job.Timeout)
	}
	if len(job.Permissions) != 1 || job.Permissions["contents"] != "read" {
		t.Errorf("permissions = %v", job.Permissions)
	}
	if _, ok := doc.On["workflow_dispatch"]; !ok {
		t.Errorf("no workflow_dispatch: %v", doc.On)
	}
	for _, ev := range []string{"push", "pull_request"} {
		paths := doc.On[ev]["paths"]
		if len(paths) != 1 || paths[0] != ".github/workflows/copilot-setup-steps.yml" {
			t.Errorf("%s paths = %v", ev, paths)
		}
	}
	if len(job.Steps) == 0 || !strings.HasPrefix(job.Steps[0].Uses, "actions/checkout@") {
		t.Fatalf("first step = %+v", job.Steps)
	}
	for _, run := range []string{cloudInstallScript, cloudCredentialScript, cloudPullScript} {
		s := stepByRun(job, run)
		if s == nil {
			t.Fatalf("no step runs the script verbatim:\n%s", run)
		}
		if s.Shell != "bash" {
			t.Errorf("step %q shell = %q", s.Name, s.Shell)
		}
	}
	for _, s := range job.Steps {
		if _, ok := s.Env["CERNE_CLOUD_ROOT"]; ok {
			t.Errorf("step %q sets CERNE_CLOUD_ROOT, a test-only variable", s.Name)
		}
	}
	if strings.Contains(string(raw), "CERNE_CLOUD_ROOT=") {
		t.Error("the generated file must not assign CERNE_CLOUD_ROOT")
	}
}

// F-0627 crit. 4
func TestCopilotCloudWorkflowPin(t *testing.T) {
	for _, tag := range []string{"v0.9.0", "v1.0.0-rc.1", ""} {
		_, _, job := decodeCloud(t, "git@github.com:acme/docs.git", tag)
		got, has := stepByRun(job, cloudInstallScript).Env["CERNE_VERSION"]
		if tag == "" && has {
			t.Errorf("unpinned file sets CERNE_VERSION=%q", got)
		}
		if tag != "" && got != tag {
			t.Errorf("CERNE_VERSION = %q, want %q", got, tag)
		}
	}
}

// F-0627 crit. 6
func TestCopilotCloudWorkflowBackendEnv(t *testing.T) {
	cases := []struct {
		backend string
		want    map[string]string
	}{
		{"git@github.com:acme/docs.git", map[string]string{
			"CERNE_BACKEND_AUTH": "ssh", "CERNE_BACKEND_HOST": "github.com", "CERNE_BACKEND_PORT": "22",
			"CERNE_DOCS_DEPLOY_KEY": "${{ secrets.CERNE_DOCS_DEPLOY_KEY }}"}},
		{"ssh://git@git.example.com:2222/docs.git", map[string]string{
			"CERNE_BACKEND_AUTH": "ssh", "CERNE_BACKEND_HOST": "git.example.com", "CERNE_BACKEND_PORT": "2222",
			"CERNE_DOCS_DEPLOY_KEY": "${{ secrets.CERNE_DOCS_DEPLOY_KEY }}"}},
		{"https://git.example.com/docs.git", map[string]string{
			"CERNE_BACKEND_AUTH": "https", "CERNE_GIT_TOKEN": "${{ secrets.CERNE_GIT_TOKEN }}"}},
	}
	for _, c := range cases {
		_, _, job := decodeCloud(t, c.backend, "v0.9.0")
		cred := stepByRun(job, cloudCredentialScript).Env
		for k, v := range c.want {
			if cred[k] != v {
				t.Errorf("%s: credential env %s = %q, want %q", c.backend, k, cred[k], v)
			}
		}
		pull := stepByRun(job, cloudPullScript).Env
		if got, want := pull["CERNE_GIT_TOKEN"], c.want["CERNE_GIT_TOKEN"]; got != want {
			t.Errorf("%s: pull env CERNE_GIT_TOKEN = %q, want %q", c.backend, got, want)
		}
	}
}
