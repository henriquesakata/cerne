package gitaddr

import (
	"os"
	"path/filepath"
	"testing"
)

// F-0763 crit. 5, 13: every spelling of one remote is one address, so the
// copy, the "already linked" and the "own backend" refusals agree.
func TestNormalizeRemoteSpellings(t *testing.T) {
	want := Normalize("https://h.example/o/r", "")
	for _, u := range []string{
		"git@h.example:o/r.git", "git@H.Example:o/r", "ssh://git@h.example:22/o/r.git/",
		"https://user@h.example:443/o/r", "http://h.example/o/r",
	} {
		if got := Normalize(u, ""); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", u, got, want)
		}
	}
	for _, u := range []string{"git@h.example:o/R", "https://h.example:8443/o/r", "https://h.other/o/r"} {
		if Normalize(u, "") == want {
			t.Errorf("Normalize(%q) must differ from %q", u, want)
		}
	}
}

// F-0763 crit. 5: a local path is absolute, links resolved, relative to the
// .cernerc folder.
func TestNormalizeLocalPath(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real.git")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(base, "link.git")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	want := Normalize(real, "/elsewhere")
	for _, u := range []string{"real.git", "./link.git", "file://" + real} {
		if got := Normalize(u, base); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", u, got, want)
		}
		if !Same(u, real, base) {
			t.Errorf("Same(%q, %q) = false", u, real)
		}
	}
	if Same("real.git", "other.git", base) || Same("git@c:x", `C:\x`, base) {
		t.Error("different backends must not be the same")
	}
}

// F-0763 crit. 5: a password, or any userinfo over http, is a secret.
func TestCarriesSecret(t *testing.T) {
	for u, want := range map[string]bool{
		"https://u:tok@h/o/r": true, "https://tok@h/o/r": true, "ssh://git:pw@h/o/r": true,
		"u:pw@h:o/r": true, "git@h:o/r": false, "ssh://git@h/o/r": false,
		"https://h/o/r": false, "/srv/o/r": false,
	} {
		if got := CarriesSecret(u); got != want {
			t.Errorf("CarriesSecret(%q) = %v, want %v", u, got, want)
		}
	}
}

// F-0763 crit. 11: a local backend that is away for a while keeps its address,
// so its copy is still found.
func TestNormalizeMissingFolderKeepsItsAddress(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	link := filepath.Join(base, "link")
	if err := os.MkdirAll(filepath.Join(real, "b.git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	u := filepath.Join(link, "b.git")
	before := Normalize(u, "")
	if err := os.Remove(filepath.Join(real, "b.git")); err != nil {
		t.Fatal(err)
	}
	if got := Normalize(u, ""); got != before {
		t.Errorf("Normalize = %q, want %q", got, before)
	}
}

// F-0763 crit. 5: an address net/url rejects, or reads with no user because a
// "#" or "?" cuts the password short, still carries its secret.
func TestCarriesSecretUnparsed(t *testing.T) {
	for u, want := range map[string]bool{
		"https://u:p%ss@h/r":  true,
		"https://u:pa ss@h/r": true,
		"https://u:pa#ss@h/r": true,
		"https://u:12#ss@h/r": true,
		"https://u:pa?ss@h/r": true,
		"https://u:12?ss@h/r": true,
		`https://u:pa"ss@h/r`: true,
		"https://tok@h:x/r":   true,
		"git://u:p%ss@h/r":    true,
		"ssh://git@h:x/r":     false,
		"ssh://u:p%ss@h/r":    false, // ssh never takes a password from the URL
		"https://h:x/r":       false,
		"https://h/r@x":       false,
	} {
		if got := CarriesSecret(u); got != want {
			t.Errorf("CarriesSecret(%q) = %v, want %v", u, got, want)
		}
	}
}
