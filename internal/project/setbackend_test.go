package project

import (
	"strings"
	"testing"
)

// F-0643 crit. 10: SetBackend rewrites the backend line and nothing else.
func TestSetBackendKeepsEverythingElse(t *testing.T) {
	projDir, _ := settingsFixture(t, "", "", true)
	before := "# my project\nproject_id = \"demo\"\nbackend = \"/old/path.git\" # local\n\n[git]\n# keep me\nbackend_branch = \"feature/x\"\n"
	writeCernerc(t, projDir, before)
	if err := SetBackend(projDir, "git@host:team/docs.git"); err != nil {
		t.Fatal(err)
	}
	got := gauntletCernerc(t, projDir)
	want := strings.Replace(before, `backend = "/old/path.git" # local`, `backend = "git@host:team/docs.git" # local`, 1)
	if got != want {
		t.Fatalf(".cernerc:\n%s\nwant:\n%s", got, want)
	}
	cfg, _, err := LoadConfig(projDir)
	if err != nil || cfg.Backend != "git@host:team/docs.git" || cfg.Git.BackendBranch != "feature/x" {
		t.Fatalf("cfg = %+v, %v", cfg, err)
	}
}
