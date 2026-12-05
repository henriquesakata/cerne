package app

import "testing"

// F-0576 crit. 2: what is a path of this machine, and what is not.
func TestHarvestMachineLine(t *testing.T) {
	hits := []string{
		"/Users/zed/proj", "/Users/zed", "see /home/zed/x", "ends at /home/zed.", "/root/.ssh/id",
		`\\fileserver\share\x`, `C:\work`, "D:/work", "-Users-zed-dev-cerne", "-home-zed-proj",
		"PATH=/Users/zed/bin", "(/Users/zed)", "/home/zed",
		"/mnt/c/Users/bob/acme/", "file:///Users/bob/acme/index.html", `c:\users\bob\acme`, "/Users/Shared/x",
	}
	misses := []string{
		"https://github.com/home/x/", "http://host/Users/zed/", "/Users/<name>/x", "/home/{id}/x", "/home/:id",
		"/Users/$USER/x", "~/notes", "$HOME/bin", `printf 'a:\n'`, "see a:/b", "-Users-<name>-x", "/Users/",
		"/etc/home/x", "ID:/foo", "no path at all",
		"/home/runner/work/repo/repo", "/home/node/app", "/Users/runner/work/x",
	}
	for _, h := range hits {
		if got := machineLine("first\n"+h+"\nlast", "/nowhere/home"); got != h {
			t.Errorf("hit %q: got %q", h, got)
		}
	}
	for _, m := range misses {
		if got := machineLine("first\n"+m+"\nlast", "/nowhere/home"); got != "" {
			t.Errorf("non-hit %q matched as %q", m, got)
		}
	}
	if got := machineLine("a\nopen /srv/me/x here\n", "/srv/me"); got != "open /srv/me/x here" {
		t.Errorf("home dir: %q", got)
	}
}

// F-0576 crit. 2: the title goes into the backend too (commit message), so it is scanned.
func TestHarvestMachinePathInTheTitle(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	mem := memFixture(t, map[string]string{
		"MEMORY.md": "- [Fix in /Users/zed/proj](a.md) — x\n",
		"a.md":      "---\ntype: project\n---\nclean body\n",
	})
	it := memItems(t, repoDir, t.TempDir(), mem)["a.md"]
	if it.Verdict != "machine" || it.MachineLine != "Fix in /Users/zed/proj" {
		t.Fatalf("item = %+v", it)
	}
}
