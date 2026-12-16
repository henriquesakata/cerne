package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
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
