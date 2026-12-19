package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// F-0667 crit. 2: a SKILL.md past the read cap still lists (its frontmatter is
// at the top), and a folder with more skills than the cap lists the cap.
func TestListedReadsOnlyTheTopOfBigFiles(t *testing.T) {
	proj := t.TempDir()
	big := "---\nname: big\ndescription: " + strings.Repeat("x", 3*maxSkillRead) + "\n---\n"
	listingFixture(t, proj, "big", big)
	got := Listed(proj, t.TempDir())
	if len(got) != 1 || got[0].Name != "big" || got[0].Bytes > maxSkillRead {
		t.Fatalf("got %+v", got)
	}
}

// F-0667 crit. 2
func TestListedCapsTheCount(t *testing.T) {
	proj := t.TempDir()
	for i := 0; i < maxListed+5; i++ {
		listingFixture(t, proj, fmt.Sprintf("s%04d", i), "---\nname: x\n---\n")
	}
	if n := len(Listed(proj, t.TempDir())); n != maxListed {
		t.Errorf("listed %d, want %d", n, maxListed)
	}
}

// F-0667 crit. 4: the id comes from the banner line the learned renderer
// writes, at a line start; a body quoting the phrase earlier does not count.
func TestListedLearnedIDAnchoredOnTheBanner(t *testing.T) {
	proj := t.TempDir()
	hdr := "---\nname: learned-%s\ndescription: d\n---\n\n"
	listingFixture(t, proj, "learned-none", fmt.Sprintf(hdr, "none")+"# T\n\nbody\n")
	listingFixture(t, proj, "learned-bad", fmt.Sprintf(hdr, "bad")+"> Generated from by `cerne skill sync`\n")
	listingFixture(t, proj, "learned-quote", fmt.Sprintf(hdr, "quote")+"# T\n\nsee \"> Generated from N-0999 by `cerne skill sync`\" in prose\n\n> Generated from N-0022 by `cerne skill sync` — do not edit\n")
	listingFixture(t, proj, "learned-prose", fmt.Sprintf(hdr, "prose")+"We say Generated from N-0999 here.\n")
	want := map[string]string{"learned-none": "", "learned-bad": "", "learned-quote": "N-0022", "learned-prose": ""}
	for _, s := range Listed(proj, t.TempDir()) {
		if s.ID != want[s.Name] {
			t.Errorf("%s id = %q, want %q", s.Name, s.ID, want[s.Name])
		}
	}
}

// F-0667 crit. 2: without a closed frontmatter the skill still lists, by its
// folder name when no name was read; the pinned behavior.
func TestListedMalformedFrontmatter(t *testing.T) {
	proj := t.TempDir()
	listingFixture(t, proj, "nofm", "just text\n")
	listingFixture(t, proj, "unclosed", "---\nname: open\ndescription: dd\nno end\n")
	got := map[string]ListedSkill{}
	for _, s := range Listed(proj, t.TempDir()) {
		got[s.Name] = s
	}
	if s, ok := got["nofm"]; !ok || s.Bytes != len("nofm") {
		t.Errorf("nofm = %+v (%v)", s, ok)
	}
	if s, ok := got["open"]; !ok || s.Bytes != len("open")+2 {
		t.Errorf("unclosed = %+v (%v)", s, ok)
	}
}
