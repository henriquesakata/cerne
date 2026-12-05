package cli

import (
	"strings"
	"testing"
)

// F-0576 crit. 7: a similar item is named with its note, and the listing ends
// with the take command template.
func TestNoteHarvestShowsSimilarAndTheTakeTemplate(t *testing.T) {
	projDir, _, _ := setupProject(t)
	mem := harvestMem(t)
	if out, err := execCerne(t, "note", "new", "Gitea token scope", "--facet", "infra", "--gist", "scope it right", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := execCerne(t, "note", "harvest", "--from", mem, "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"similar to N-0001: Gitea token scope - scope it right", "same fact: cerne note errata N-0001", "not worth bringing: --leave <file>", "a different fact: --take <file> --force", "--take <file> --facet <facet> --component <component> --gist"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

// F-0576 crit. 3: a take without tags or gist says how to add them, as note new does.
func TestNoteHarvestTakeNudgesForTagsAndGist(t *testing.T) {
	projDir, _, _ := setupProject(t)
	mem := harvestMem(t)
	out, err := execCerne(t, "note", "harvest", "--from", mem, "--take", "gitea.md", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"cerne note retag N-0001 --facet", "cerne note gist N-0001", "cerne tags"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	out, err = execCerne(t, "note", "harvest", "--from", mem, "--take", "me.md", "--force", "--facet", "infra", "--component", "x", "--gist", "one line", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "retag") || strings.Contains(out, "note gist") {
		t.Errorf("a fully tagged take must not nudge:\n%s", out)
	}
}
