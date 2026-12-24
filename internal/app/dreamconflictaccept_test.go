package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// conflictQueued is conflictFixture with one contradiction between a and b in
// the queue as #1; each side's other is "New words from <its id>.".
func conflictQueued(t *testing.T, a, b string) (repo, proj, cache string) {
	t.Helper()
	repo, proj, cache, pass := conflictFixture(t)
	quotes := map[string]string{"N-0001": conflictN1, "N-0002": conflictN2, "D-0001": conflictD, "CLAUDE.md": conflictClaud}
	raw := conflictRaw(t, side(a, quotes[a], "New words from "+a+"."), side(b, quotes[b], "New words from "+b+"."))
	got, err := IngestDreamNotes(repo, proj, pass, 1, rawNotes(t, raw), DreamRun{}, time.Now())
	if err != nil || len(got.Queued) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	return repo, proj, cache
}

func activeNoteBodies(t *testing.T, repo string) []string {
	t.Helper()
	all, err := store.LoadAllNotes(repo)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range all {
		if n.State == domain.NoteActive {
			text, _ := dreamNoteText(repo, n.ID)
			out = append(out, text)
		}
	}
	return out
}

// F-0735 crit. 6: the note that lost is replaced by what the winner's side says
// it becomes, and the event records which side held.
func TestAcceptDream_ConflictReplacesTheNoteThatLost(t *testing.T) {
	for _, c := range []struct{ a, b, keep, lost string }{
		{"N-0001", "N-0002", "N-0001", "N-0002"},
		{"N-0001", "N-0002", "N-0002", "N-0001"},
		{"D-0001", "N-0001", "D-0001", "N-0001"},
		{"N-0002", "CLAUDE.md", "CLAUDE.md", "N-0002"},
	} {
		repo, proj, cache := conflictQueued(t, c.a, c.b)
		got, err := AcceptDream(repo, proj, cache, nil, "1", c.keep)
		if err != nil {
			t.Fatalf("keep %s: %v", c.keep, err)
		}
		n, _ := store.LoadNote(repo, c.lost)
		if n.State != domain.NoteSuperseded || got.ID == "" || got.Edit != "" {
			t.Errorf("keep %s: %s is %s, got %+v", c.keep, c.lost, n.State, got)
		}
		if body, _ := dreamNoteText(repo, got.ID); body != "New words from "+c.keep+"." {
			t.Errorf("keep %s: the successor says %q", c.keep, body)
		}
		ev := dreamEvent(t, repo, "dream.accepted")
		if ev == nil || ev.EntityID != got.ID || ev.Payload["keep"] != c.keep || ev.Payload["kind"] != "conflict" || ev.Payload["notes_out"] != "1" || ev.Payload["notes_in"] != "1" || ev.Payload["chars_before"] == "" {
			t.Errorf("keep %s: event %+v", c.keep, ev)
		}
	}
}

// F-0735 crit. 6: a decision or an instruction file that lost is not changed;
// the person is told what to edit.
func TestAcceptDream_ConflictLeavesADecisionAndAFileAlone(t *testing.T) {
	for loser, want := range map[string][]string{
		"D-0001":    {"D-0001 was not changed", "'cerne decision supersede D-0001 --by ", "New words from N-0001."},
		"CLAUDE.md": {"CLAUDE.md was not changed", "line 3", conflictClaud, "New words from N-0001."},
	} {
		repo, proj, cache := conflictQueued(t, "N-0001", loser)
		before := activeNoteBodies(t, repo)
		file := readFile(t, proj, "CLAUDE.md")
		decision := readFile(t, repo, "content/decisions/D-0001.md")
		got, err := AcceptDream(repo, proj, cache, nil, "1", "N-0001")
		if err != nil {
			t.Fatalf("%s: %v", loser, err)
		}
		for _, w := range want {
			if !strings.Contains(got.Edit, w) {
				t.Errorf("%s: %q lacks %q", loser, got.Edit, w)
			}
		}
		d, _ := store.LoadDecision(repo, "D-0001")
		if !slices.Equal(activeNoteBodies(t, repo), before) || readFile(t, proj, "CLAUDE.md") != file || readFile(t, repo, "content/decisions/D-0001.md") != decision || d.State != domain.DecisionActive || got.ID != "" {
			t.Errorf("%s: something changed", loser)
		}
		ev := dreamEvent(t, repo, "dream.accepted")
		if ev == nil || ev.Payload["keep"] != "N-0001" || ev.Payload["notes_in"] != "" {
			t.Errorf("%s: event %+v", loser, ev)
		}
		if got.Proposal.Status != store.DreamAccepted {
			t.Errorf("%s: %s", loser, got.Proposal.Status)
		}
	}
}

// F-0735 crit. 7: without a side of the proposal the accept refuses, showing
// both; no other kind takes a side. Nothing changes.
func TestAcceptDream_ConflictNeedsASideOfItsOwn(t *testing.T) {
	repo, proj, cache := conflictQueued(t, "N-0001", "CLAUDE.md")
	head := headOf(t, repo)
	for _, keep := range []string{"", "N-0002", "both"} {
		_, err := AcceptDream(repo, proj, cache, nil, "1", keep)
		if !errors.Is(err, ErrDreamKeep) {
			t.Fatalf("keep %q: %v", keep, err)
		}
		for _, w := range []string{conflictN1, conflictClaud, "'cerne dream accept 1 --keep N-0001'", "'cerne dream accept 1 --keep CLAUDE.md'", "'cerne dream reject 1 "} {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("keep %q: %q lacks %q", keep, err, w)
			}
		}
	}
	if headOf(t, repo) != head {
		t.Error("a refusal wrote to the backend")
	}
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "retire", Target: "N-0002", Scope: "project", Text: "x"})
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "N-0002"); !errors.Is(err, ErrDreamKeep) {
		t.Errorf("a retire with --keep: %v", err)
	}
}

// F-0735 crit. 4, 6: what the filter checked is checked again at the accept,
// whoever lost, and an older cerne that dropped the sides is noticed.
func TestAcceptDream_ConflictGoneStale(t *testing.T) {
	edit := func(t *testing.T, path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		other string
		f     func(t *testing.T, repo, proj string)
	}{
		"the line left the file": {"CLAUDE.md", func(t *testing.T, repo, proj string) {
			edit(t, filepath.Join(proj, "CLAUDE.md"), "# Rules\n\nNothing about it.\n")
		}},
		"the decision changed": {"D-0001", func(t *testing.T, repo, proj string) {
			conflictDecision(t, repo, proj, "D-0001", "active", "## Decision\n\nSomething else now.\n", time.Now())
		}},
		"the decision was retired": {"D-0001", func(t *testing.T, repo, proj string) {
			conflictDecision(t, repo, proj, "D-0001", "retired", "## Decision\n\n"+conflictD+"\n", time.Now())
		}},
		"a note changed": {"N-0002", func(t *testing.T, repo, proj string) {
			if _, err := addErrataLinked(repo, proj, "N-0002", "More.", "human", nil, false, nil, nil); err != nil {
				t.Fatal(err)
			}
		}},
		"an older cerne dropped the sides": {"CLAUDE.md", func(t *testing.T, repo, proj string) {
			rewriteQueue(t, repo, proj, func(p *store.DreamProposal) { p.Sides, p.Question = nil, "" })
		}},
	} {
		for _, keep := range []string{"N-0001", c.other} {
			repo, proj, cache := conflictQueued(t, "N-0001", c.other)
			c.f(t, repo, proj)
			head := headOf(t, repo)
			if _, err := AcceptDream(repo, proj, cache, nil, "1", keep); !errors.Is(err, ErrDreamStale) || !strings.Contains(err.Error(), "'cerne dream reject 1'") {
				t.Errorf("%s, keep %s: %v", name, keep, err)
			}
			if headOf(t, repo) != head {
				t.Errorf("%s, keep %s: the refusal wrote", name, keep)
			}
		}
	}
}

// F-0735 crit. 8: the results count the contradictions found, resolved and
// rejected; text is measured only when a note was replaced.
func TestDreamResultOf_Conflicts(t *testing.T) {
	repo, proj, cache, pass := conflictFixture(t)
	n1, n2 := side("N-0001", conflictN1, "Say Tuesdays."), side("N-0002", conflictN2, "Say any day.")
	file := side("CLAUDE.md", conflictClaud, "Say green.")
	dec := side("D-0001", conflictD, "Say Mondays.")
	raw := conflictRaw(t, n1, n2)
	raw = raw[:len(raw)-1] + "," + conflictRaw(t, n1, file)[1:]
	raw = raw[:len(raw)-1] + "," + conflictRaw(t, n2, dec)[1:]
	since := time.Now().Add(-time.Hour)
	if got, err := IngestDreamNotes(repo, proj, pass, 1, rawNotes(t, raw), DreamRun{}, time.Now()); err != nil || len(got.Queued) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	result := func() DreamResult {
		t.Helper()
		events, err := store.ReadEvents(repo)
		if err != nil {
			t.Fatal(err)
		}
		r := DreamResultOf(events, since, time.Now().Add(time.Hour))
		if r == nil {
			t.Fatal("no dreaming card")
		}
		return *r
	}
	if r := result(); r.Conflicts != 3 || r.ConflictsResolved != 0 || r.ConflictsRejected != 0 {
		t.Errorf("after the pass: %+v", r)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "2", "N-0001"); err != nil { // the file lost: no note changes
		t.Fatal(err)
	}
	if r := result(); r.ConflictsResolved != 1 || r.CharsBefore+r.CharsAfter+r.Unsized != 0 {
		t.Errorf("a file lost: %+v", r)
	}
	if _, err := RejectDream(repo, proj, cache, "3", "both hold"); err != nil {
		t.Fatal(err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "N-0001"); err != nil {
		t.Fatal(err)
	}
	r := result()
	if r.Conflicts != 3 || r.ConflictsResolved != 2 || r.ConflictsRejected != 1 || r.CharsBefore == 0 || r.CharsAfter != len("Say Tuesdays.") || r.Unsized != 0 || r.Shortened != 0 {
		t.Errorf("after the decisions: %+v", r)
	}
}
