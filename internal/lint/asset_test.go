package lint

import (
	"os"
	"path/filepath"
	"testing"
)

// F-0760 crit. 12
func TestBrokenLinkOnMissingImageOnly(t *testing.T) {
	dir := brokenLinkBackend(t, "![a](../../assets/a.png)\n")
	if got := brokenLinks(t, dir); len(got) != 1 {
		t.Fatalf("missing image = %+v, want one broken-link", got)
	}
	writeDoc(t, dir, "content/assets/a.png", "png")
	if got := brokenLinks(t, dir); len(got) != 0 {
		t.Fatalf("present image = %+v, want nothing", got)
	}
	// nothing else complains about the folder
	all, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range all {
		if f.File != "" && filepath.Base(filepath.Dir(f.File)) == "assets" {
			t.Errorf("finding on the asset: %+v", f)
		}
	}
}
