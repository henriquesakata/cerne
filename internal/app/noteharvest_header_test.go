package app

import (
	"errors"
	"strings"
	"testing"
)

// F-0576 crit. 1, 4: which `type:` counts, and what an unreadable header does.
func TestHarvestHeaderParsing(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	mem := memFixture(t, map[string]string{
		"nested.md":   "---\nmetadata:\n  type: project\n---\nx\n",
		"other.md":    "---\ntype: user\nextra:\n  type: project\n---\nx\n",
		"deep.md":     "---\nmetadata:\n  more:\n    type: project\n---\nx\n",
		"conflict.md": "---\ntype: project\nmetadata:\n  type: user\n---\nx\n",
		"crlf.md":     "---\r\ntype: project\r\n---\r\nbody\r\n",
		"bom.md":      "\ufeff---\ntype: project\n---\nbody\n",
		"open.md":     "---\ntype: project\nbody that never closes the header\n",
		"eof.md":      "---\ntype: project\n---",
	})
	got := memItems(t, repoDir, cache, mem)
	for _, c := range []struct{ file, verdict, reason string }{
		{"nested.md", "propose", ""},
		{"other.md", "local", "personal"},
		{"deep.md", "local", "no known type"},
		{"conflict.md", "local", "conflicting"},
		{"crlf.md", "propose", ""},
		{"bom.md", "propose", ""},
		{"open.md", "local", "unreadable header"},
		{"eof.md", "propose", ""},
	} {
		it := got[c.file]
		if it.Verdict != c.verdict || !strings.Contains(it.Reason, c.reason) {
			t.Errorf("%s: verdict %q reason %q, want %q / %q", c.file, it.Verdict, it.Reason, c.verdict, c.reason)
		}
	}
	if b := got["crlf.md"].Body; b != "body\n" {
		t.Errorf("crlf body = %q", b)
	}
	if b := got["bom.md"].Body; b != "body\n" {
		t.Errorf("bom body = %q", b)
	}
	// an unreadable header never lands in a note body, not even forced
	if _, err := TakeHarvest(repoDir, projDir, cache, mem, "open.md", HarvestTake{Force: true}); !errors.Is(err, ErrHarvestUnreadable) {
		t.Fatalf("forced take of an unclosed header: %v", err)
	}
}
