package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// reviewed returns the "reviewed:" line of a show output ("" when absent).
func reviewedLine(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "reviewed:") {
			return l
		}
	}
	return ""
}

// F-0578 crit. 1: 'cerne runbook keep' (like note and decision keep) stamps
// the review with the actor, as person or agent.
func TestRunbookKeepStampsReview(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := newRunbook(t, projDir, "Subir o ambiente", 1)

	t.Setenv("CERNE_ACTOR", "human")
	if out, err := execCerne(t, "runbook", "keep", id, "--dir", projDir); err != nil {
		t.Fatalf("runbook keep: %v\n%s", err, out)
	}
	rb, err := store.LoadRunbook(repoDir, id)
	if err != nil || rb.Review == nil || rb.Review.Agent || rb.Review.By != "human" {
		t.Fatalf("runbook = %+v, %v; want a human review", rb.Review, err)
	}
	if _, err := execCerne(t, "runbook", "keep", "RB-9999", "--dir", projDir); err == nil {
		t.Fatal("keep of a missing runbook succeeded")
	}
}

// F-0578 crit. 2: show prints "reviewed: never" until a keep, then the date
// and who, on a note, a runbook and a decision; --json carries the review.
func TestShowPrintsTheReviewLine(t *testing.T) {
	projDir, _, _ := setupProject(t)
	ids := map[string]string{
		"note":     newNote(t, projDir, "Nota a conferir", 1),
		"runbook":  newRunbook(t, projDir, "Runbook a conferir", 1),
		"decision": newDecision(t, projDir, "Decisão a conferir", 1),
	}
	for kind, id := range ids {
		out, err := execCerne(t, "show", id, "--dir", projDir)
		if err != nil || reviewedLine(out) != "reviewed: never" {
			t.Fatalf("%s before keep: %q, %v; want 'reviewed: never'\n%s", kind, reviewedLine(out), err, out)
		}
	}
	t.Setenv("CERNE_ACTOR", "human")
	for kind, id := range ids {
		if out, err := execCerne(t, kind, "keep", id, "--dir", projDir); err != nil {
			t.Fatalf("%s keep: %v\n%s", kind, err, out)
		}
	}
	for kind, id := range ids {
		out, err := execCerne(t, "show", id, "--dir", projDir)
		line := reviewedLine(out)
		if err != nil || !strings.HasSuffix(line, " by person (human)") || strings.Contains(line, "never") {
			t.Fatalf("%s after keep: %q, %v", kind, line, err)
		}
		js, err := execCerne(t, "show", id, "--json", "--dir", projDir)
		var got struct {
			Entity struct {
				Review *store.Review `json:"review"`
			} `json:"entity"`
		}
		if err != nil || json.Unmarshal([]byte(js), &got) != nil || got.Entity.Review == nil || got.Entity.Review.By != "human" {
			t.Fatalf("%s --json review = %+v, %v\n%s", kind, got.Entity.Review, err, js)
		}
	}
	t.Setenv("CERNE_ACTOR", "agent")
	if _, err := execCerne(t, "note", "keep", ids["note"], "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	out, _ := execCerne(t, "show", ids["note"], "--dir", projDir)
	if line := reviewedLine(out); !strings.Contains(line, " by agent (agent:") {
		t.Fatalf("agent keep line = %q, want 'by agent (agent:…)'", line)
	}
}
