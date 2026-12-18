package server

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// F-0643 crit. 6: /api/state names the local backend folder when the project's
// backend is a local repository with no remote, and is empty otherwise.
func TestStateCarriesTheLocalBackend(t *testing.T) {
	for _, tc := range []struct {
		name    string
		backend func(t *testing.T) string
		okKey   bool
		want    bool
	}{
		{"local bare, no remote", func(t *testing.T) string {
			p := filepath.Join(t.TempDir(), "b.git")
			if err := gitback.InitBare(p); err != nil {
				t.Fatal(err)
			}
			return p
		}, false, true},
		{"silenced by the key", func(t *testing.T) string {
			p := filepath.Join(t.TempDir(), "b.git")
			if err := gitback.InitBare(p); err != nil {
				t.Fatal(err)
			}
			return p
		}, true, false},
		{"remote url", func(t *testing.T) string { return "ssh://git@host.invalid/x.git" }, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoDir, projDir := newBackend(t)
			cfg := project.Config{ProjectID: "demo", Backend: tc.backend(t)}
			cfg.Git.LocalBackendOK = tc.okKey
			if err := project.SaveConfig(projDir, cfg); err != nil {
				t.Fatal(err)
			}
			var got struct {
				LocalBackend *string `json:"local_backend"`
			}
			if rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/state", "", &got); rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
			if got.LocalBackend == nil {
				t.Fatal("local_backend is missing from the payload (it is always present, empty when it does not apply)")
			}
			if (*got.LocalBackend != "") != tc.want {
				t.Fatalf("local_backend = %q, want set = %v", *got.LocalBackend, tc.want)
			}
		})
	}
}
