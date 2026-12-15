package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0620 crit. 1, 2, 3, 4: idea edit rewrites title and body, refuses a bad
// title, says nothing changed, and refuses a closed idea naming the state.
func TestIdeaEdit(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	ideaCmd(t, projDir, "new", "old title", "--file", writeTemp(t, "old body"))
	out := ideaCmd(t, projDir, "edit", "I-0001", "--title", "new title", "--file", writeTemp(t, "new body"))
	if !strings.Contains(out, "old title") || !strings.Contains(out, "new title") || !strings.Contains(out, "body replaced") {
		t.Fatalf("output does not show the change:\n%s", out)
	}
	if i, _ := store.LoadIdea(repoDir, "I-0001"); i.Title != "new title" || i.Body != "new body" {
		t.Fatalf("idea = %+v", i)
	}
	if out := ideaCmd(t, projDir, "edit", "I-0001", "--title", "new title", "--file", writeTemp(t, "new body")); !strings.Contains(out, "nothing changed") {
		t.Fatalf("unchanged output = %q", out)
	}
	if _, err := execCerne(t, "idea", "edit", "I-0001", "--title", "a\nb", "--dir", projDir); err == nil {
		t.Fatal("a multi-line title must be refused")
	}
	if _, err := execCerne(t, "idea", "edit", "I-0001", "--title", " ", "--dir", projDir); err == nil {
		t.Fatal("a blank title must be refused")
	}
	if _, err := execCerne(t, "idea", "edit", "I-0001", "--dir", projDir); err == nil {
		t.Fatal("edit with nothing to change is a usage error")
	}
	ideaCmd(t, projDir, "drop", "I-0001", "--reason", "x")
	if out, err := execCerne(t, "idea", "edit", "I-0001", "--title", "z", "--dir", projDir); err == nil || !strings.Contains(err.Error(), "dropped") {
		t.Fatalf("closed edit err = %v\n%s", err, out)
	}
}

// F-0620 crit. 5: idea restore.
func TestIdeaRestore(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	ideaCmd(t, projDir, "new", "a")
	if _, err := execCerne(t, "idea", "restore", "I-0001", "--dir", projDir); err == nil {
		t.Fatal("restoring an active idea must be refused")
	}
	ideaCmd(t, projDir, "drop", "I-0001", "--reason", "x")
	ideaCmd(t, projDir, "restore", "I-0001")
	if i, _ := store.LoadIdea(repoDir, "I-0001"); i.State != domain.IdeaActive || i.Reason != "" || i.ClosedAt != nil {
		t.Fatalf("idea = %+v", i)
	}
}
