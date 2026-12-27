package refresh

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

// F-0758 crit. 5: a removable old folder makes its agent renewable without
// ever entering Differs; an agent with an unknown file stays untouched.
func TestClassifyTheMergedSkillFolder(t *testing.T) {
	dir := t.TempDir()
	if _, err := skills.InstallProviders(dir, hooks.ProviderCursor); err != nil {
		t.Fatal(err)
	}
	if _, err := hooks.Install(dir, hooks.ProviderCursor); err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile("../skills/testdata/skill-before-f0758.md")
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, ".cursor", "skills", "cerne-self-learning", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, old, 0o644); err != nil {
		t.Fatal(err)
	}
	if v := Classify(dir, hooks.ProviderCursor, true); v.State != Renewable || len(v.Differs) != 0 {
		t.Errorf("Classify = %+v", v)
	}
	if v := Classify(dir, hooks.ProviderCursor, false); v.State != UpToDate {
		t.Errorf("without the guide: %+v", v)
	}
	if err := os.WriteFile(filepath.Join(dir, ".cursor", "skills", "cerne-authoring", "SKILL.md"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v := Classify(dir, hooks.ProviderCursor, true); v.State != Unrecognized {
		t.Errorf("edited guide: %+v", v)
	}
}
