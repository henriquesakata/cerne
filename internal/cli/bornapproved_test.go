package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// bornContextTask registers an approved parent and, under it, a task with only
// --context, so it is born approved on a seed spec.
func bornContextTask(t *testing.T, gauntlet string) (projDir, repoDir, id string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	setGauntlet(t, projDir, gauntlet)
	parent := humanCard(t, projDir, "feature", "Parent of a task", reviewedSpecBody)
	mustExec(t, projDir, "feature", "approve", parent)
	out, err := execCerne(t, "task", "new", "Shrink the logo", "--parent", parent, "--context", "The logo is too big.", "--on-behalf", "please", "--dir", projDir)
	if err != nil {
		t.Fatalf("task new: %v\n%s", err, out)
	}
	return projDir, repoDir, "T-0001"
}

// pushSpec rewrites the card's spec in .docs/ and pushes it.
func pushSpec(t *testing.T, projDir, id string, edit func(string) string) {
	t.Helper()
	mustExec(t, projDir, "pull")
	files, err := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", id+"-*", "spec.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("spec of %s in .docs: %v, %v", id, files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(files[0], []byte(edit(string(data))), 0o644); err != nil {
		t.Fatal(err)
	}
	mustExec(t, projDir, "push")
}

func filled(extra string) func(string) string {
	return func(string) string { return "---\ncerne_id: T-0001\n---\n\n" + reviewedSpecBody + extra }
}

func keptCopy(repoDir, id string) []byte {
	data, _ := os.ReadFile(store.ApprovedSpecPath(repoDir, id))
	return data
}

// B-0192: the spec --context seeds in a task is not its approved version; the
// first write after it is, and the one after that stales the approval.
func TestTaskBornFromContextTakesTheFillAsApproved(t *testing.T) {
	for _, gauntlet := range []string{"", "off"} {
		t.Run("gauntlet "+gauntlet, func(t *testing.T) {
			projDir, repoDir, id := bornContextTask(t, gauntlet)
			if got := keptCopy(repoDir, id); got != nil {
				t.Fatalf("seed kept as approved:\n%s", got)
			}
			// Line endings and frontmatter are not text: the seed stays the seed.
			pushSpec(t, projDir, id, func(s string) string {
				s = strings.Replace(s, "---\n", "---\ntype: task\n", 1)
				return strings.ReplaceAll(s, "\n", "\r\n")
			})
			if got := keptCopy(repoDir, id); got != nil {
				t.Fatalf("a rewrapped seed kept as approved:\n%s", got)
			}
			pushSpec(t, projDir, id, filled(""))
			if got := keptCopy(repoDir, id); !bytes.Contains(got, []byte("Algo real")) {
				t.Fatalf("the fill kept no copy: %q", got)
			}
			if out, err := execCerne(t, "feature", "start", id, "--dir", projDir); err != nil {
				t.Fatalf("start after the fill: %v\n%s", err, out)
			}
		})
		t.Run("changed again, gauntlet "+gauntlet, func(t *testing.T) {
			projDir, _, id := bornContextTask(t, gauntlet)
			pushSpec(t, projDir, id, filled(""))
			pushSpec(t, projDir, id, filled("\nNew scope.\n"))
			out, err := execCerne(t, "feature", "start", id, "--dir", projDir)
			if err == nil || !strings.Contains(err.Error(), "spec changed since approval") {
				t.Fatalf("start = %v\n%s", err, out)
			}
		})
	}
}

// B-0192: a task started on the seed is judged by the spec that fills it.
func TestTaskStartedOnTheSeedIsJudgedByTheFill(t *testing.T) {
	projDir, repoDir, id := bornContextTask(t, "off")
	mustExec(t, projDir, "feature", "start", id)
	spec := lightSpec(id, "leve", waivedBarLine)
	mustExec(t, projDir, "feature", "amend", id, "--doc", "spec", "--file", writeBodyFile(t, spec), "--reason", "fill")
	if !lint.LightCard(repoDir, id) {
		t.Fatalf("not light; approved copy:\n%s", keptCopy(repoDir, id))
	}
}

// B-0192: approve --check still lists what a card born approved lacks, and
// says nothing untrue about its approval.
func TestApproveCheckOfACardBornApproved(t *testing.T) {
	projDir, _, _ := setupProject(t)
	mustExec(t, projDir, "bug", "new", "Salvar quebra", "--context", "O salvar falha", "--level", "leve", "--on-behalf", "please")
	out, err := execCerne(t, "feature", "approve", "B-0001", "--check", "--dir", projDir)
	if err == nil || !strings.Contains(out, "untagged") {
		t.Fatalf("check of an incomplete card: %v\n%s", err, out)
	}
	mustExec(t, projDir, "feature", "retag", "B-0001", "--facet", "code", "--component", "store")
	out, err = execCerne(t, "feature", "approve", "B-0001", "--check", "--dir", projDir)
	if err != nil {
		t.Fatalf("check of a complete card: %v\n%s", err, out)
	}
	for _, untrue := range []string{"No approved version", "cerne feature approve B-0001"} {
		if strings.Contains(out, untrue) {
			t.Errorf("check says %q of an approved card:\n%s", untrue, out)
		}
	}
	// The approve itself still has nothing to renew.
	if out, err := execCerne(t, "feature", "approve", "B-0001", "--dir", projDir); !errors.Is(err, app.ErrNothingToReapprove) {
		t.Errorf("approve: %v\n%s", err, out)
	}
}
