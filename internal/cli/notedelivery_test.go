package cli

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

func deliveries(t *testing.T, repoDir, id string) int {
	t.Helper()
	return app.NoteDeliveries(filepath.Dir(repoDir))[id].Count
}

// F-0572 crit. 1: the edit gate records the note it showed.
func TestNoteDeliveryEdit(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	startBoundWork(t, projDir, repoDir, "sess-a", "Mexer")
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"t", "run infra/release.sh"}})
	in := editJSON(t, "sess-a", projDir, "infra/release.sh")
	for i := 0; i < 2; i++ { // the second edit shows nothing new and records nothing
		if _, err := execCerneStdin(t, in, "hook", "work-gate"); err != nil {
			t.Fatal(err)
		}
	}
	if n := deliveries(t, repoDir, "N-0001"); n != 1 {
		t.Fatalf("deliveries = %d, want 1", n)
	}
}

// F-0572 crit. 1: the bash trigger records its note.
func TestNoteDeliveryBash(t *testing.T) {
	projDir, repoDir := toolNotesProject(t, []string{"Tag on the merge commit", "bash:git tag"})
	noSSH(t)
	if _, err := execCerneStdin(t, bashJSON(t, "sess-a", projDir, "git tag v1"), "hook", "tool-notes"); err != nil {
		t.Fatal(err)
	}
	if n := deliveries(t, repoDir, "N-0001"); n != 1 {
		t.Fatalf("deliveries = %d, want 1", n)
	}
}

// F-0572 crit. 1: the prompt reminder records its note.
func TestNoteDeliveryPrompt(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedEditNotes(t, repoDir, map[string][2]string{
		"N-0001": {"Webhook do cliente retorna timeout após deploy", "body"},
	})
	if _, err := execCerneStdin(t, promptJSON(t, "sess-a", projDir, promptSymptom), "hook", "prompt-notes"); err != nil {
		t.Fatal(err)
	}
	if n := deliveries(t, repoDir, "N-0001"); n != 1 {
		t.Fatalf("deliveries = %d, want 1", n)
	}
}

// F-0572 crit. 1: the task package (cerne context) and the binding index
// (printTaskIndex) record the notes they list.
func TestNoteDeliveryContext(t *testing.T) {
	projDir := contextProject(t)
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")
	if n := deliveries(t, repoDir, "N-0001"); n != 0 {
		t.Fatalf("before: %d", n)
	}
	if out, err := execCerne(t, "context", "F-0001", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if n := deliveries(t, repoDir, "N-0001"); n != 1 {
		t.Fatalf("after context: %d, want 1", n)
	}
	printTaskIndex(io.Discard, repoDir, "F-0001", "") // what feature start, work start and handoff take print
	if n := deliveries(t, repoDir, "N-0001"); n != 2 {
		t.Fatalf("after the binding index: %d, want 2", n)
	}
}
