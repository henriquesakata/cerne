package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// saveMap writes entities straight into the backend clone and pushes them.
func saveMap(t *testing.T, repoDir string, save ...func(now time.Time) error) {
	t.Helper()
	now := time.Now().UTC()
	for _, s := range save {
		if err := s(now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed live map"); err != nil {
		t.Fatalf("CommitAndPush: %v", err)
	}
}

func saveCards(repoDir string, features ...store.Feature) func(time.Time) error {
	return func(now time.Time) error {
		for _, f := range features {
			f.CreatedAt, f.UpdatedAt = now, now
			if err := store.SaveFeature(repoDir, f); err != nil {
				return err
			}
		}
		return nil
	}
}

// seedLiveMap has one card in each state, plus knowledge, two references (one
// obsolete), one research and two caveats (one done).
func seedLiveMap(t *testing.T, repoDir string) {
	t.Helper()
	saveMap(t, repoDir,
		saveCards(repoDir,
			store.Feature{ID: "F-0001", Title: "Card candidate", State: domain.StateCandidate},
			store.Feature{ID: "F-0002", Title: "Card approved", State: domain.StateApproved},
			store.Feature{ID: "F-0003", Title: "Card developing", State: domain.StateInDevelopment},
			store.Feature{ID: "F-0004", Title: "Card ready", State: domain.StateImplemented},
			store.Feature{ID: "F-0005", Title: "Card done", State: domain.StateDone},
			store.Feature{ID: "F-0006", Title: "Card done too", State: domain.StateDone},
			store.Feature{ID: "F-0007", Title: "Card superseded", State: domain.StateSuperseded, SupersededBy: "F-0004"},
		),
		func(now time.Time) error {
			return store.SaveDecision(repoDir, store.Decision{ID: "D-0001", Title: "Live decision", State: domain.DecisionActive, CreatedAt: now, UpdatedAt: now})
		},
		func(now time.Time) error {
			return store.SaveRunbook(repoDir, store.Runbook{ID: "RB-0001", Title: "Live runbook", State: domain.RunbookActive, CreatedAt: now, UpdatedAt: now})
		},
		func(now time.Time) error {
			return store.SaveNote(repoDir, store.Note{ID: "N-0001", Title: "Live note", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now})
		},
		func(now time.Time) error {
			return store.SaveReference(repoDir, store.Reference{ID: "R-0001", Title: "Current source", State: domain.ReferenceCurrent, CreatedAt: now, UpdatedAt: now})
		},
		func(now time.Time) error {
			return store.SaveReference(repoDir, store.Reference{ID: "R-0002", Title: "Obsolete source", State: domain.ReferenceObsolete, CreatedAt: now, UpdatedAt: now})
		},
		func(now time.Time) error {
			return store.SaveResearch(repoDir, store.Research{ID: "Q-0001", Title: "Which queue", CreatedAt: now})
		},
		func(now time.Time) error {
			return store.SaveCaveat(repoDir, store.Caveat{ID: "CV-0001", Title: "Live warning", State: domain.CaveatActive})
		},
		func(now time.Time) error {
			return store.SaveCaveat(repoDir, store.Caveat{ID: "CV-0002", Title: "Old warning", State: domain.CaveatResolved})
		},
	)
}

// seedAllDone has two done cards and nothing else.
func seedAllDone(t *testing.T, repoDir string) {
	t.Helper()
	saveMap(t, repoDir, saveCards(repoDir,
		store.Feature{ID: "F-0001", Title: "Card done", State: domain.StateDone},
		store.Feature{ID: "F-0002", Title: "Card done too", State: domain.StateDone},
	))
}

func runOK(t *testing.T, args ...string) string {
	t.Helper()
	out, err := execCerne(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

func wantText(t *testing.T, out string, want, banned []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q:\n%s", w, out)
		}
	}
	for _, b := range banned {
		if strings.Contains(out, b) {
			t.Errorf("leaks %q:\n%s", b, out)
		}
	}
}

// F-0744 crit. 1, 2, 3
func TestBriefListsWhatIsLive(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedLiveMap(t, repoDir)

	wantText(t, runOK(t, "brief", "--dir", projDir), []string{
		"FEATURES (4)", "F-0001", "F-0002", "F-0003", "F-0004  implemented",
		"  2 done, not listed: cerne feature list --state done\n",
		"D-0001", "RB-0001", "N-0001", "CV-0001",
		"REFERENCES (1), not listed: cerne reference list\n",
		"RESEARCH (1), not listed: cerne research list\n",
		"Total: 8 entity(ies)\nEverything, history included: cerne brief --all\n",
	}, []string{"Card done", "F-0007", "R-0001", "R-0002", "Q-0001", "CV-0002"})
}

// F-0744 crit. 5
func TestBriefAllListsEverything(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedLiveMap(t, repoDir)

	wantText(t, runOK(t, "brief", "--all", "--dir", projDir), []string{
		"FEATURES (7)", "F-0005", "F-0006", "F-0007", "R-0001", "R-0002", "Q-0001", "CV-0002",
	}, []string{"not listed", "Everything, history included"})
}

// F-0744 crit. 7
func TestBriefJSONCounts(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedLiveMap(t, repoDir)

	for _, c := range []struct {
		flags                []string
		features, references int
		research             int
	}{
		{nil, 4, 0, 0},
		{[]string{"--all"}, 7, 2, 1},
	} {
		var d struct {
			Features, References, Research []briefItem
			Counts                         map[string]int
		}
		out := runOK(t, append([]string{"brief", "--json", "--dir", projDir}, c.flags...)...)
		if err := json.Unmarshal([]byte(out), &d); err != nil {
			t.Fatalf("%v: %v\n%s", c.flags, err, out)
		}
		if len(d.Features) != c.features || len(d.References) != c.references || len(d.Research) != c.research {
			t.Errorf("%v: features=%d references=%d research=%d\n%s", c.flags, len(d.Features), len(d.References), len(d.Research), out)
		}
		if d.Counts["done"] != 2 || d.Counts["references"] != 1 || d.Counts["research"] != 1 {
			t.Errorf("%v: counts = %v", c.flags, d.Counts)
		}
	}
}

// F-0744 crit. 8
func TestBriefAllDoneAndEmpty(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	wantText(t, runOK(t, "brief", "--dir", projDir),
		[]string{"Empty project. Create the first entity with 'cerne feature new'."}, []string{"--all"})

	seedAllDone(t, repoDir)
	wantText(t, runOK(t, "brief", "--dir", projDir), []string{
		"FEATURES (0)\n  No open card: all 2 are done. List them: cerne feature list --state done\n",
		"cerne brief --all",
	}, []string{"Empty project", "Card done"})
}

// F-0744 crit. 8
func TestBriefOnlyHistory(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	saveMap(t, repoDir, saveCards(repoDir,
		store.Feature{ID: "F-0001", Title: "Card rejected", State: domain.StateRejected, Reason: "no"}))

	wantText(t, runOK(t, "brief", "--dir", projDir),
		[]string{"Only history here. Everything, history included: cerne brief --all\n"},
		[]string{"Empty project", "Card rejected"})
}
