package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// pinMatrixProject is a git project on its pin branch with autocommit_lock on
// and a clean tree (F-0645 crit. 7, 8).
func pinMatrixProject(t *testing.T) string {
	t.Helper()
	projDir, _, _ := setupProject(t)
	gitProjectOnBranch(t, projDir, "main")
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PinBranch = "main"
	cfg.AutocommitLock = true
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
	// Session/harness files are gitignored in a real project; keep them out of
	// the status this matrix asserts on.
	if err := os.WriteFile(filepath.Join(projDir, ".gitignore"), []byte(".docs/\n.claude/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, projDir, "add", ".cernerc", ".gitignore")
	runGit(t, projDir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "wire pin")
	return projDir
}

func pinCommits(t *testing.T, projDir string) int {
	t.Helper()
	out := runGit(t, projDir, "log", "--format=%s")
	return strings.Count(out, "chore(docs): pin docs.lock")
}

// F-0645 crit. 7: none of the operational commands leaves a pin commit or a
// dirty tree.
func TestPinMatrixOperationalCommands(t *testing.T) {
	projDir := pinMatrixProject(t)
	// One document write first, so the lock holds a real snapshot.
	if out, err := execCerne(t, "note", "new", "Seed note", "--dir", projDir); err != nil {
		t.Fatalf("note new: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "feature", "new", "Boletos", "--context", "ctx de teste", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	base := pinCommits(t, projDir)
	brief := filepath.Join(t.TempDir(), "brief.md")
	if err := os.WriteFile(brief, []byte("Where it stopped and why.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	steps := [][]string{
		{"work", "start", "Revisar o modulo de boletos"},
		{"work", "start", "Migrar a fila de pagamentos"},
		{"work", "log", "W-0001", "decided to keep the parser"},
		{"work", "handoff", "W-0001", "--next", "run the parser tests", "--file", brief},
		{"handoff", "take", "HO-0001"},
		{"work", "handoff", "W-0002", "--next", "finish the queue", "--file", brief},
		{"handoff", "cancel", "HO-0002", "--reason", "not needed"},
		{"work", "done", "W-0002"},
		{"work", "abandon", "W-0003", "--reason", "superseded"},
		{"idea", "new", "Cache the index warm-up"},
		{"idea", "drop", "I-0001", "--reason", "no longer wanted"},
		{"pending", "new", "Clean the old fixtures", "--from", "F-0001"},
		{"pending", "drop", "P-0001", "--reason", "done elsewhere"},
	}
	for _, s := range steps {
		if out, err := execCerne(t, append(s, "--dir", projDir)...); err != nil {
			t.Fatalf("cerne %s: %v\n%s", strings.Join(s, " "), err, out)
		}
		if got := pinCommits(t, projDir); got != base {
			t.Fatalf("cerne %s: pin commits = %d, want %d", strings.Join(s, " "), got, base)
		}
		if st := runGit(t, projDir, "status", "--porcelain"); strings.TrimSpace(st) != "" {
			t.Fatalf("cerne %s left the tree dirty:\n%s", strings.Join(s, " "), st)
		}
	}
}

// F-0645 crit. 8: a document write is exactly one pin commit.
func TestPinMatrixDocumentCommands(t *testing.T) {
	projDir := pinMatrixProject(t)
	steps := [][]string{
		{"note", "new", "First note"},
		{"decision", "new", "Use a queue"},
		{"feature", "new", "Boletos", "--context", "ctx de teste"},
	}
	for _, s := range steps {
		before := pinCommits(t, projDir)
		if out, err := execCerne(t, append(s, "--dir", projDir)...); err != nil {
			t.Fatalf("cerne %s: %v\n%s", strings.Join(s, " "), err, out)
		}
		if got := pinCommits(t, projDir); got != before+1 {
			t.Fatalf("cerne %s: pin commits = %d, want %d", strings.Join(s, " "), got, before+1)
		}
	}
}
