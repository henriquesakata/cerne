package app

import (
	"os"
	"path/filepath"
	"testing"
)

// memFixture writes a memory folder: file name -> content.
func memFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const memIndex = "# Memory\n\n- [Gitea token scope](gitea.md) — the PR token\n- [Who I am](me.md) — personal\n"

func memItems(t *testing.T, repoDir, cache, mem string) map[string]HarvestItem {
	t.Helper()
	items, err := ListHarvest(repoDir, cache, mem)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]HarvestItem{}
	for _, it := range items {
		m[it.File] = it
	}
	return m
}

// F-0576 crit. 1, 2, 7
func TestHarvestTriage(t *testing.T) {
	home, _ := os.UserHomeDir()
	repoDir, projDir, _ := newFeatureBackend(t)
	if _, err := CreateNote(repoDir, projDir, "Gitea token scope", "corpo real da nota", nil, nil, nil, nil, "", nil, false, false); err != nil {
		t.Fatal(err)
	}
	mem := memFixture(t, map[string]string{
		"MEMORY.md":  memIndex,
		"gitea.md":   "---\nname: gitea\ndescription: d1\ntype: project\n---\nThe PR token needs repository scope.\n",
		"ref.md":     "---\ndescription: Registry docs\nmetadata:\n  type: reference\n---\nSee the registry page.\n~/notes are fine.\n",
		"me.md":      "---\ntype: user\n---\nI like terse answers.\n",
		"fb.md":      "---\ntype: feedback\n---\nDo not mock the db.\n",
		"untyped.md": "no header at all\n",
		"weird.md":   "---\ntype: gizmo\n---\nx\n",
		"home.md":    "---\ntype: project\n---\nfirst\nrun " + home + "/bin/tool now\n",
		"users.md":   "---\ntype: project\n---\nsee /Users/zed/proj/x\n",
		"linux.md":   "---\ntype: reference\n---\nsee /home/zed/proj\n",
		"win.md":     "---\ntype: project\n---\nopen C:\\work\\x\n",
		"notes.txt":  "not an item",
	})
	got := memItems(t, repoDir, t.TempDir(), mem)
	if len(got) != 10 {
		t.Fatalf("items = %d, want 10 (MEMORY.md and non-md excluded)", len(got))
	}
	for file, want := range map[string]string{
		"gitea.md": "similar", "ref.md": "propose", // gitea.md has the title of an active note "me.md": "local", "fb.md": "local",
		"untyped.md": "local", "weird.md": "local",
		"home.md": "machine", "users.md": "machine", "linux.md": "machine", "win.md": "machine",
	} {
		if got[file].Verdict != want {
			t.Errorf("%s verdict = %q, want %q", file, got[file].Verdict, want)
		}
	}
	if g := got["gitea.md"]; g.Title != "Gitea token scope" || g.Body != "The PR token needs repository scope.\n" || g.Type != "project" {
		t.Errorf("gitea item = %+v", g)
	}
	if got["ref.md"].Type != "reference" || got["ref.md"].Title != "Registry docs" {
		t.Errorf("ref item = %+v", got["ref.md"])
	}
	if got["untyped.md"].Title != "untyped" {
		t.Errorf("fallback title = %q", got["untyped.md"].Title)
	}
	if got["home.md"].MachineLine != "run "+home+"/bin/tool now" || got["win.md"].MachineLine != `open C:\work\x` {
		t.Errorf("machine lines = %q / %q", got["home.md"].MachineLine, got["win.md"].MachineLine)
	}
	if s := got["gitea.md"].Similar; len(s) != 1 || s[0].Title != "Gitea token scope" {
		t.Errorf("similar = %+v", s)
	}
	if len(got["ref.md"].Similar) != 0 {
		t.Errorf("ref similar = %+v", got["ref.md"].Similar)
	}
}
