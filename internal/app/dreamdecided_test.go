package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

func decidedViews(t *testing.T, repo, cache string) map[string]DreamView {
	t.Helper()
	views, err := DreamDecidedViews(repo, cache)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]DreamView{}
	for _, v := range views {
		by[DreamLabel(v.DreamProposal)] = v
	}
	return by
}

// F-0738 crit. 7, 8, 12: a decided proposal says what its accept made or
// changed, read from the event, and never today's text of the note.
func TestDreamDecidedViews_SayWhatEachAcceptMade(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	a, b := dreamNote(t, repo, proj, "Alpha command"), dreamNote(t, repo, proj, "Bravo lint")
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "supersede", Target: a.ID, Text: "Run go test.", Reason: "it changed", NoteHashes: noteHashes(t, repo, a.ID)},
		store.DreamProposal{Kind: "new", Title: "Charlie fact", Text: "A fact."},
		store.DreamProposal{Kind: "errata", Target: b.ID, Text: "One more thing."},
		store.DreamProposal{Kind: "retire", Target: "N-9999", Text: "gone"},
		store.DreamProposal{Kind: "new", Title: "Still open", Text: "Waits."},
		store.DreamProposal{Kind: "new", Scope: "personal", Text: "Answer in Portuguese."})
	made := map[string]string{}
	for _, ref := range []string{"1", "2", "3", "p1"} {
		got, err := AcceptDream(repo, proj, cache, nil, ref, "", "", "")
		if err != nil {
			t.Fatal(ref, err)
		}
		made[ref] = got.ID
	}
	if _, err := RejectDream(repo, proj, cache, "4", " not ours "); err != nil {
		t.Fatal(err)
	}
	by := decidedViews(t, repo, cache)
	if len(by) != 5 {
		t.Fatalf("%d decided, want the 5 and not the open one: %+v", len(by), by)
	}
	for _, ref := range []string{"1", "2", "3"} {
		if v := by[ref]; v.Status != store.DreamAccepted || v.Result == "" || v.Result != made[ref] || v.DecidedAt.IsZero() || v.DecidedBy == "" {
			t.Errorf("%s = %+v, want the result %s", ref, v, made[ref])
		}
	}
	if v := by["1"]; v.TargetTitle != "Alpha command" || v.Current != "" || v.NoteHashes != nil {
		t.Errorf("1 = %+v, want the title of the note it changed, no current text and no hashes", v)
	}
	// p1 has the number of a project proposal whose accept made a note.
	if v := by["p1"]; v.Status != store.DreamAccepted || v.Scope != "personal" || v.Result != "" {
		t.Errorf("p1 = %+v, want no result", v)
	}
	if v := by["4"]; v.Status != store.DreamRejected || v.RejectReason != "not ours" || v.Result != "" || v.TargetTitle != "" {
		t.Errorf("4 = %+v", v)
	}
}

// F-0738 crit. 7
func TestDreamDecidedViews_ARunbookNamesTheNoteItLeft(t *testing.T) {
	repo, proj, cache, _ := runbookQueued(t, "A release is cut by hand, never by CI: the owner's call.")
	got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if v := decidedViews(t, repo, cache)["1"]; v.Result != got.ID || v.ResultNote != got.Note || got.Note == "" {
		t.Errorf("result %q, note %q; want %q and %q", v.Result, v.ResultNote, got.ID, got.Note)
	}
}

// F-0738 crit. 7: the other kinds an accept handles, each with what it made or
// changed.
func TestDreamDecidedViews_TheResultOfEachOtherKind(t *testing.T) {
	const line = "Run `make test` before you push."
	instr := []lint.InstructionFile{{Path: "AGENTS.md", Text: line + "\n"}}
	for kind, queued := range map[string]func(*testing.T) (repo, proj, cache string){
		"check":   checkQueued,
		"trigger": triggerQueued,
		"merge": func(t *testing.T) (string, string, string) {
			repo, proj, _ := newFeatureBackend(t)
			cache := t.TempDir()
			a, b := dreamNote(t, repo, proj, "Alpha command"), dreamNote(t, repo, proj, "Bravo lint")
			dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "merge", Target: a.ID + "," + b.ID, Title: "Both", Text: "One.", Reason: "r"})
			return repo, proj, cache
		},
		"instruction": func(t *testing.T) (string, string, string) {
			repo, proj, _ := newFeatureBackend(t)
			cache := t.TempDir()
			if err := os.WriteFile(filepath.Join(proj, "AGENTS.md"), []byte(instr[0].Text), 0o644); err != nil {
				t.Fatal(err)
			}
			dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "instruction", Target: "AGENTS.md", Line: line, Text: "Run `go test`.", Reason: "r"})
			return repo, proj, cache
		},
	} {
		t.Run(kind, func(t *testing.T) {
			repo, proj, cache := queued(t)
			got, err := AcceptDream(repo, proj, cache, instr, "1", "", "", "")
			if err != nil {
				t.Fatal(err)
			}
			want := got.ID
			if kind == "instruction" {
				want = "" // the file is the target, and the accept makes no entity
			}
			if v := decidedViews(t, repo, cache)["1"]; v.Kind != kind || v.Status != store.DreamAccepted || v.Result != want {
				t.Errorf("%+v; want the result %q", v, want)
			}
		})
	}
}

// F-0738 crit. 7: a contradiction where a decision lost changes nothing, so
// there is the side that held and no result.
func TestDreamDecidedViews_AContradictionSaysTheSideThatHeld(t *testing.T) {
	repo, proj, cache := conflictQueued(t, "N-0001", "D-0001")
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "N-0001", "", ""); err != nil {
		t.Fatal(err)
	}
	if v := decidedViews(t, repo, cache)["1"]; v.Kept != "N-0001" || v.Result != "" || len(v.Sides) != 2 {
		t.Errorf("kept %q, result %q, sides %v", v.Kept, v.Result, v.Sides)
	}
}

// F-0738 crit. 5, 7: the newest decision first, and an accept without its
// event is listed without a result.
func TestDreamDecidedViews_NewestFirstAndWithoutAnEvent(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	day := func(d int) time.Time { return time.Date(2026, 12, d, 9, 0, 0, 0, time.UTC) }
	at := func(n, d int, scope, status string) store.DreamProposal {
		return store.DreamProposal{N: n, Kind: "new", Scope: scope, Title: "t", Text: "x", Status: status, DecidedAt: day(d), DecidedBy: "local"}
	}
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repo, []store.DreamProposal{
			at(1, 3, "project", store.DreamAccepted), at(2, 5, "project", store.DreamRejected), at(3, 3, "project", store.DreamAccepted), {N: 4, Kind: "new", Scope: "project", Text: "x", Status: store.DreamOpen},
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SavePersonalDream(cache, []store.DreamProposal{at(1, 4, "personal", store.DreamAccepted)}); err != nil {
		t.Fatal(err)
	}
	views, err := DreamDecidedViews(repo, cache)
	if err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, v := range views {
		refs = append(refs, DreamLabel(v.DreamProposal))
		if v.Result != "" {
			t.Errorf("%s has the result %q with no event", DreamLabel(v.DreamProposal), v.Result)
		}
	}
	if got := strings.Join(refs, " "); got != "2 p1 3 1" {
		t.Errorf("order = %s, want 2 p1 3 1", got)
	}
	// F-0738 crit. 2: the counts cover both queues, beside the open ones.
	q, err := DreamQueueOf(repo, proj, cache, nil)
	if err != nil || q.Accepted != 3 || q.Rejected != 1 || len(q.Proposals) != 1 || slices.ContainsFunc(q.Proposals, func(v DreamView) bool { return v.Status != store.DreamOpen }) {
		t.Errorf("queue = %+v, %v; want 3 accepted, 1 rejected and the open one", q, err)
	}
}
