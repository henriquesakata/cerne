package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func parentCheckProject(t *testing.T) (projDir, repoDir string) {
	projDir, _, repoDir = setupProject(t)
	seedCard(t, repoDir, store.Feature{ID: "E-0001", State: domain.StateInDevelopment}, realDoc("E-0001", "Épico."))
	seedCard(t, repoDir, store.Feature{ID: "E-0002", State: domain.StateCandidate}, realDoc("E-0002", "Outro épico."))
	seedCard(t, repoDir, store.Feature{ID: "E-0003", State: domain.StateApproved}, realDoc("E-0003", "Épico aprovado."))
	seedCard(t, repoDir, store.Feature{ID: "B-0001", State: domain.StateCandidate}, realDoc("B-0001", "Falha."))
	return projDir, repoDir
}

// F-0695 crit. 1: a parent gets the birth's hint and nothing is written nor any
// id spent. F-0804 crit. 6 gave the candidate parent one too; only a candidate
// bug, which takes no task, has none.
func TestSpecCheckParentHintsTask(t *testing.T) {
	projDir, repoDir := parentCheckProject(t)
	idBefore, _ := store.NextID(repoDir, "F")
	treeBefore := treeHash(t, repoDir)
	for _, c := range []struct{ parent, want string }{
		{"E-0001", "E-0001 is already in_development: 'cerne task new \"<title>\" --parent E-0001' creates a task born approved"},
		{"E-0003", "E-0003 is already approved: 'cerne task new"},
		{"E-0002", "E-0002 is a candidate: 'cerne task new"},
	} {
		out, err := execCerne(t, "spec", "check", "--file", titleSpec(t), "--parent", c.parent, "--dir", projDir)
		if err != nil || !strings.Contains(out, "Hint: "+c.want) {
			t.Fatalf("%s: %v\n%s", c.parent, err, out)
		}
	}
	out, err := execCerne(t, "spec", "check", "--file", titleSpec(t), "--parent", "B-0001", "--dir", projDir)
	if err != nil || strings.Contains(out, "cerne task new") {
		t.Fatalf("a candidate bug parent gets no hint: %v\n%s", err, out)
	}
	if idAfter, _ := store.NextID(repoDir, "F"); idAfter != idBefore || treeHash(t, repoDir) != treeBefore {
		t.Fatalf("the check changed the backend: id %s->%s", idBefore, idAfter)
	}
}

// F-0695 crit. 2: an unknown parent is an error.
func TestSpecCheckParentUnknown(t *testing.T) {
	projDir, _ := parentCheckProject(t)
	out, err := execCerne(t, "spec", "check", "--file", titleSpec(t), "--parent", "E-0099", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error()+out, "E-0099") {
		t.Fatalf("want an error naming E-0099: %v\n%s", err, out)
	}
}

// F-0695 crit. 3: --json carries the hint in parent_hint; without --parent
// the array is unchanged.
func TestSpecCheckParentJSON(t *testing.T) {
	projDir, _ := parentCheckProject(t)
	out, err := execCerne(t, "spec", "check", "--file", titleSpec(t), "--parent", "E-0001", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("not an object: %v\n%s", err, out)
	}
	if h, _ := m["parent_hint"].(string); !strings.Contains(h, "creates a task born approved") {
		t.Fatalf("parent_hint missing: %s", out)
	}
	if _, ok := m["issues"]; !ok {
		t.Fatalf("issues missing: %s", out)
	}
	// The shape follows the flag, not the parent's state: a candidate bug parent
	// still gets the object, with an empty parent_hint.
	out, err = execCerne(t, "spec", "check", "--file", titleSpec(t), "--parent", "B-0001", "--json", "--dir", projDir)
	m = nil
	if err != nil || json.Unmarshal([]byte(out), &m) != nil {
		t.Fatalf("candidate bug parent: not an object: %v\n%s", err, out)
	}
	if h, ok := m["parent_hint"].(string); !ok || h != "" {
		t.Fatalf("candidate bug parent: want an empty parent_hint: %s", out)
	}
	out, _ = execCerne(t, "spec", "check", "--file", titleSpec(t), "--json", "--dir", projDir)
	if !strings.HasPrefix(out, "[") {
		t.Fatalf("without --parent the JSON stays an array: %s", out)
	}
}
