package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// harvestMem writes a memory fixture folder; the machine's real memory is never read.
func harvestMem(t *testing.T) string {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	files := map[string]string{
		"MEMORY.md": "- [Gitea token scope](gitea.md) — x\n",
		"gitea.md":  "---\ntype: project\n---\nThe PR token needs repository scope.\n",
		"me.md":     "---\ntype: user\n---\nI like terse answers.\n",
		"home.md":   "---\ntype: project\n---\nsee /Users/zed/x\n",
	}
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// F-0576 crit. 1, 2
func TestNoteHarvestListsEveryItemAndWritesNothing(t *testing.T) {
	projDir, _, _ := setupProject(t)
	mem := harvestMem(t)
	out, err := execCerne(t, "note", "harvest", "--from", mem, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"gitea.md", "propose", "me.md", "stays local", "home.md", "machine-specific", "see /Users/zed/x"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if list, _ := execCerne(t, "note", "list", "--dir", projDir); strings.Contains(list, "Gitea token scope") {
		t.Fatalf("listing wrote a note:\n%s", list)
	}
	js, err := execCerne(t, "note", "harvest", "--from", mem, "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(js), &items); err != nil || len(items) != 3 || items[0]["file"] == nil || items[0]["verdict"] == nil {
		t.Fatalf("json: %v\n%s", err, js)
	}
}

// F-0576 crit. 3, 4
func TestNoteHarvestTakeAndLeave(t *testing.T) {
	projDir, _, _ := setupProject(t)
	mem := harvestMem(t)
	out, err := execCerne(t, "note", "harvest", "--from", mem, "--take", "gitea.md", "--facet", "infra", "--component", "gitea", "--gist", "scope it", "--dir", projDir)
	if err != nil || !strings.Contains(out, "N-0001") {
		t.Fatalf("take: %v\n%s", err, out)
	}
	if list, _ := execCerne(t, "note", "list", "--dir", projDir); !strings.Contains(list, "Gitea token scope") {
		t.Fatalf("note missing:\n%s", list)
	}
	if out, _ := execCerne(t, "note", "harvest", "--from", mem, "--dir", projDir); !strings.Contains(out, "harvested (N-0001)") {
		t.Fatalf("not remembered:\n%s", out)
	}
	for _, f := range []string{"me.md", "home.md"} {
		out, err := execCerne(t, "note", "harvest", "--from", mem, "--take", f, "--dir", projDir)
		if err == nil || !strings.Contains(err.Error(), "--force") {
			t.Fatalf("%s must be refused with the way out: %v\n%s", f, err, out)
		}
	}
	if _, err := execCerne(t, "note", "harvest", "--from", mem, "--take", "me.md", "--force", "--dir", projDir); err != nil {
		t.Fatalf("forced: %v", err)
	}
	if _, err := execCerne(t, "note", "harvest", "--from", mem, "--leave", "home.md", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	if out, _ := execCerne(t, "note", "harvest", "--from", mem, "--dir", projDir); !strings.Contains(out, "left local") {
		t.Fatalf("leave not remembered:\n%s", out)
	}
}

// F-0576 crit. 3
func TestNoteHarvestRefusesBadFlags(t *testing.T) {
	projDir, _, _ := setupProject(t)
	mem := harvestMem(t)
	for _, args := range [][]string{
		{"--take", "gitea.md", "--leave", "me.md"},
		{"--title", "x"},
		{"--leave", "me.md", "--gist", "x"},
		{"--take", "../gitea.md"},
		{"--leave", "nope.md"},
	} {
		full := append([]string{"note", "harvest", "--from", mem, "--dir", projDir}, args...)
		if out, err := execCerne(t, full...); err == nil {
			t.Errorf("%v accepted:\n%s", args, out)
		}
	}
}
