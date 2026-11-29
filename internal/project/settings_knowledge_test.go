package project

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestKnowledgeProjectSetting pins F-0529: project.knowledge is a project-scoped
// bool, off by default; KnowledgeProject is true only when it resolves to true.
// F-0529 crit. 5
func TestKnowledgeProjectSetting(t *testing.T) {
	var s Setting
	for _, r := range settingsRegistry {
		if r.ID == "project.knowledge" {
			s = r
		}
	}
	if s.Type != "bool" || s.Default != false || s.Group != "general" || s.Title == "" || s.Description == "" ||
		!slices.Equal(s.Scopes, []string{ScopeProject}) {
		t.Fatalf("project.knowledge = %+v, want bool, default false, group general, scope [project]", s)
	}
	projDir, _ := settingsFixture(t, "", "", false)
	if KnowledgeProject(projDir) {
		t.Fatal("KnowledgeProject true without the key")
	}
	if err := SetSetting(projDir, "project.knowledge", ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	if !KnowledgeProject(projDir) {
		t.Fatal("KnowledgeProject false after set true")
	}
	// An invalid value is skipped by the resolution: the default (false) wins.
	cfg := filepath.Join(projDir, ".cernerc")
	if err := os.WriteFile(cfg, []byte("[project]\nknowledge = \"maybe\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if KnowledgeProject(projDir) {
		t.Fatal("KnowledgeProject true for an invalid value")
	}
}
