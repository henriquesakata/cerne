package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/version"
)

// F-0627 crit. 1
func TestHookInstallCloudNeedsCopilot(t *testing.T) {
	for _, args := range [][]string{
		{"--provider", "claude", "--cloud"},
		{"--cloud"},
	} {
		proj, _, _ := setupProject(t)
		before := treeListing(t, proj)
		_, err := execCerne(t, append([]string{"hook", "install", "--dir", proj}, args...)...)
		if !errors.Is(err, ErrCloudNeedsCopilot) {
			t.Fatalf("%v: err = %v, want ErrCloudNeedsCopilot", args, err)
		}
		if after := treeListing(t, proj); after != before {
			t.Errorf("%v: the refusal wrote files:\nbefore:\n%s\nafter:\n%s", args, before, after)
		}
	}
}

// F-0627 crit. 2
func TestHookInstallCloudNeedsRemoteBackend(t *testing.T) {
	for _, name := range []string{"local path", "file url"} {
		proj, origin, _ := setupProject(t)
		backend := origin
		if name == "file url" {
			backend = "file://" + origin
		}
		cfg, _, err := project.LoadConfig(proj)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Backend = backend
		if err := project.SaveConfig(proj, cfg); err != nil {
			t.Fatal(err)
		}
		before := treeListing(t, proj)
		_, err = execCerne(t, "hook", "install", "--dir", proj, "--provider", "copilot", "--cloud")
		if !errors.Is(err, ErrCloudNeedsRemoteBackend) {
			t.Fatalf("%s: err = %v, want ErrCloudNeedsRemoteBackend", name, err)
		}
		if !strings.Contains(err.Error(), "the cloud agent cannot reach "+backend) {
			t.Errorf("%s: message %q lacks the backend", name, err)
		}
		if after := treeListing(t, proj); after != before {
			t.Errorf("%s: the refusal wrote files", name)
		}
	}
}

// cloudProject is a project whose backend is an SSH URL: the install never
// clones it.
func cloudProject(t *testing.T) string {
	t.Helper()
	proj, _, _ := setupProject(t)
	cfg, _, err := project.LoadConfig(proj)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Backend = "git@github.com:acme/docs.git"
	if err := project.SaveConfig(proj, cfg); err != nil {
		t.Fatal(err)
	}
	return proj
}

func setVersion(t *testing.T, v string) {
	t.Helper()
	old := version.Version
	version.Version = v
	t.Cleanup(func() { version.Version = old })
}

// F-0627 crit. 3, 4 and 11
func TestHookInstallCloudWritesWorkflow(t *testing.T) {
	const warning = "warning: development build: the setup steps install the latest cerne release; rerun from a released cerne to pin the version"
	for _, c := range []struct {
		version string
		pinned  bool
	}{{"dev", false}, {"v0.9.0", true}, {"v0.19.0-3-gabc1234", false}} {
		t.Run(c.version, func(t *testing.T) {
			setVersion(t, c.version)
			proj := cloudProject(t)
			stdout, stderr, err := execCerneSplit(t, "hook", "install", "--dir", proj, "--provider", "copilot", "--cloud")
			if err != nil {
				t.Fatalf("%v\n%s%s", err, stdout, stderr)
			}
			raw, err := os.ReadFile(filepath.Join(proj, ".github", "workflows", "copilot-setup-steps.yml"))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(raw), "CERNE_VERSION: "+c.version); got != c.pinned {
				t.Errorf("pinned = %v, want %v:\n%s", got, c.pinned, raw)
			}
			if got := strings.Contains(stderr, warning); got == c.pinned {
				t.Errorf("warning on stderr = %v, want %v:\n%s", got, !c.pinned, stderr)
			}
			if n := strings.Count(stdout, "copilot: cloud agent MCP"); n != 1 {
				t.Fatalf("%d cloud agent MCP lines:\n%s", n, stdout)
			}
			if !strings.Contains(stdout, `"env"`) || !strings.Contains(stdout, "copilot: cloud setup steps: created") {
				t.Errorf("stdout lacks the env block or the file line:\n%s", stdout)
			}
		})
	}
}

// F-0627 crit. 10
func TestHookInstallCopilotWithoutCloud(t *testing.T) {
	proj := cloudProject(t)
	out, err := execCerne(t, "hook", "install", "--dir", proj, "--provider", "copilot")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(proj, ".github", "workflows")); err == nil {
		t.Error("the workflow dir exists without --cloud")
	}
	if !strings.Contains(out, "cerne hook install --provider copilot --cloud") {
		t.Errorf("the cloud agent MCP note does not point at --cloud:\n%s", out)
	}
}
