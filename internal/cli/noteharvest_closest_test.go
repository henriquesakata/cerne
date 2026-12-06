package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0576 crit. 10: the listing says how many active notes exist and shows, for a
// proposed item, the closest notes the search finds, to compare before --take.
func TestNoteHarvestShowsTheClosestNotes(t *testing.T) {
	projDir, _, _ := setupProject(t)
	mem := harvestMem(t)
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("The pull-request token needs repository scope and nothing else.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "note", "new", "Quarterly rotation of deploy credentials", "--facet", "infra", "--gist", "rotate every quarter", "--file", body, "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := execCerne(t, "note", "harvest", "--from", mem, "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"1 active notes",
		"closest notes - compare before --take:",
		"N-0001: Quarterly rotation of deploy credentials - rotate every quarter",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	js, err := execCerne(t, "note", "harvest", "--from", mem, "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Items []struct {
			File    string           `json:"file"`
			Closest []map[string]any `json:"closest"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(js), &got); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range got.Items {
		if it.File == "gitea.md" && len(it.Closest) == 1 {
			found = true
		}
	}
	if !found {
		t.Errorf("json has no closest for gitea.md:\n%s", js)
	}
}
