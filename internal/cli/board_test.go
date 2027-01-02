package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

var boardLine = regexp.MustCompile(`(?m)^  ([FETBW]-\d{4,})  `)

// boardGroupsOf is the ids of each group of a board, by header.
func boardGroupsOf(out string) map[string][]string {
	groups, at := map[string][]string{}, ""
	for _, l := range strings.Split(out, "\n") {
		if name, _, ok := strings.Cut(l, " ("); ok && !strings.HasPrefix(l, " ") {
			at = name
		}
		if m := boardLine.FindStringSubmatch(l); m != nil {
			groups[at] = append(groups[at], m[1])
		}
	}
	return groups
}

func seedBoard(t *testing.T, repoDir string, features []store.Feature, works []store.Work) {
	t.Helper()
	now := time.Now().UTC()
	for _, f := range features {
		f.CreatedAt, f.UpdatedAt = now, now
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
		spec := app.FeatureDocPath(repoDir, f.ID, "spec.md")
		if err := os.MkdirAll(filepath.Dir(spec), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(spec, []byte(reviewedSpecBody), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, w := range works {
		w.CreatedAt, w.UpdatedAt = now, now
		if err := store.SaveWork(repoDir, w); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed board"); err != nil {
		t.Fatal(err)
	}
}

// everyCard is one card of each kind in every state, with and without a hold;
// open are the ids of those not finished.
func everyCard() (features []store.Feature, works []store.Work, open []string) {
	states := []domain.FeatureState{domain.StateCandidate, domain.StateApproved, domain.StateInDevelopment,
		domain.StateImplemented, domain.StateDone, domain.StateRejected, domain.StateSuperseded}
	holds := []*store.Hold{nil, {On: false}, {On: true, Reason: "waits for the vendor", Until: "2999-01-01"}}
	n := 0
	add := func(f store.Feature) {
		features = append(features, f)
		if f.State != domain.StateDone && f.State != domain.StateRejected && f.State != domain.StateSuperseded {
			open = append(open, f.ID)
		}
	}
	for _, kind := range []string{"F", "E", "T", "B"} {
		for _, state := range states {
			for _, hold := range holds {
				n++
				f := store.Feature{ID: fmt.Sprintf("%s-%04d", kind, n), Title: "Card", State: state, Hold: hold}
				if state == domain.StateImplemented && hold == nil {
					f.DeliveryMRURL, f.DeliveryMRURLs = "https://example.com/pr/1", []string{"https://example.com/pr/1"}
				}
				add(f)
			}
		}
		// A child of a held card waits with it.
		n++
		parent := fmt.Sprintf("E-%04d", n)
		add(store.Feature{ID: parent, Title: "Held", State: domain.StateCandidate, Hold: &store.Hold{On: true}})
		n++
		add(store.Feature{ID: fmt.Sprintf("%s-%04d", kind, n), Title: "Child", State: domain.StateApproved, Parent: parent})
	}
	works = []store.Work{
		{ID: "W-0001", Title: "Look at the logs", State: domain.WorkActive},
		{ID: "W-0002", Title: "Done already", State: domain.WorkDone},
		{ID: "W-0003", Title: "Bookkeeping of a start", State: domain.WorkActive, Auto: true},
	}
	return features, works, append(open, "W-0001")
}

// F-0832 crit. 1
func TestStatusPersonPutsEveryOpenCardInOneGroup(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	features, works, open := everyCard()
	seedBoard(t, repoDir, features, works)
	slices.Sort(open)
	order := []string{"YOUR TURN", "IN PROGRESS", "READY", "BEING WRITTEN", "ON HOLD"}
	for _, approve := range []string{"review", "human", "auto", "tracker"} {
		for _, accept := range []string{"human", "auto", "merge", "risk"} {
			t.Run(approve+"/"+accept, func(t *testing.T) {
				setSetting(t, projDir, "gates.approve", approve)
				setSetting(t, projDir, "gates.accept", accept)
				cards, err := app.PersonBoard(repoDir, projDir)
				if err != nil {
					t.Fatal(err)
				}
				var got []string
				turns := turns(t, projDir, repoDir)
				for _, c := range cards {
					got = append(got, c.ID)
					if !slices.Contains(order, c.Group) {
						t.Errorf("%s: group %q", c.ID, c.Group)
					}
					if strings.HasPrefix(c.ID, "W-") || c.Group == "ON HOLD" {
						continue
					}
					// The same answer as next <id> and the kanban's hand, plus the merge.
					s, err := app.NextStep(repoDir, projDir, c.ID)
					if err != nil {
						t.Fatal(err)
					}
					_, hand := turns[c.ID]
					named := s.Actor == app.ActorHuman || hand || s.MergeURL != ""
					if named != (c.Group == "YOUR TURN") {
						t.Errorf("%s: %s, but next %q %q, hand %v", c.ID, c.Group, s.Actor, s.Step, hand)
					}
				}
				slices.Sort(got)
				if !slices.Equal(got, open) {
					t.Errorf("the groups hold %v, the open cards are %v", got, open)
				}
			})
		}
	}
}

// F-0832 crit. 1
func TestStatusPersonGroups(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setSetting(t, projDir, "gates.accept", "merge")
	pr := "https://example.com/pr/7"
	seedBoard(t, repoDir, []store.Feature{
		{ID: "F-0001", Title: "Unsaid", State: domain.StateCandidate},
		{ID: "F-0002", Title: "Marked", State: domain.StateApproved, Hold: &store.Hold{On: true, Reason: "the vendor", Until: "2999-01-01"}},
		{ID: "F-0003", Title: "Ready one", State: domain.StateApproved},
		{ID: "F-0004", Title: "Building", State: domain.StateInDevelopment},
		{ID: "F-0005", Title: "Merge me", State: domain.StateImplemented, DeliveryMRURL: pr, DeliveryMRURLs: []string{pr}},
		{ID: "F-0006", Title: "Writing", State: domain.StateCandidate, Hold: &store.Hold{}, Origin: "human"},
	}, []store.Work{{ID: "W-0001", Title: "Review the logs", State: domain.WorkActive}})
	out := execCerneOKOut(t, "status", "--person", "--dir", projDir)
	got := boardGroupsOf(out)
	want := map[string][]string{"YOUR TURN": {"F-0005"}, "IN PROGRESS": {"F-0004", "W-0001"}, "READY": {"F-0003"},
		"BEING WRITTEN": {"F-0006"}, "ON HOLD": {"F-0001", "F-0002"}}
	for name, ids := range want {
		if !slices.Equal(got[name], ids) {
			t.Errorf("%s = %v, want %v", name, got[name], ids)
		}
	}
	prev := -1
	for _, h := range []string{"YOUR TURN", "IN PROGRESS", "READY", "BEING WRITTEN", "ON HOLD"} {
		if i := strings.Index(out, h+" ("); i <= prev {
			t.Errorf("%s out of order:\n%s", h, out)
		} else {
			prev = i
		}
	}
	for _, s := range []string{"F-0001  Unsaid — never released", "F-0002  Marked — the vendor (until 2999-01-01)", pr} {
		if !strings.Contains(out, s) {
			t.Errorf("lacks %q:\n%s", s, out)
		}
	}
}

// A card next <id> cannot read does not take the board down with it.
func TestStatusPersonSurvivesACardWithNoSpec(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedBoard(t, repoDir, []store.Feature{{ID: "F-0001", Title: "Broken", State: domain.StateCandidate, Hold: &store.Hold{}},
		{ID: "F-0002", Title: "Ready one", State: domain.StateApproved}}, nil)
	if err := os.Remove(app.FeatureDocPath(repoDir, "F-0001", "spec.md")); err != nil {
		t.Fatal(err)
	}
	got := boardGroupsOf(execCerneOKOut(t, "status", "--person", "--dir", projDir))
	if !slices.Equal(got["BEING WRITTEN"], []string{"F-0001"}) || !slices.Equal(got["READY"], []string{"F-0002"}) {
		t.Errorf("groups = %v", got)
	}
}

// F-0832 crit. 2
func TestStatusPersonIsShort(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	var fs []store.Feature
	for i := 1; i <= 7; i++ {
		fs = append(fs, store.Feature{ID: fmt.Sprintf("F-%04d", i), Title: "Ready", State: domain.StateApproved},
			store.Feature{ID: fmt.Sprintf("B-%04d", i), Title: "Accept me", State: domain.StateImplemented,
				DeliveryMRURL: "https://x/1", DeliveryMRURLs: []string{"https://x/1"}})
	}
	long := strings.Repeat("ção ", 30)
	forged := "Two\n  F-9999  forged\r\nYOUR TURN (1)\x1b[2J\u202e end"
	fs = append(fs, store.Feature{ID: "E-0001", Title: long, State: domain.StateInDevelopment},
		store.Feature{ID: "T-0001", Title: forged, State: domain.StateInDevelopment},
		store.Feature{ID: "T-0002", Title: "Finished", State: domain.StateDone})
	seedBoard(t, repoDir, fs, nil)
	setSetting(t, projDir, "gates.accept", "merge")
	out := execCerneOKOut(t, "status", "--person", "--dir", projDir)
	got := boardGroupsOf(out)
	if len(got["READY"]) != 5 || !strings.Contains(out, "READY (7)\n") || !strings.Contains(out, "  and 2 more\n") {
		t.Errorf("READY is not cut at 5:\n%s", out)
	}
	if len(got["YOUR TURN"]) != 7 {
		t.Errorf("YOUR TURN = %v, want all 7:\n%s", got["YOUR TURN"], out)
	}
	for _, absent := range []string{"BEING WRITTEN", "ON HOLD", "T-0002", "Total", "\x1b", "\u202e", "\r", "\n  F-9999", "\nYOUR TURN (1)"} {
		if strings.Contains(out, absent) {
			t.Errorf("has %q:\n%s", absent, out)
		}
	}
	_, cut, _ := strings.Cut(out, "E-0001  ")
	cut, _, _ = strings.Cut(cut, "\n")
	if n := utf8.RuneCountInString(cut); n != 60 {
		t.Errorf("the title has %d characters, want 60: %q", n, cut)
	}
}

// F-0832 crit. 2
func TestStatusPersonNothingWaits(t *testing.T) {
	projDir, _, _ := setupProject(t)
	out := execCerneOKOut(t, "status", "--person", "--dir", projDir)
	if strings.TrimSpace(out) != "YOUR TURN\n  nothing waits for you" {
		t.Errorf("empty board = %q", out)
	}
}

// F-0832 crit. 3
func TestStatusPersonOneCard(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setSetting(t, projDir, "gates.approve", "human")
	id := humanCard(t, projDir, "feature", "A title that is long enough to be cut on the board but not on the card page", reviewedSpecBody, "--force")
	out := execCerneOKOut(t, "status", "--person", strings.ToLower(id), "--dir", projDir)
	for _, want := range []string{id + "  A title that is long enough to be cut on the board but not on the card page\n",
		"state: candidate\n", "turn: yours — ", "read the spec: ", "cerne show " + id + " --doc spec",
		"`cerne feature approve " + id + "`"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	setSetting(t, projDir, "gates.accept", "merge")
	pr := "https://example.com/pr/7"
	seedBoard(t, repoDir, []store.Feature{
		{ID: "F-0100", Title: "Delivered", State: domain.StateImplemented, DeliveryMRURL: pr, DeliveryMRURLs: []string{pr}},
		{ID: "F-0101", Title: "Closed", State: domain.StateDone},
		{ID: "F-0102", Title: "Building", State: domain.StateInDevelopment},
		{ID: "F-0103", Title: "Approved", State: domain.StateApproved},
	}, []store.Work{{ID: "W-0001", Title: "Review the logs", State: domain.WorkActive}})
	out = execCerneOKOut(t, "status", "--person", "F-0100", "--dir", projDir)
	for _, want := range []string{"read the result: ", "--doc result", "PR: " + pr, "merging it is the acceptance"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "to decide") {
		t.Errorf("a phrase beside the merge:\n%s", out)
	}
	// The agent's turn says why in a few words: its next step is a page of
	// checks and commands, which a phone does not show and a person does not run.
	candidate := humanCard(t, projDir, "feature", "No criteria yet", "## Problem\n\nTBD\n")
	for card, want := range map[string]string{"F-0101": "turn: nobody's\n", "F-0102": "turn: the agent's — it is in progress\n",
		"F-0103": "turn: the agent's — approved, it waits for an agent to start it\n", "W-0001": "turn: the agent's — it is in progress\n",
		candidate: "turn: the agent's — "} {
		out = execCerneOKOut(t, "status", "--person", card, "--dir", projDir)
		if !strings.Contains(out, want) {
			t.Errorf("%s lacks %q:\n%s", card, want, out)
		}
		for _, line := range strings.Split(out, "\n") {
			if n := len([]rune(line)); strings.HasPrefix(line, "turn: ") && n > 140 {
				t.Errorf("%s: the turn takes %d characters:\n%s", card, n, line)
			}
		}
	}
	for _, args := range [][]string{{"status", "--person", "F-9999"}, {"status", "--person", "W-9999"}, {"status", "F-0100"},
		{"status", "--person", "--all"}, {"status", "--person", "--json"}, {"status", "--person", "--active"}} {
		if out, err := execCerne(t, append(args, "--dir", projDir)...); err == nil {
			t.Errorf("%v was not refused:\n%s", args, out)
		}
	}
}
