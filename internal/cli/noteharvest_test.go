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
	var got struct {
		Dir   string           `json:"dir"`
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(js), &got); err != nil || got.Dir != mem || len(got.Items) != 3 || got.Items[0]["file"] == nil || got.Items[0]["verdict"] == nil {
		t.Fatalf("json: %v\n%s", err, js)
	}
	// the folder read is the first line, and each item shows what it carries
	if !strings.HasPrefix(out, "memory: "+mem+"\n") {
		t.Errorf("first line is not the folder read:\n%s", out)
	}
	if !strings.Contains(out, "    The PR token needs repository scope.") {
		t.Errorf("body lines missing:\n%s", out)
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

// F-0576 crit. 3, 4: each bad call is refused for its own reason.
func TestNoteHarvestRefusesBadFlags(t *testing.T) {
	projDir, _, _ := setupProject(t)
	mem := harvestMem(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--take", "gitea.md", "--leave", "me.md"}, "none of the others can be"},
		{[]string{"--title", "x"}, "--title only goes with --take"},
		{[]string{"--leave", "me.md", "--gist", "x"}, "--gist only goes with --take"},
		{[]string{"--force"}, "--force only goes with --take"},
		{[]string{"--take", "../gitea.md"}, "not an item of the memory folder"},
		{[]string{"--leave", "nope.md"}, "not an item of the memory folder"},
	} {
		full := append([]string{"note", "harvest", "--from", mem, "--dir", projDir}, c.args...)
		out, err := execCerne(t, full...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: err = %v, want %q\n%s", c.args, err, c.want, out)
		}
	}
}

// F-0576 crit. 5: a note whose harvest could not be recorded is still named, and the exit is non-zero.
func TestNoteHarvestRecordFailureExitsNonZeroNamingTheNote(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	mem := harvestMem(t)
	if err := os.Mkdir(filepath.Join(filepath.Dir(repoDir), "noteharvest.ndjson"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "note", "harvest", "--from", mem, "--take", "gitea.md", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "N-0001 created but not remembered") {
		t.Fatalf("err = %v\n%s", err, out)
	}
}

// F-0576 crit. 4, 5: an item already harvested is not taken again, forced or not.
func TestNoteHarvestDoneItemPointsAtErrata(t *testing.T) {
	projDir, _, _ := setupProject(t)
	mem := harvestMem(t)
	if _, err := execCerne(t, "note", "harvest", "--from", mem, "--take", "gitea.md", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	_, err := execCerne(t, "note", "harvest", "--from", mem, "--take", "gitea.md", "--force", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "cerne note errata N-0001") {
		t.Fatalf("err = %v", err)
	}
}
