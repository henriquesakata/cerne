package app

import (
	"errors"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// noteHashes is what the pass would record of the notes now.
func noteHashes(t *testing.T, repo string, ids ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, id := range ids {
		h, err := store.ReviewContentHash(repo, "note", id)
		if err != nil {
			t.Fatal(err)
		}
		out[id] = h
	}
	return out
}

// F-0724 crit. 10: an edit, an erratum or a retirement after the pass makes the
// proposal stale, and so does the leaving of the note a repeated one points at;
// accepting it is refused and leaves the backend on the same commit.
func TestDreamStale_ANoteThatChangedAfterThePassRefusesTheAccept(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(repo, proj, target, keeper string) error
		note   func(target, keeper string) string
		why    string
	}{
		"edited": {func(repo, proj, target, _ string) error {
			return SaveEntityContentBy(repo, proj, "note", target, "another body\n", "", DocAuthor{})
		}, func(target, _ string) string { return target }, DreamStaleChanged},
		"erratum": {func(repo, proj, target, _ string) error {
			_, err := AddErrata(repo, proj, target, "one more thing", "human")
			return err
		}, func(target, _ string) string { return target }, DreamStaleChanged},
		"retired": {func(repo, proj, target, _ string) error {
			_, err := TransitionNote(repo, proj, target, "", "gone")
			return err
		}, func(target, _ string) string { return target }, DreamStaleInactive},
		"the note that stays left": {func(repo, proj, _, keeper string) error {
			_, err := TransitionNote(repo, proj, keeper, "", "gone")
			return err
		}, func(_, keeper string) string { return keeper }, DreamStaleInactive},
	} {
		t.Run(name, func(t *testing.T) {
			repo, proj, _ := newFeatureBackend(t)
			cache := t.TempDir()
			target, keeper := dreamNote(t, repo, proj, "Alpha vocabulary").ID, dreamNote(t, repo, proj, "Bravo vocabulary").ID
			p := store.DreamProposal{Kind: "retire", Target: target, Text: "Repeated.", Reason: "repeated", From: store.DreamFromNotes, Why: "duplicate",
				Proof: []store.DreamProof{{Note: keeper}}, NoteHashes: noteHashes(t, repo, target, keeper), Sessions: []string{}}
			dreamQueued(t, repo, proj, cache, p)
			if note, why := DreamStale(repo, p); why != "" {
				t.Fatalf("stale before any change: %s %s", note, why)
			}
			if err := tc.change(repo, proj, target, keeper); err != nil {
				t.Fatal(err)
			}
			if note, why := DreamStale(repo, p); note != tc.note(target, keeper) || why != tc.why {
				t.Fatalf("DreamStale = %q, %q; want %q, %q", note, why, tc.note(target, keeper), tc.why)
			}
			head, _ := gitback.HeadSHA(repo)
			if _, err := AcceptDream(repo, proj, cache, nil, "1"); !errors.Is(err, ErrDreamStale) {
				t.Fatalf("accept = %v, want ErrDreamStale", err)
			}
			if now, _ := gitback.HeadSHA(repo); now != head {
				t.Fatalf("the refused accept wrote %s", now)
			}
			if _, err := RejectDream(repo, proj, cache, "1", ""); err != nil {
				t.Fatalf("a stale proposal can still be rejected: %v", err)
			}
		})
	}
}

// F-0724 crit. 10: the change another machine pushed is seen inside the lock,
// even when this clone has not read it yet.
func TestDreamStale_AcceptSeesWhatAnotherMachinePushed(t *testing.T) {
	repo, proj, origin := newFeatureBackend(t)
	cache := t.TempDir()
	for _, title := range []string{"Alpha vocabulary", "Bravo vocabulary"} {
		dreamNote(t, repo, proj, title)
	}
	h := noteHashes(t, repo, "N-0001", "N-0002")
	of := func(p store.DreamProposal, ids ...string) store.DreamProposal {
		p.From, p.Reason, p.Text, p.Sessions, p.NoteHashes = store.DreamFromNotes, "r", "The new body.", []string{}, map[string]string{}
		for _, id := range ids {
			p.NoteHashes[id] = h[id]
		}
		return p
	}
	dreamQueued(t, repo, proj, cache,
		of(store.DreamProposal{Kind: "retire", Target: "N-0001"}, "N-0001"),
		of(store.DreamProposal{Kind: "supersede", Target: "N-0001"}, "N-0001"),
		of(store.DreamProposal{Kind: "merge", Target: "N-0001,N-0002"}, "N-0001", "N-0002"))
	other := t.TempDir() + "/repo"
	if err := gitback.Clone(origin, other); err != nil {
		t.Fatal(err)
	}
	if _, err := AddErrata(other, proj, "N-0001", "one more thing", "human"); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"1", "2", "3"} {
		if _, err := AcceptDream(repo, proj, cache, nil, ref); !errors.Is(err, ErrDreamStale) {
			t.Errorf("accept %s = %v, want ErrDreamStale", ref, err)
		}
	}
	if n, _ := store.LoadNote(repo, "N-0001"); n.State != "active" {
		t.Errorf("N-0001 is %s after the refused accepts", n.State)
	}
}

// F-0724 crit. 5: a repeated note retires pointing at the one that stays.
func TestAcceptDream_ARepeatedNoteIsReplacedByTheOneThatStays(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	target, keeper := dreamNote(t, repo, proj, "Alpha vocabulary").ID, dreamNote(t, repo, proj, "Bravo vocabulary").ID
	dreamQueued(t, repo, proj, t.TempDir(), store.DreamProposal{Kind: "retire", Target: target, Text: "Repeated.", Reason: "repeated", From: store.DreamFromNotes, Why: "duplicate",
		Proof: []store.DreamProof{{Note: keeper}}, NoteHashes: noteHashes(t, repo, target, keeper), Sessions: []string{}})
	if _, err := AcceptDream(repo, proj, t.TempDir(), nil, "1"); err != nil {
		t.Fatal(err)
	}
	if n, _ := store.LoadNote(repo, target); n.State != "superseded" || n.SupersededBy != keeper {
		t.Fatalf("%s = %s by %q, want superseded by %s", target, n.State, n.SupersededBy, keeper)
	}
}
