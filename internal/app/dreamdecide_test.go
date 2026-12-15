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
	for i, p := range ps {
		p.N, p.Status = i+1, store.DreamOpen
		if p.Sessions == nil {
			p.Sessions, p.Count = []string{"s1", "s2", "s3"}, 3
		}
		if p.Scope == "personal" {
			pers = append(pers, p)
		} else {
			p.Scope = "project"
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

	got, err := AcceptDream(repo, proj, cache, nil, 1)
	if err != nil || got.ID == "" {
		t.Fatalf("accept new = %+v, %v", got, err)
	}
	if n, err := store.LoadNote(repo, got.ID); err != nil || n.Title != "Use go test" || n.State != domain.NoteActive {
		t.Fatalf("created note = %+v, %v", n, err)
	}
	if ev := dreamEvent(t, repo, "dream.accepted"); ev == nil || ev.Payload["dream_proposal"] != "1" || ev.Payload["dream_sessions"] != "s1,s2,s3" || ev.EntityID != got.ID {
		t.Fatalf("provenance event = %+v; want dream_proposal=1 and the sessions on the new note", ev)
	}

	if _, err := AcceptDream(repo, proj, cache, nil, 2); err != nil {
		t.Fatal(err)
	}
	if doc, _ := store.LoadErrata(repo, a.ID); !strings.Contains(doc, "The command changed to go test.") {
		t.Fatalf("errata of %s = %q", a.ID, doc)
	}

	got, err = AcceptDream(repo, proj, cache, nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	if old, _ := store.LoadNote(repo, b.ID); old.State != domain.NoteSuperseded || old.SupersededBy != got.ID {
		t.Fatalf("old note = %+v; want it superseded by %s", old, got.ID)
	}

	got, err = AcceptDream(repo, proj, cache, nil, 4)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{c.ID, d.ID} {
		if old, _ := store.LoadNote(repo, id); old.State != domain.NoteSuperseded || old.SupersededBy != got.ID {
			t.Fatalf("merged note %s = %+v", id, old)
		}
	}

	if _, err := AcceptDream(repo, proj, cache, nil, 5); err != nil {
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
	if _, err := AcceptDream(repo, proj, cache, nil, 1); !errors.Is(err, ErrDreamDecided) {
		t.Fatalf("accept twice: %v, want ErrDreamDecided", err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, 99); !errors.Is(err, ErrDreamUnknown) {
		t.Fatalf("unknown number: %v, want ErrDreamUnknown", err)
	}
}

// F-0618 crit. 7
func TestRejectDream_ClosesTheProposalAndChangesNothing(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	dreamNote(t, repo, proj, "Alpha vocabulary")
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "new", Text: "x", Reason: "r"})
	before := dreamTree(t, repo)

	p, err := RejectDream(repo, proj, cache, 1, "not worth a note")
	if err != nil || p.Status != store.DreamRejected || p.RejectReason != "not worth a note" || p.DecidedBy == "" {
		t.Fatalf("reject = %+v, %v", p, err)
	}
	if !reflect.DeepEqual(before, dreamTree(t, repo)) {
		t.Fatal("rejecting changed something outside the queue and the event log")
	}
	if _, err := RejectDream(repo, proj, cache, 1, ""); !errors.Is(err, ErrDreamDecided) {
		t.Fatalf("reject twice: %v, want ErrDreamDecided", err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, 1); !errors.Is(err, ErrDreamDecided) {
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
	if err != nil || len(open) != 3 || open[0].N != 1 || open[1].N != 2 || open[1].Scope != "personal" || open[2].N != 3 {
		t.Fatalf("pending = %+v, %v; want 1, 2 (personal), 3", open, err)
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

	got, err := AcceptDream(repo, proj, cache, nil, 1)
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

	got, err := AcceptDream(repo, proj, cache, instr, 1)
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
	_, err := AcceptDream(repo, proj, cache, []lint.InstructionFile{{Path: "AGENTS.md", Text: text}}, 1)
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
