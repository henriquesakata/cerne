package skills

import (
	"os"
	"path/filepath"
	"testing"
)

func listingFixture(t *testing.T, root, dir, body string) {
	t.Helper()
	p := filepath.Join(root, ".claude", "skills", dir)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if body != "" {
		if err := os.WriteFile(filepath.Join(p, "SKILL.md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// F-0667 crit. 2
func TestListedReadsProjectAndUserSkills(t *testing.T) {
	proj, home := t.TempDir(), t.TempDir()
	listingFixture(t, proj, "alpha", "---\nname: alpha-skill\ndescription: \"Does \\\"x\\\"\"\n---\nbody\n")
	listingFixture(t, proj, "beta", "---\ndescription: >\n  first line\n  second line\n---\nbody\n")
	listingFixture(t, proj, "empty", "")
	listingFixture(t, home, "mine", "---\nname: mine\ndescription: abc\n---\n")
	// symlinked folder is followed
	real := t.TempDir()
	if err := os.WriteFile(filepath.Join(real, "SKILL.md"), []byte("---\nname: linked\ndescription: zz\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(proj, ".claude", "skills", "linked")); err != nil {
		t.Fatal(err)
	}

	got := map[string]ListedSkill{}
	for _, s := range Listed(proj, home) {
		got[s.Name] = s
	}
	if len(got) != 4 {
		t.Fatalf("got %+v, want 4 skills", got)
	}
	if s := got["alpha-skill"]; s.Scope != "project" || s.Bytes != len("alpha-skill")+len(`Does "x"`) {
		t.Errorf("alpha = %+v", s)
	}
	if s := got["beta"]; s.Bytes != len("beta")+len("first line second line") {
		t.Errorf("beta (folder name, block description) = %+v", s)
	}
	if s := got["mine"]; s.Scope != "user" || s.Bytes != 7 {
		t.Errorf("mine = %+v", s)
	}
	if s := got["linked"]; s.Bytes != 8 {
		t.Errorf("linked = %+v", s)
	}
	if n := len(Listed(t.TempDir(), t.TempDir())); n != 0 {
		t.Errorf("absent folders listed %d", n)
	}
}

// F-0667 crit. 4
func TestListedLearnedIDRoundTrip(t *testing.T) {
	proj := t.TempDir()
	listingFixture(t, proj, "learned-x", renderLearned("learned-x", Learned{ID: "N-0022", Title: "T", Body: "B\n"}))
	listingFixture(t, proj, "other", "---\nname: other\ndescription: d\n---\nGenerated from N-0999 by hand\n")
	for _, s := range Listed(proj, t.TempDir()) {
		switch s.Name {
		case "learned-x":
			if s.ID != "N-0022" {
				t.Errorf("learned id = %q", s.ID)
			}
		case "other":
			if s.ID != "" {
				t.Errorf("non-learned id = %q", s.ID)
			}
		}
	}
}
