package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0734 crit. 1, 5, 6: from the request to the runbook, in an isolated project;
// the runbook it writes raises no lint about the note it replaced.
func TestDreamNotes_ARunbookFromRequestToAccept(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation", "Tag, push, check the release.")
	t.Setenv("CERNE_ACTOR", "")
	informsRetired(t, projDir, repoDir)
	if out, err := execCerne(t, "dream", "--notes", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var body strings.Builder
	for _, h := range doclang.Sections(doclang.Runbook, store.DocsLanguage(repoDir)) {
		body.WriteString("## " + h + "\n\nS1. a\nS2. b\nS3. c\n\n")
	}
	answer, err := json.Marshal([]map[string]any{{"kind": "runbook", "target": "N-0001", "title": "Cut a release", "text": body.String(), "removed": []string{}, "reason": "steps"}})
	if err != nil {
		t.Fatal(err)
	}
	writeDreamNotesAnswer(t, projDir, "1", string(answer))
	if out, err := execCerne(t, "dream", "--notes", "--ingest", "--dir", projDir); err != nil || !strings.Contains(out, "Queued 1 proposal(s)") {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil || !strings.Contains(out, "the note becomes a runbook") || !strings.Contains(out, "S3. c") {
		t.Fatalf("pending: %v\n%s", err, out)
	}
	out, err = execCerne(t, "dream", "accept", "1", "--dir", projDir)
	if err != nil || !strings.Contains(out, "created the runbook RB-0001; N-0001 left and points at it") {
		t.Fatalf("accept: %v\n%s", err, out)
	}
	out, _ = execCerne(t, "lint", "--dir", projDir)
	if strings.Contains(out, "RB-0001.md") {
		t.Errorf("lint flags the runbook:\n%s", out)
	}
}

// informsRetired links the first note to a decision that another one replaced.
func informsRetired(t *testing.T, projDir, repoDir string) {
	t.Helper()
	for _, args := range [][]string{
		{"decision", "new", "Releases by hand"},
		{"decision", "new", "Ships go through the pipeline"},
		{"note", "link", "N-0001", "--informs", "D-0001"},
		{"decision", "supersede", "D-0001", "--by", "D-0002", "--reason", "changed"},
	} {
		if out, err := execCerne(t, append(args, "--dir", projDir)...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
}
