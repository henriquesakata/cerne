package project

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestGitSettingsDeclared: the two keys of the [git] block are project-scope
// integrations strings; only commit_as is human-only, with values cerne/user.
// F-0557 crit. 10, 11
func TestGitSettingsDeclared(t *testing.T) {
	get := func(id string) Setting {
		i := slices.IndexFunc(settingsRegistry, func(s Setting) bool { return s.ID == id })
		if i < 0 {
			t.Fatalf("registry lacks %s", id)
		}
		return settingsRegistry[i]
	}
	b := get("git.backend_branch")
	if b.Group != "integrations" || b.Type != "string" || b.Default != "main" || b.HumanOnly ||
		!slices.Equal(b.Scopes, []string{ScopeProject}) || b.Title == "" || b.Description == "" {
		t.Errorf("git.backend_branch = %+v", b)
	}
	c := get("git.commit_as")
	if c.Group != "integrations" || c.Type != "string" || c.Default != "cerne" || !c.HumanOnly ||
		!slices.Equal(c.Enum, []string{"cerne", "user"}) || !slices.Equal(c.Scopes, []string{ScopeProject}) ||
		c.Title == "" || c.Description == "" {
		t.Errorf("git.commit_as = %+v", c)
	}
}

// TestGitSettingsWriteTheGitTable: set writes both keys under [git] of
// .cernerc, LoadConfig reads them back, and a SaveConfig round trip keeps them.
// F-0557 crit. 10
func TestGitSettingsWriteTheGitTable(t *testing.T) {
	projDir, _ := settingsFixture(t, "", "", false)
	if err := SetSetting(projDir, "git.commit_as", ScopeProject, "user"); err != nil {
		t.Fatal(err)
	}
	if err := SetSetting(projDir, "git.backend_branch", ScopeProject, "feature/cerne"); err != nil {
		t.Fatal(err)
	}
	if got := gauntletCernerc(t, projDir); !strings.Contains(got, "[git]") || !strings.Contains(got, `commit_as = "user"`) ||
		!strings.Contains(got, `backend_branch = "feature/cerne"`) {
		t.Fatalf(".cernerc after set:\n%s", got)
	}
	cfg, _, err := LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Git.AsUser() || cfg.Git.Branch() != "feature/cerne" {
		t.Fatalf("cfg.Git = %+v", cfg.Git)
	}
	if err := SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
	again, _, err := LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if again.Git != cfg.Git {
		t.Errorf("after SaveConfig: %+v, want %+v", again.Git, cfg.Git)
	}
	if err := SetSetting(projDir, "git.commit_as", ScopeProject, "root"); err == nil {
		t.Error("git.commit_as accepted a value outside cerne/user")
	}
}

// TestGitConfigDefaults: an absent [git] block is main and the cerne identity;
// only the literal "user" switches the identity.
// F-0557 crit. 5, 8
func TestGitConfigDefaults(t *testing.T) {
	var g GitConfig
	if g.AsUser() || g.Branch() != "main" {
		t.Errorf("zero GitConfig = AsUser %v, Branch %q; want false, main", g.AsUser(), g.Branch())
	}
	for _, v := range []string{"cerne", "User", "yes"} {
		if (GitConfig{CommitAs: v}).AsUser() {
			t.Errorf("CommitAs %q counts as user", v)
		}
	}
	projDir, _ := settingsFixture(t, "", "", false)
	cfg, _, err := LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Git.AsUser() || cfg.Git.Branch() != "main" {
		t.Errorf("no [git]: %+v", cfg.Git)
	}
	if err := SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
	if got := gauntletCernerc(t, projDir); strings.Contains(got, "[git]") {
		t.Errorf("SaveConfig wrote an empty [git]:\n%s", got)
	}
}

// TestBackendBranchMustBeABranchName: git.backend_branch takes only a valid
// git branch name, from settings set and from a hand-edited .cernerc alike —
// a value such as "x:refs/heads/main" would otherwise become a refspec.
// F-0557 crit. 7
func TestBackendBranchMustBeABranchName(t *testing.T) {
	projDir, _ := settingsFixture(t, "", "", false)
	before, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"a:b", "x:refs/heads/main", "-x", "a..b", "with space", "feat~1", "ends.lock", "/lead"} {
		if err := SetSetting(projDir, "git.backend_branch", ScopeProject, bad); !errors.Is(err, ErrInvalidSettingValue) {
			t.Errorf("set %q: err = %v, want ErrInvalidSettingValue", bad, err)
		}
		if err := CheckBackendBranch(bad); !errors.Is(err, ErrInvalidSettingValue) {
			t.Errorf("CheckBackendBranch(%q) = %v, want ErrInvalidSettingValue", bad, err)
		}
	}
	if now, _ := os.ReadFile(filepath.Join(projDir, ".cernerc")); string(now) != string(before) {
		t.Errorf("a refused value was written:\n%s", now)
	}
	for _, good := range []string{"", "main", "feature/cerne", "bugfix/docs-2"} {
		if err := CheckBackendBranch(good); err != nil {
			t.Errorf("CheckBackendBranch(%q) = %v, want nil", good, err)
		}
	}
	if err := SetSetting(projDir, "git.backend_branch", ScopeProject, "feature/cerne"); err != nil {
		t.Errorf("set feature/cerne: %v", err)
	}
}

// TestLocalBackendOKSetting: git.local_backend_ok is a project-scope, human-only
// bool, false by default, and reads back through Config.Git.
// F-0643 crit. 3
func TestLocalBackendOKSetting(t *testing.T) {
	i := slices.IndexFunc(settingsRegistry, func(s Setting) bool { return s.ID == "git.local_backend_ok" })
	if i < 0 {
		t.Fatal("registry lacks git.local_backend_ok")
	}
	s := settingsRegistry[i]
	if s.Type != "bool" || s.Default != false || !s.HumanOnly || !slices.Equal(s.Scopes, []string{ScopeProject}) ||
		s.Group != "integrations" || s.Title == "" || s.Description == "" {
		t.Errorf("git.local_backend_ok = %+v", s)
	}
	projDir, _ := settingsFixture(t, "", "", false)
	if cfg, _, err := LoadConfig(projDir); err != nil || cfg.Git.LocalBackendOK {
		t.Fatalf("default: %+v, %v", cfg.Git, err)
	}
	if err := SetSetting(projDir, "git.local_backend_ok", ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := LoadConfig(projDir)
	if err != nil || !cfg.Git.LocalBackendOK {
		t.Fatalf("after set: %+v, %v", cfg.Git, err)
	}
}
