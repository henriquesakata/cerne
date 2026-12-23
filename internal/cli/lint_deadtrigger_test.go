package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0727 crit. 1, 3, 6: 'cerne lint' names the note and the caveat whose edit:
// trigger matches no versioned file, with the command, and still exits 0.
func TestLintWarnsDeadTrigger(t *testing.T) {
	projDir, _, _ := setupProject(t)
	if err := os.WriteFile(filepath.Join(projDir, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, projDir, "init", "-q")
	gitRun(t, projDir, "add", "a.go")
	if out, err := execCerne(t, "note", "new", "Loader is lazy", "--when", "edit:old/**", "--when", "edit:a.go", "--facet", "code", "--dir", projDir); err != nil {
		t.Fatalf("note new: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "caveat", "new", "Do not sync", "--gist", "do not sync", "--until", inDays(7), "--when", "edit:gone.go", "--dir", projDir); err != nil {
		t.Fatalf("caveat new: %v\n%s", err, out)
	}

	out, err := execCerne(t, "lint", "--dir", projDir)
	if err != nil {
		t.Fatalf("an advisory must not fail the lint: %v\n%s", err, out)
	}
	for _, want := range []string{"DEAD-TRIGGER (2) (warning)", "N-0001: trigger 'edit:old/**'", "cerne note when N-0001 'edit:a.go' 'edit:<path>'", "CV-0001: trigger 'edit:gone.go'"} {
		if !strings.Contains(out, want) {
			t.Errorf("lint lacks %q:\n%s", want, out)
		}
	}
	// the command the finding quotes runs as printed, the placeholder filled
	if out, err := execCerne(t, "note", "when", "N-0001", "edit:a.go", "--dir", projDir); err != nil {
		t.Fatalf("note when: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "caveat", "drop", "CV-0001", "--reason", "dead edit: trigger, registered again", "--dir", projDir); err != nil {
		t.Fatalf("caveat drop: %v\n%s", err, out)
	}
	out, err = execCerne(t, "lint", "--dir", projDir)
	if err != nil || strings.Contains(out, "DEAD-TRIGGER") {
		t.Fatalf("after the fixes: %v\n%s", err, out)
	}
}
