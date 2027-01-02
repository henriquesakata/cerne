package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// B-0205: only the board drops the handoff of a working session; a new session
// still reads the HO- in the terminal.
func TestTerminalKeepsTheHandoffOfAWorkingSession(t *testing.T) {
	projDir, repoDir := handoffProject(t) // F-0001, W-0001 and HO-0001
	inState(t, projDir, repoDir, "F-0001", domain.StateApproved)
	now := time.Now().UTC()
	h, err := store.LoadHandoff(repoDir, "HO-0001")
	if err != nil {
		t.Fatal(err)
	}
	h.FromSession, h.CreatedAt = "abcdef12-3456", now.Add(-time.Hour)
	entry := store.LogEntry{Seq: 99, UTC: now.Add(-time.Minute).Format(time.RFC3339), Actor: "owner", RecordedBy: "agent:session-abcdef12", Text: "went on"}
	for _, err := range []error{store.SaveHandoff(repoDir, h), store.SaveLogEntry(repoDir, "W-0001", entry)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gitback.CommitAndPush(repoDir, "the giver goes on"); err != nil {
		t.Fatal(err)
	}
	if screen, err := app.ScreenHandoffs(repoDir, now); err != nil || len(screen) != 0 {
		t.Fatalf("the fixture is a working session: %+v, %v", screen, err)
	}
	for _, args := range [][]string{{"next"}, {"show", "F-0001"}, {"next", "F-0001"}} {
		if out := execCerneOKOut(t, append(args, "--dir", projDir)...); !strings.Contains(out, "HO-0001") {
			t.Errorf("%v lacks the handoff:\n%s", args, out)
		}
	}
}
