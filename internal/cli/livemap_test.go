package cli

import (
	"encoding/json"
	"fmt"
	"maps"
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
		"Total listed above: 8 entity(ies)\nEverything, history included: cerne brief --all\n",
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

// F-0744 crit. 2, 5
func TestStatusCountsDone(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setSetting(t, projDir, "gates.approve", "human") // reads the human gate (F-0810)
	seedLiveMap(t, repoDir)

	wantText(t, runOK(t, "status", "--dir", projDir), []string{
		"IMPLEMENTED (1)", "DONE (2), not listed: cerne feature list --state done\n", "Total: 6 feature(s)",
	}, []string{"Card done", "No open card"})
	wantText(t, runOK(t, "status", "--all", "--dir", projDir), []string{
		"DONE (2)\n", "F-0005  Card done\n", "F-0006  Card done too\n", "Card superseded", "Total: 7 feature(s)",
	}, []string{"not listed"})
}

// F-0744 crit. 4, 5
func TestStatusListsOpenEpics(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	saveMap(t, repoDir, saveCards(repoDir,
		store.Feature{ID: "F-0001", Title: "Epic with open child", State: domain.StateDone},
		store.Feature{ID: "F-0002", Title: "Child finished", Parent: "F-0001", State: domain.StateDone},
		store.Feature{ID: "F-0003", Title: "Child open", Parent: "F-0001", State: domain.StateApproved},
		store.Feature{ID: "F-0004", Title: "Epic finished", State: domain.StateDone},
		store.Feature{ID: "F-0005", Title: "Child of finished", Parent: "F-0004", State: domain.StateDone},
		store.Feature{ID: "F-0006", Title: "Epic still open", State: domain.StateImplemented},
		store.Feature{ID: "F-0007", Title: "Its done child", Parent: "F-0006", State: domain.StateDone},
	))

	for _, view := range [][]string{nil, {"--active"}} {
		wantText(t, runOK(t, append([]string{"status", "--dir", projDir}, view...)...), []string{
			"EPICS (2)", "Epic with open child — 1/2 implemented", "F-0003  [approved]",
			"Epic still open — 1/1 implemented",
			"1 finished epic(s), not listed: cerne status --all\n",
		}, []string{"Child finished", "Epic finished", "Child of finished", "Its done child"})
	}
	wantText(t, runOK(t, "status", "--all", "--dir", projDir), []string{
		"EPICS (3)", "F-0002  [done]  Child finished", "Epic finished — 1/1 implemented",
		"F-0005  [done]", "F-0007  [done]",
	}, []string{"not listed"})
}

// F-0744 crit. 8
func TestStatusAllDone(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedAllDone(t, repoDir)

	const line = "No open card: all 2 are done. List them: cerne feature list --state done\n"
	wantText(t, runOK(t, "status", "--dir", projDir), []string{line, "Total: 2 feature(s)"}, []string{"Card done", "not listed"})
	wantText(t, runOK(t, "status", "--active", "--dir", projDir), []string{line}, []string{"Card done"})
}

// F-0744 crit. 6: what the MCP status tool reads — open cards, open epics and
// the counts, with --active too.
func TestStatusOpenJSON(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedLiveMap(t, repoDir)
	saveMap(t, repoDir, saveCards(repoDir,
		store.Feature{ID: "F-0010", Title: "Open epic", State: domain.StateInDevelopment},
		store.Feature{ID: "F-0011", Title: "Done child", Parent: "F-0010", State: domain.StateDone},
		store.Feature{ID: "F-0012", Title: "Done epic", State: domain.StateDone},
		store.Feature{ID: "F-0013", Title: "Done grandchild", Parent: "F-0012", State: domain.StateDone},
	))
	type answer struct {
		Features []store.Feature `json:"features"`
		Epics    []struct {
			ID, Title   string
			Done, Total int
		} `json:"epics"`
		Counts   map[string]int `json:"counts"`
		Gauntlet string         `json:"gauntlet"`
		Caveats  []store.Caveat `json:"caveats"`
	}
	for _, c := range []struct {
		flags  []string
		ids    string
		counts map[string]int
	}{
		{nil, "F-0001 F-0002 F-0003 F-0004 F-0010",
			map[string]int{"done": 5, "superseded": 1, "rejected": 0, "epics_done": 1, "historicals": 0}},
		{[]string{"--active"}, "F-0001 F-0002 F-0003 F-0010",
			map[string]int{"done": 5, "implemented": 1, "superseded": 1, "rejected": 0, "epics_done": 1, "historicals": 0}},
	} {
		out := runOK(t, append([]string{"status", "--json", "--open", "--dir", projDir}, c.flags...)...)
		var a answer
		if err := json.Unmarshal([]byte(out), &a); err != nil {
			t.Fatalf("%v: %v\n%s", c.flags, err, out)
		}
		var ids []string
		for _, f := range a.Features {
			ids = append(ids, f.ID)
		}
		if got := strings.Join(ids, " "); got != c.ids {
			t.Errorf("%v: features = %s, want %s", c.flags, got, c.ids)
		}
		if !maps.Equal(a.Counts, c.counts) {
			t.Errorf("%v: counts = %v, want %v", c.flags, a.Counts, c.counts)
		}
		if len(a.Epics) != 1 || a.Epics[0].ID != "F-0010" || a.Epics[0].Title != "Open epic" || a.Epics[0].Done != 1 || a.Epics[0].Total != 1 {
			t.Errorf("%v: epics = %+v", c.flags, a.Epics)
		}
		if a.Gauntlet != "on" || len(a.Caveats) != 1 {
			t.Errorf("%v: gauntlet = %q, caveats = %+v", c.flags, a.Gauntlet, a.Caveats)
		}
	}
}

// F-0744 crit. 8: the MCP view of an all-done project says so in numbers.
func TestStatusOpenJSONAllDone(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedAllDone(t, repoDir)
	wantText(t, runOK(t, "status", "--json", "--open", "--dir", projDir),
		[]string{`"features": []`, `"epics": []`, `"done": 2`}, nil)
}

// F-0744 crit. 10: the help and the guide describe the live map.
func TestLiveMapIsExplained(t *testing.T) {
	for cmd, wants := range map[string][]string{
		"brief":  {"what is live", "counted", "--all"},
		"status": {"not yet done", "counted", "--all"},
	} {
		wantText(t, runOK(t, cmd, "--help"), wants, nil)
	}
	for _, q := range []string{"how do I list the finished features", "why does cerne brief not list references"} {
		first, _, _ := strings.Cut(strings.TrimPrefix(runOK(t, "guide", q), "## "), "\n## ")
		wantText(t, first, []string{"cerne feature list --state done", "cerne reference list", "cerne brief --all"}, nil)
	}
}

// F-0744 crit. 1, 8: a card in Ready is not finished.
func TestStatusDoneAndImplementedOnly(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	saveMap(t, repoDir, saveCards(repoDir,
		store.Feature{ID: "F-0001", Title: "Card ready", State: domain.StateImplemented},
		store.Feature{ID: "F-0002", Title: "Card done", State: domain.StateDone},
	))
	wantText(t, runOK(t, "status", "--dir", projDir),
		[]string{"IMPLEMENTED (1)", "Card ready", "DONE (1), not listed"}, []string{"No open card"})
}

// F-0744 crit. 2: --active says what it hides, and only when it hides something.
func TestStatusActiveSaysWhatItHides(t *testing.T) {
	const done = "1 done (cerne feature list --state done)"
	const ready = "1 implemented (cerne status)"
	for _, c := range []struct {
		name   string
		states []domain.FeatureState
		line   string
		total  string
	}{
		{"both", []domain.FeatureState{domain.StateApproved, domain.StateImplemented, domain.StateDone},
			"Not listed with --active: " + ready + ", " + done + "\n", "Total: 1 feature(s)\n"},
		{"implemented", []domain.FeatureState{domain.StateImplemented},
			"Not listed with --active: " + ready + "\n", "Total: 0 feature(s)\n"},
		{"done", []domain.FeatureState{domain.StateApproved, domain.StateDone},
			"Not listed with --active: " + done + "\n", "Total: 1 feature(s)\n"},
		{"nothing", []domain.FeatureState{domain.StateApproved}, "", "Total: 1 feature(s)\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			var cards []store.Feature
			for i, s := range c.states {
				cards = append(cards, store.Feature{ID: fmt.Sprintf("F-%04d", i+1), Title: "Card", State: s})
			}
			saveMap(t, repoDir, saveCards(repoDir, cards...))
			// --all loses to --active: same answer, done counted out of the total.
			for _, flags := range [][]string{{"--active"}, {"--all", "--active"}} {
				out := runOK(t, append([]string{"status", "--dir", projDir}, flags...)...)
				var banned []string
				if c.line == "" {
					banned = []string{"Not listed"}
				}
				wantText(t, out, []string{c.line, c.total}, banned)
			}
		})
	}
}

// F-0744 crit. 4: --all --active keeps the --active cut of the epics too.
func TestStatusAllActiveEpics(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	saveMap(t, repoDir, saveCards(repoDir,
		store.Feature{ID: "F-0001", Title: "Epic finished", State: domain.StateDone},
		store.Feature{ID: "F-0002", Title: "Child of finished", Parent: "F-0001", State: domain.StateDone},
	))
	wantText(t, runOK(t, "status", "--all", "--active", "--dir", projDir),
		[]string{"No open card: all 2 are done.", "1 finished epic(s), not listed"},
		[]string{"Epic finished", "Child of finished"})
}

// F-0744 crit. 8: status with only history says so and how to list it.
func TestStatusOnlyHistory(t *testing.T) {
	const line = "Only history here. Everything, history included: cerne status --all\n"
	projDir, _, repoDir := setupProject(t)
	saveMap(t, repoDir, saveCards(repoDir,
		store.Feature{ID: "F-0001", Title: "Card rejected", State: domain.StateRejected, Reason: "no"}))
	for _, flags := range [][]string{nil, {"--active"}} {
		wantText(t, runOK(t, append([]string{"status", "--dir", projDir}, flags...)...),
			[]string{line}, []string{"Total:", "Card rejected", "No features yet"})
	}
	wantText(t, runOK(t, "status", "--all", "--dir", projDir), []string{"Card rejected"}, []string{"Only history"})

	retiredDir, _, _ := setupProject(t)
	runOK(t, "retire", "Bills", "--by", "Finance", "--reason", "absorbed", "--dir", retiredDir)
	wantText(t, runOK(t, "status", "--dir", retiredDir), []string{line}, []string{"No features yet", "Bills"})
}

// F-0744 crit. 1, 2: with nothing counted, history alone still gets the pointer.
func TestBriefPointsToHistory(t *testing.T) {
	for name, save := range map[string]func(string) func(time.Time) error{
		"superseded note": func(repoDir string) func(time.Time) error {
			return func(now time.Time) error {
				return store.SaveNote(repoDir, store.Note{ID: "N-0002", Title: "Old", State: domain.NoteSuperseded, CreatedAt: now, UpdatedAt: now})
			}
		},
		"resolved caveat": func(repoDir string) func(time.Time) error {
			return func(time.Time) error {
				return store.SaveCaveat(repoDir, store.Caveat{ID: "CV-0001", Title: "Old", State: domain.CaveatResolved})
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			saveMap(t, repoDir, save(repoDir), func(now time.Time) error {
				return store.SaveNote(repoDir, store.Note{ID: "N-0001", Title: "Live", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now})
			})
			wantText(t, runOK(t, "brief", "--dir", projDir),
				[]string{"Total listed above: 1 entity(ies)\nEverything, history included: cerne brief --all\n"}, []string{"Old"})
			wantText(t, runOK(t, "brief", "--all", "--dir", projDir),
				[]string{"\nTotal: 2 entity(ies)\n"}, []string{"listed above"})
		})
	}
}
