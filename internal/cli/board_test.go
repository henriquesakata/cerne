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
					named := s.Actor == app.ActorHuman || hand || s.AwaitsMerge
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
		{"status", "--person", "--all"}, {"status", "--person", "--json"}, {"status", "--person", "--active"}, {"status", "--person", "--open"}} {
		if out, err := execCerne(t, append(args, "--dir", projDir)...); err == nil {
			t.Errorf("%v was not refused:\n%s", args, out)
		}
	}
}

// F-0832 crit. 1: a parent's hold keeps what was not started; a child being
// built goes on, and a delivered one still waits for its merge.
func TestStatusPersonChildrenOfAHeldCard(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setSetting(t, projDir, "gates.accept", "merge")
	child := func(n int, parent string, state domain.FeatureState) store.Feature {
		f := store.Feature{ID: fmt.Sprintf("T-%04d", n), Title: "Child", State: state, Parent: parent}
		if state == domain.StateImplemented {
			f.DeliveryMRURL = fmt.Sprintf("https://example.com/pr/%d", n)
			f.DeliveryMRURLs = []string{f.DeliveryMRURL}
		}
		return f
	}
	seedBoard(t, repoDir, []store.Feature{
		{ID: "E-0001", Title: "Marked", State: domain.StateApproved, Hold: &store.Hold{On: true, Reason: "the vendor"}},
		child(2, "E-0001", domain.StateApproved), child(3, "E-0001", domain.StateInDevelopment), child(4, "E-0001", domain.StateImplemented),
		{ID: "E-0005", Title: "Unsaid", State: domain.StateCandidate},
		child(6, "E-0005", domain.StateApproved), child(7, "E-0005", domain.StateImplemented),
	}, nil)
	for _, attended := range []string{"", "0"} {
		t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", attended)
		out := execCerneOKOut(t, "status", "--person", "--dir", projDir)
		got := boardGroupsOf(out)
		for name, ids := range map[string][]string{"YOUR TURN": {"T-0004", "T-0007"}, "IN PROGRESS": {"T-0003"},
			"ON HOLD": {"E-0001", "E-0005", "T-0002", "T-0006"}} {
			if !slices.Equal(got[name], ids) {
				t.Errorf("attended %q: %s = %v, want %v", attended, name, got[name], ids)
			}
		}
		for _, want := range []string{"waits for E-0001: the vendor", "waits for E-0005: never released", "https://example.com/pr/4"} {
			if !strings.Contains(out, want) {
				t.Errorf("attended %q: lacks %q:\n%s", attended, want, out)
			}
		}
	}
}

// F-0832 crit. 1, 3: every PR of the delivery has to merge (F-0554), so the
// person sees them all, and no credential of an address.
func TestStatusPersonShowsEveryPR(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setSetting(t, projDir, "gates.accept", "merge")
	prs := []string{"https://bot:s3cret@example.com/pr/1", "https://example.com/pr/2"}
	seedBoard(t, repoDir, []store.Feature{{ID: "F-0001", Title: "Two PRs", State: domain.StateImplemented, DeliveryMRURL: prs[1], DeliveryMRURLs: prs}}, nil)
	board := execCerneOKOut(t, "status", "--person", "--dir", projDir)
	card := execCerneOKOut(t, "status", "--person", "F-0001", "--dir", projDir)
	for name, out := range map[string]string{"board": board, "card": card} {
		if !strings.Contains(out, "https://example.com/pr/1") || !strings.Contains(out, prs[1]) || strings.Contains(out, "s3cret") {
			t.Errorf("%s:\n%s", name, out)
		}
	}
	if !strings.Contains(card, "the acceptance needs all 2 merged") || strings.Contains(card, "merging it is the acceptance") {
		t.Errorf("one merge is said to accept:\n%s", card)
	}
}

// F-0832 crit. 1, 3: what the person is told to do is what works for that card.
func TestStatusPersonHowToDecide(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	carrier := humanCard(t, projDir, "epic", "Carrier", reviewedSpecBody)
	carried := humanCard(t, projDir, "task", "Goes with it", reviewedSpecBody, "--parent", carrier)
	noBar := humanCard(t, projDir, "epic", "No bar yet", strings.Replace(reviewedSpecBody, "Barra:", "Nota:", 1))
	early := humanCard(t, projDir, "task", "Goes with an unfinished epic", reviewedSpecBody, "--parent", noBar)
	question := humanCard(t, projDir, "feature", "Question", questionBody)
	linked := humanCard(t, projDir, "epic", "Linked", reviewedSpecBody)
	linkedTask := humanCard(t, projDir, "task", "Goes with the linked", reviewedSpecBody, "--parent", linked)
	linkIssue(t, projDir, repoDir, linked)
	empty := newCardID.FindString(execCerneOKOut(t, "feature", "new", "Idea with no spec", "--context", "c", "--facet", "code", "--component", "store", "--origin", "agent", "--force", "--dir", projDir))
	stale := humanCard(t, projDir, "feature", "Stale", reviewedSpecBody, "--force")
	mustExec(t, projDir, "feature", "approve", stale)
	writeDoc(t, repoDir, stale, "spec.md", "---\ncerne_id: "+stale+"\n---\n\n"+reviewedSpecBody+"\nOutro texto.\n")
	commitBackend(t, repoDir)
	rc := filepath.Join(projDir, ".cernerc")
	data, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rc, append(data, "\n[mirror]\ntrackers = [{name = \"jira\", kind = \"jira\", url = \"https://jira.example.com/browse/PROJ\", approved_statuses = \"Approved\"}]\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ gate, id, want, not string }{
		{"human", carried, "`cerne feature approve " + carrier + "`", "approve " + carried},
		{"human", stale, "`cerne feature approve " + stale + "`", "cerne mirror sync"},
		{"human", question, "to decide: answer the question in this chat", "cerne feature approve"},
		{"human", early, "the approval waits for the agent to finish " + noBar, "cerne feature approve"},
		{"review", empty, "the approval waits for the agent to finish " + empty, "cerne feature approve"},
		{"tracker", linked, "a human moves jira", "cerne feature approve"},
		{"tracker", linkedTask, "a human moves jira", "cerne feature approve"},
	} {
		setSetting(t, projDir, "gates.approve", c.gate)
		out := execCerneOKOut(t, "status", "--person", c.id, "--dir", projDir)
		if !strings.Contains(out, "turn: yours — ") || !strings.Contains(out, c.want) || strings.Contains(out, c.not) {
			t.Errorf("%s gate, want %q and not %q:\n%s", c.gate, c.want, c.not, out)
		}
		if got := boardGroupsOf(execCerneOKOut(t, "status", "--person", "--dir", projDir)); !slices.Contains(got["YOUR TURN"], c.id) {
			t.Errorf("%s gate: %s is not in YOUR TURN: %v", c.gate, c.id, got)
		}
	}
}

// F-0832 crit. 1, 3: an approval the spec outgrew, which the agent takes to a
// new critic, is not said to wait for a start.
func TestStatusPersonStaleApprovalOfTheAgent(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Stale", reviewedSpecBody)
	mustExec(t, projDir, "feature", "approve", id)
	page := func() string { return execCerneOKOut(t, "status", "--person", id, "--dir", projDir) }
	if out := page(); !strings.Contains(out, "waits for an agent to start it") {
		t.Errorf("current approval:\n%s", out)
	}
	writeDoc(t, repoDir, id, "spec.md", "---\ncerne_id: "+id+"\n---\n\n"+reviewedSpecBody+"\nOutro texto.\n")
	commitBackend(t, repoDir)
	if out := page(); !strings.Contains(out, "turn: the agent's — no spec review round on the current text") {
		t.Errorf("stale approval:\n%s", out)
	}
}

// F-0832 crit. 3: the command takes the id as the short request writes it.
func TestStatusPersonTakesASpokenID(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedBoard(t, repoDir, []store.Feature{{ID: "F-0005", Title: "Ready one", State: domain.StateApproved}}, nil)
	for _, id := range []string{"F0005", "f 0005", "f-0005"} {
		if out := execCerneOKOut(t, "status", "--person", id, "--dir", projDir); !strings.HasPrefix(out, "F-0005  Ready one\n") {
			t.Errorf("%q:\n%s", id, out)
		}
	}
}
