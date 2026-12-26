package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamQueued puts proposals in the project's queue (numbers 1..) and, for the
// personal ones, in the cache's, as an ingestion would.
func dreamQueued(t *testing.T, repo, projDir, cache string, ps ...store.DreamProposal) {
	t.Helper()
	var proj, pers []store.DreamProposal
	for _, p := range ps {
		p.Status = store.DreamOpen
		if p.Sessions == nil {
			p.Sessions, p.Count = []string{"s1", "s2", "s3"}, 3
		}
		if p.Scope == "personal" {
			p.N = len(pers) + 1 // the personal queue numbers apart: accepted as p1, p2…
			pers = append(pers, p)
		} else {
			p.Scope, p.N = "project", len(proj)+1
			proj = append(proj, p)
		}
	}
	if err := MutateAndSnapshot(repo, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repo, proj)
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SavePersonalDream(cache, pers); err != nil {
		t.Fatal(err)
	}
}

func dreamEvent(t *testing.T, repo, typ string) *domain.Event {
	t.Helper()
	evs, _ := store.ReadEvents(repo)
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == typ {
			return &evs[i]
		}
	}
	return nil
}

func dreamNote(t *testing.T, repo, proj, title string) store.Note {
	t.Helper()
	n, err := CreateNote(repo, proj, title, "the old body of "+title, nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// F-0618 crit. 7
func TestAcceptDream_EachKindUsesTheOperationThatExistsAndLeavesItsProvenance(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	a, b, c, d := dreamNote(t, repo, proj, "Alpha vocabulary"), dreamNote(t, repo, proj, "Bravo vocabulary"), dreamNote(t, repo, proj, "Charlie vocabulary"), dreamNote(t, repo, proj, "Delta vocabulary")
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "new", Title: "Use go test", Text: "Run go test, never make test.", Reason: "r"},
		store.DreamProposal{Kind: "errata", Target: a.ID, Text: "The command changed to go test.", Reason: "r"},
		store.DreamProposal{Kind: "supersede", Target: b.ID, Title: "Bravo, corrected", Text: "A new body for bravo.", Reason: "sessions contradict it"},
		store.DreamProposal{Kind: "merge", Target: c.ID + "," + d.ID, Title: "Charlie and delta", Text: "One note for both.", Reason: "duplicates"},
		store.DreamProposal{Kind: "retire", Target: a.ID, Text: "Not true any more.", Reason: "sessions contradict it"},
	)

	got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil || got.ID == "" {
		t.Fatalf("accept new = %+v, %v", got, err)
	}
	if n, err := store.LoadNote(repo, got.ID); err != nil || n.Title != "Use go test" || n.State != domain.NoteActive {
		t.Fatalf("created note = %+v, %v", n, err)
	}
	if ev := dreamEvent(t, repo, "dream.accepted"); ev == nil || ev.Payload["dream_proposal"] != "1" || ev.Payload["dream_sessions"] != "s1,s2,s3" || ev.EntityID != got.ID {
		t.Fatalf("provenance event = %+v; want dream_proposal=1 and the sessions on the new note", ev)
	}

	if _, err := AcceptDream(repo, proj, cache, nil, "2", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if doc, _ := store.LoadErrata(repo, a.ID); !strings.Contains(doc, "The command changed to go test.") {
		t.Fatalf("errata of %s = %q", a.ID, doc)
	}

	got, err = AcceptDream(repo, proj, cache, nil, "3", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if old, _ := store.LoadNote(repo, b.ID); old.State != domain.NoteSuperseded || old.SupersededBy != got.ID {
		t.Fatalf("old note = %+v; want it superseded by %s", old, got.ID)
	}

	got, err = AcceptDream(repo, proj, cache, nil, "4", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{c.ID, d.ID} {
		if old, _ := store.LoadNote(repo, id); old.State != domain.NoteSuperseded || old.SupersededBy != got.ID {
			t.Fatalf("merged note %s = %+v", id, old)
		}
	}

	if _, err := AcceptDream(repo, proj, cache, nil, "5", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if n, _ := store.LoadNote(repo, a.ID); n.State != domain.NoteSuperseded || n.SupersededBy != "" {
		t.Fatalf("retired note = %+v", n)
	}

	queue, _ := store.LoadDreamProposals(repo)
	for _, p := range queue {
		if p.Status != store.DreamAccepted || p.DecidedBy == "" || p.DecidedAt.IsZero() {
			t.Fatalf("proposal %d = %+v; want accepted with who and when", p.N, p)
		}
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); !errors.Is(err, ErrDreamDecided) {
		t.Fatalf("accept twice: %v, want ErrDreamDecided", err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "99", "", "", ""); !errors.Is(err, ErrDreamUnknown) {
		t.Fatalf("unknown number: %v, want ErrDreamUnknown", err)
	}
}

// B-0166: a proposal of the sessions whose note left by another way is stale
// too: it says so, and accepting it is refused with nothing written. An erratum
// still applies to a note that left.
func TestDreamStale_AProposalOfTheSessionsWhoseNoteLeft(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	stays, gone := dreamNote(t, repo, proj, "Alpha vocabulary").ID, dreamNote(t, repo, proj, "Bravo vocabulary").ID
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "retire", Target: gone, Text: "Not true any more.", Reason: "r"},
		store.DreamProposal{Kind: "supersede", Target: gone, Title: "Bravo, corrected", Text: "A new body.", Reason: "r"},
		store.DreamProposal{Kind: "merge", Target: stays + "," + gone, Title: "Both", Text: "One note.", Reason: "r"},
		store.DreamProposal{Kind: "errata", Target: gone, Text: "It was the CI.", Reason: "r"},
		store.DreamProposal{Kind: "new", Title: "Use go test", Text: "Run go test.", Reason: "r"})
	stale := func() (out []int) {
		views, err := DreamViews(repo, proj, cache, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range views {
			if v.Stale() {
				if v.StaleNote != gone || v.StaleWhy != DreamStaleInactive {
					t.Errorf("#%d stale = %q, %q; want %s inactive", v.N, v.StaleNote, v.StaleWhy, gone)
				}
				out = append(out, v.N)
			}
		}
		return out
	}
	if got := stale(); got != nil {
		t.Fatalf("stale before any change: %v", got)
	}
	if _, err := TransitionNote(repo, proj, gone, "", "gone"); err != nil {
		t.Fatal(err)
	}
	if got := stale(); !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Errorf("stale = %v, want 1, 2 and 3", got)
	}
	head, _ := gitback.HeadSHA(repo)
	for _, ref := range []string{"1", "2", "3"} {
		if _, err := AcceptDream(repo, proj, cache, nil, ref, "", "", ""); !errors.Is(err, ErrDreamStale) {
			t.Errorf("accept %s = %v, want ErrDreamStale", ref, err)
		}
	}
	if now, _ := gitback.HeadSHA(repo); now != head {
		t.Errorf("a refused accept wrote %s", now)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "4", "", "", ""); err != nil {
		t.Errorf("an erratum on a note that left: %v", err)
	}
}

// F-0618 crit. 7
func TestRejectDream_ClosesTheProposalAndChangesNothing(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	dreamNote(t, repo, proj, "Alpha vocabulary")
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "new", Text: "x", Reason: "r"})
	before := dreamTree(t, repo)

	p, err := RejectDream(repo, proj, cache, "1", "not worth a note")
	if err != nil || p.Status != store.DreamRejected || p.RejectReason != "not worth a note" || p.DecidedBy == "" {
		t.Fatalf("reject = %+v, %v", p, err)
	}
	if !reflect.DeepEqual(before, dreamTree(t, repo)) {
		t.Fatal("rejecting changed something outside the queue and the event log")
	}
	if _, err := RejectDream(repo, proj, cache, "1", ""); !errors.Is(err, ErrDreamDecided) {
		t.Fatalf("reject twice: %v, want ErrDreamDecided", err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); !errors.Is(err, ErrDreamDecided) {
		t.Fatalf("accept a rejected one: %v, want ErrDreamDecided", err)
	}
	if open, _ := DreamPending(repo, cache); len(open) != 0 {
		t.Fatalf("pending = %+v, want none", open)
	}
}

// F-0618 crit. 8
func TestCheckHumanDreamDecision_RefusesAnAgent(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "agent")
	if err := CheckHumanDreamDecision(); !errors.Is(err, ErrHumanGate) {
		t.Fatalf("agent: %v, want ErrHumanGate", err)
	}
	t.Setenv("CERNE_ACTOR", "human")
	if err := CheckHumanDreamDecision(); err != nil {
		t.Fatalf("human: %v, want nil", err)
	}
}

// F-0618 crit. 7, 14
func TestDreamPending_JoinsBothQueuesAndMarksNothingElse(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "new", Text: "project one"},
		store.DreamProposal{Kind: "new", Scope: "personal", Text: "mine"},
		store.DreamProposal{Kind: "new", Text: "project two"},
	)
	open, err := DreamPending(repo, cache)
	if err != nil || len(open) != 3 || open[0].N != 1 || open[1].N != 2 || open[2].N != 1 || open[2].Scope != "personal" {
		t.Fatalf("pending = %+v, %v; want project 1, 2 then personal 1", open, err)
	}
}

// F-0618 crit. 14
func TestAcceptDream_PersonalPrintsForTheMemoryAndWritesNothing(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache, root := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	mem := filepath.Join(root, "projects", dreamSlug(proj), "memory")
	if err := os.MkdirAll(mem, 0o755); err != nil {
		t.Fatal(err)
	}
	dreamNote(t, repo, proj, "Alpha vocabulary")
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "new", Scope: "personal", Text: "Answer in Portuguese."})
	head, _ := gitback.HeadSHA(repo)
	before := dreamTree(t, repo)

	got, err := AcceptDream(repo, proj, cache, nil, "p1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Proposal.Text != "Answer in Portuguese." || got.MemoryDir != mem || got.ID != "" {
		t.Fatalf("accepted = %+v; want the text, the memory folder %s and no note", got, mem)
	}
	if after, _ := gitback.HeadSHA(repo); after != head {
		t.Fatal("accepting a personal proposal committed to the backend")
	}
	if !reflect.DeepEqual(before, dreamTree(t, repo)) {
		t.Fatal("accepting a personal proposal changed the backend")
	}
	pers, _ := store.LoadPersonalDream(cache)
	if len(pers) != 1 || pers[0].Status != store.DreamAccepted {
		t.Fatalf("personal queue = %+v; want it closed", pers)
	}
}

// F-0618 crit. 15
func TestAcceptDream_InstructionReplacesOnlyTheQuotedLineAndPrintsTheDiff(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	file := filepath.Join(proj, "AGENTS.md")
	const text = "# Rules\nRun `make test` before you push.\nBe kind.\n"
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	instr := []lint.InstructionFile{{Path: "AGENTS.md", Text: text}}
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "instruction", Target: "AGENTS.md", Line: "Run `make test` before you push.", Text: "Run `go test ./...` before you push.", Reason: "the sessions use go test"})

	got, err := AcceptDream(repo, proj, cache, instr, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "# Rules\nRun `go test ./...` before you push.\nBe kind.\n" {
		t.Fatalf("file = %q", b)
	}
	for _, want := range []string{"AGENTS.md", "-Run `make test` before you push.", "+Run `go test ./...` before you push."} {
		if !strings.Contains(got.Diff, want) {
			t.Errorf("diff lacks %q:\n%s", want, got.Diff)
		}
	}
	if q, _ := store.LoadDreamProposals(repo); q[0].Status != store.DreamAccepted {
		t.Fatalf("proposal = %+v; want accepted", q[0])
	}
}

// F-0618 crit. 15
func TestAcceptDream_InstructionRefusesWhenTheLineIsGone(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	file := filepath.Join(proj, "AGENTS.md")
	const text = "# Rules\nBe kind.\n"
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "instruction", Target: "AGENTS.md", Line: "Run `make test` before you push.", Text: "Run `go test ./...`.", Reason: "r"})
	_, err := AcceptDream(repo, proj, cache, []lint.InstructionFile{{Path: "AGENTS.md", Text: text}}, "1", "", "", "")
	if !errors.Is(err, ErrDreamLineGone) {
		t.Fatalf("accept = %v, want ErrDreamLineGone", err)
	}
	if b, _ := os.ReadFile(file); string(b) != text {
		t.Fatalf("file changed: %q", b)
	}
	if q, _ := store.LoadDreamProposals(repo); q[0].Status != store.DreamOpen {
		t.Fatalf("proposal = %+v; want it still open", q[0])
	}
}

// F-0618 crit. 14
func TestAcceptDream_APersonalAndAProjectNumberNeverCollide(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	// Machine A holds personal #4; machine B's push brought project #4.
	dreamQueued(t, repo, proj, cache)
	mk := func(n int, scope, text string) store.DreamProposal {
		return store.DreamProposal{N: n, Kind: "new", Scope: scope, Text: text, Title: text, Status: store.DreamOpen, Count: 3, Sessions: []string{"s1", "s2", "s3"}}
	}
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repo, []store.DreamProposal{mk(4, "project", "Shared fact")})
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SavePersonalDream(cache, []store.DreamProposal{mk(4, "personal", "My preference")}); err != nil {
		t.Fatal(err)
	}
	got, err := AcceptDream(repo, proj, cache, nil, "p4", "", "", "")
	if err != nil || got.Proposal.Scope != "personal" || got.ID != "" {
		t.Fatalf("accept p4 = %+v, %v; want the personal one, no note", got, err)
	}
	if notes, _ := store.LoadAllNotes(repo); len(notes) != 0 {
		t.Fatalf("accept p4 made a note: %+v", notes)
	}
	got, err = AcceptDream(repo, proj, cache, nil, "4", "", "", "")
	if err != nil || got.Proposal.Scope != "project" || got.ID == "" {
		t.Fatalf("accept 4 = %+v, %v; want the project one", got, err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "p9", "", "", ""); !errors.Is(err, ErrDreamUnknown) {
		t.Fatalf("accept p9: %v, want ErrDreamUnknown", err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "x", "", "", ""); err == nil {
		t.Fatal("accept x: no error")
	}
}
