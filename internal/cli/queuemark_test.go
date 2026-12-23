package cli

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// approvedCards is a project with approved cards F-0042 and F-0043.
func approvedCards(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, time.UTC)
	for _, id := range []string{"F-0042", "F-0043"} {
		if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "coisa", State: domain.StateApproved, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatalf("SaveFeature: %v", err)
		}
	}
	commitBackend(t, repoDir)
	return projDir, repoDir
}

func queueMark(t *testing.T, projDir, title, ref string) {
	t.Helper()
	if out, err := execCerne(t, "work", "start", title, "--ref", ref, "--force", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
}

// B-0159: the Stop reminder never tells the session to close the work that
// holds an approved card in the queue.
func TestStopCloseoutKeepsTheQueueMarkOfAnApprovedCard(t *testing.T) {
	projDir, repoDir := approvedCards(t)
	queueMark(t, projDir, "Implement the first thing next", "F-0042,F-0043")
	if err := app.BindSession(filepath.Dir(repoDir), "sess-queue", "W-0001"); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"session_id": "sess-queue", "cwd": projDir})
	out, err := execCerneStdin(t, string(b), "hook", "stop-check")
	if err != nil {
		t.Fatalf("hook stop-check: %v\n%s", err, out)
	}
	var env stopContext
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("not a Stop envelope: %q, %v", out, err)
	}
	ctx := env.HookSpecificOutput.AdditionalContext
	for _, want := range []string{"W-0001 is still active as this turn ends", "F-0042, F-0043", "`cerne feature start`",
		"cerne work handoff W-0001", "cerne work abandon W-0001"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("reminder lacks %q:\n%s", want, ctx)
		}
	}
	if strings.Contains(ctx, "cerne work done") {
		t.Errorf("reminder tells to close the queue mark:\n%s", ctx)
	}
}

// B-0159: closing the last active work of an approved card says the card shows
// as free again and how to mark it; the close still happens.
func TestWorkDoneWarnsWhenAnApprovedCardLosesItsMark(t *testing.T) {
	projDir, repoDir := approvedCards(t)
	queueMark(t, projDir, "Plan the first thing", "F-0042")
	queueMark(t, projDir, "Review the first thing", "F-0042")
	// Another queued card under the title the warning prints: the duplicate
	// guard must not refuse it.
	queueMark(t, projDir, "Implement F-0043 next", "F-0043")

	out, err := execCerne(t, "work", "done", "W-0001", "--note", "ok", "--dir", projDir)
	if err != nil {
		t.Fatalf("work done: %v\n%s", err, out)
	}
	if strings.Contains(out, "shows as free") {
		t.Fatalf("warned while another work holds the card:\n%s", out)
	}

	out, err = execCerne(t, "work", "done", "W-0002", "--note", "ok", "--dir", projDir)
	if err != nil {
		t.Fatalf("work done: %v\n%s", err, out)
	}
	if !strings.Contains(out, "F-0042 is approved") || !strings.Contains(out, "shows as free") {
		t.Fatalf("no warning:\n%s", out)
	}
	if w, err := store.LoadWork(repoDir, "W-0002"); err != nil || w.State != domain.WorkDone {
		t.Fatalf("W-0002 = %+v, %v; want done", w, err)
	}
	// The command it prints runs as printed and marks the card again.
	m := regexp.MustCompile(`cerne work start "([^"]+)" --ref (\S+?)'`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no runnable command:\n%s", out)
	}
	if out, err := execCerne(t, "work", "start", m[1], "--ref", m[2], "--dir", projDir); err != nil {
		t.Fatalf("printed command: %v\n%s", err, out)
	}
}
