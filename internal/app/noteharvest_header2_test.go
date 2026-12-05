package app

import "testing"

// F-0576 crit. 4: the header starts at the first non-blank line when it is `---`
// (trailing spaces allowed), so it never leaks into a note body.
func TestHarvestHeaderStart(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	mem := memFixture(t, map[string]string{
		"blank.md":    "\n  \n---\ntype: project\n---\nbody\n",
		"space.md":    "--- \ntype: project\n---\nbody\n",
		"close.md":    "---\ntype: project\n--- \nbody\n",
		"hr.md":       "text first\n---\ntype: project\n---\nbody\n",
		"unclosed.md": "\n---\ntype: project\nbody\n",
	})
	got := memItems(t, repoDir, t.TempDir(), mem)
	for _, f := range []string{"blank.md", "space.md", "close.md"} {
		if it := got[f]; it.Verdict != "propose" || it.Body != "body\n" {
			t.Errorf("%s: verdict %q body %q", f, it.Verdict, it.Body)
		}
	}
	if it := got["hr.md"]; it.Verdict != "local" || it.Type != "" {
		t.Errorf("a rule mid-file is not a header: %+v", it)
	}
	if it := got["unclosed.md"]; it.Reason != "unreadable header" {
		t.Errorf("unclosed after a blank line: %+v", it)
	}
}
