package app

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0724 crit. 8, 10: a proposal of the notes shows the whole text it changes,
// the use of its notes and who still cites them; the stale one goes last, says
// why, and is out of the sums; one of the sessions is as it was.
func TestDreamViews_WhatThePersonDecidesWith(t *testing.T) {
	repo, proj, cache := notesProject(t, map[string]string{"a.go": "// N-0001\n", "b.go": "// N-0001 and N-0002\n"})
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body"}, store.Note{ID: "N-0002", Title: "Bravo", Reason: "bravo body"},
		store.Note{ID: "N-0003", Title: "Charlie", Reason: "It cites N-0001 and N-0002."}, store.Note{ID: "N-0004", Title: "Delta", Reason: "delta body"})
	if _, err := AddErrata(repo, proj, "N-0001", "one more thing", "human"); err != nil {
		t.Fatal(err)
	}
	h := noteHashes(t, repo, "N-0001", "N-0002", "N-0004")
	pick := func(ids ...string) map[string]string {
		out := map[string]string{}
		for _, id := range ids {
			out[id] = h[id]
		}
		return out
	}
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "retire", Target: "N-0004", From: store.DreamFromNotes, Why: "in-code", NoteHashes: pick("N-0004")},
		store.DreamProposal{Kind: "merge", Target: "N-0001,N-0002", Text: "ção", From: store.DreamFromNotes, NoteHashes: pick("N-0001", "N-0002")},
		store.DreamProposal{Kind: "retire", Target: "N-0002", From: store.DreamFromNotes, Why: "in-code", NoteHashes: pick("N-0002")},
		store.DreamProposal{Kind: "retire", Target: "N-0001", Text: "said in 3 sessions"})
	if _, err := AddErrata(repo, proj, "N-0004", "it changed", "human"); err != nil {
		t.Fatal(err)
	}
	views, err := DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 4 {
		t.Fatalf("%d views, %v", len(views), err)
	}
	if got := []int{views[0].N, views[1].N, views[2].N, views[3].N}; !reflect.DeepEqual(got, []int{2, 3, 4, 1}) {
		t.Fatalf("order = %v; want the stale one last", got)
	}
	merge, sessions, stale := views[0], views[2], views[3]
	if !strings.Contains(merge.Current, "alpha body") || !strings.Contains(merge.Current, "one more thing") || !strings.Contains(merge.Current, "bravo body") || strings.Contains(merge.Current, "cerne_id") {
		t.Errorf("current = %q; want both notes whole, errata included", merge.Current)
	}
	if len(merge.Notes) != 2 || !merge.Unmeasured {
		t.Errorf("notes = %v, unmeasured = %v; want nothing measured on this machine", merge.Notes, merge.Unmeasured)
	}
	if !reflect.DeepEqual(merge.CitedFiles, []string{"a.go", "b.go"}) || !reflect.DeepEqual(merge.CitedDocs, []string{"N-0003"}) || merge.CitesUnread || merge.TargetTitle != "Alpha" {
		t.Errorf("merge = %+v", merge)
	}
	if sessions.CitedFiles != nil || sessions.CitedDocs != nil || sessions.Notes != nil || strings.Contains(sessions.Current, "one more thing") || !strings.Contains(sessions.Current, "alpha body") {
		t.Errorf("a proposal of the sessions changed: %+v", sessions)
	}
	if !stale.Stale() || stale.StaleNote != "N-0004" || stale.StaleWhy != DreamStaleChanged {
		t.Errorf("stale = %+v", stale)
	}
	text := func(id string) int { s, _ := dreamNoteText(repo, id); return len([]rune(s)) }
	// F-0739 crit. 2: the size of every proposal that changes a note's text,
	// errata included and frontmatter not, whatever pass it came from.
	if merge.CharsBefore != text("N-0001")+text("N-0002") || sessions.CharsBefore != text("N-0001") || stale.CharsBefore != text("N-0004") {
		t.Errorf("sizes = %d, %d, %d", merge.CharsBefore, sessions.CharsBefore, stale.CharsBefore)
	}
	if got, want := SumDreamNotes(views), (DreamNotesTotals{Leave: 2, Enter: 1, Before: text("N-0001") + text("N-0002"), After: 3}); got != want {
		t.Errorf("totals = %+v, want %+v: N-0002 counts once, the stale and the sessions' ones not at all", got, want)
	}

	RecordNoteDeliveries(cache, time.Now(), DeliveryEdit, "a.go", "s1", []string{"N-0001"})
	RecordNoteUse(cache, "N-0001", "s1", time.Now())
	views, _ = DreamViews(repo, t.TempDir(), cache, nil) // no git there
	if got := views[0]; !reflect.DeepEqual(got.Notes, []DreamNoteSeen{{ID: "N-0001", Chars: text("N-0001"), Deliveries: 1, Uses: 1}, {ID: "N-0002", Chars: text("N-0002")}}) || got.Unmeasured || !got.CitesUnread || got.CitedFiles != nil {
		t.Errorf("notes = %v, unread = %v", got.Notes, got.CitesUnread)
	}
}

// F-0724 crit. 8: a repeated note shows the triggers, the components and the
// links that leave with it, because the one that stays does not have them.
func TestDreamViews_WhatARepeatedNoteTakesAway(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Alpha", When: []string{"edit:a/**", "bash:make"}, Components: []string{"cli", "ui"}, Informs: []string{"N-0002", "N-0003", "F-0001"}, Reason: "alpha body"},
		store.Note{ID: "N-0002", Title: "Bravo", When: []string{"bash:make"}, Components: []string{"cli"}, Informs: []string{"N-0003"}, Reason: "bravo body"},
		store.Note{ID: "N-0003", Title: "Charlie", When: []string{"bash:make"}, Components: []string{"cli"}, Reason: "charlie body"})
	retire := func(target, keeper string) store.DreamProposal {
		return store.DreamProposal{Kind: "retire", Target: target, From: store.DreamFromNotes, Why: dreamWhyDuplicate, Proof: []store.DreamProof{{Note: keeper}}, NoteHashes: noteHashes(t, repo, target, keeper)}
	}
	inCode := retire("N-0001", "N-0002")
	inCode.Why = "in-code"
	dreamQueued(t, repo, proj, cache, retire("N-0001", "N-0002"), retire("N-0003", "N-0002"), inCode)
	views, err := DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 3 {
		t.Fatalf("%d views, %v", len(views), err)
	}
	if want := (&DreamLost{When: []string{"edit:a/**"}, Components: []string{"ui"}, Links: []string{"F-0001"}}); !reflect.DeepEqual(views[0].Lost, want) {
		t.Errorf("lost = %+v, want %+v: the link to the one that stays is no loss", views[0].Lost, want)
	}
	if views[1].Lost != nil || views[2].Lost != nil {
		t.Errorf("lost = %+v and %+v, want nothing", views[1].Lost, views[2].Lost)
	}
}

// F-0724 crit. 9: the new note is born with the proposed gist and inherits the
// triggers, the components and the links, in a merge and in a shortening.
func TestAcceptDream_TheNewNoteHasItsGistAndWhatTheOldOnesHad(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Alpha", When: []string{"edit:a/**"}, Components: []string{"cli"}, Informs: []string{"N-0004"}, Gist: "old alpha", Reason: "alpha body"},
		store.Note{ID: "N-0002", Title: "Bravo", When: []string{"bash:make"}, Components: []string{"server"}, Informs: []string{"N-0004"}, Reason: "bravo body"},
		store.Note{ID: "N-0003", Title: "Charlie", When: []string{"edit:c/**"}, Components: []string{"cli"}, Informs: []string{"N-0004"}, Gist: "old charlie", Reason: "charlie body"},
		store.Note{ID: "N-0004", Title: "Delta", Reason: "delta body"})
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "merge", Target: "N-0001,N-0002", Title: "One note", Text: "The joined body.", Gist: "Do both.", Reason: "r", From: store.DreamFromNotes, NoteHashes: noteHashes(t, repo, "N-0001", "N-0002")},
		store.DreamProposal{Kind: "supersede", Target: "N-0003", Text: "Short.", Gist: "Do charlie.", Reason: "r", From: store.DreamFromNotes, NoteHashes: noteHashes(t, repo, "N-0003")})
	for ref, want := range map[string]store.Note{
		"1": {Title: "One note", Gist: "Do both.", When: []string{"edit:a/**", "bash:make"}, Components: []string{"cli", "server"}, Informs: []string{"N-0004"}},
		"2": {Title: "Charlie", Gist: "Do charlie.", When: []string{"edit:c/**"}, Components: []string{"cli"}, Informs: []string{"N-0004"}},
	} {
		got, err := AcceptDream(repo, proj, cache, nil, ref, "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		n, _ := store.LoadNote(repo, got.ID)
		if n.State != domain.NoteActive || n.Title != want.Title || n.Gist != want.Gist || !reflect.DeepEqual(n.When, want.When) || !reflect.DeepEqual(n.Components, want.Components) || !reflect.DeepEqual(n.Informs, want.Informs) {
			t.Errorf("accept %s made %+v, want %+v", ref, n, want)
		}
	}
}

// F-0730 crit. 4, 5, 6: each note a live proposal of the pass changes brings
// what the cards answered, on a machine that measured nothing too; a stale one
// and one of the sessions bring none, and an unreadable log is said.
func TestDreamViews_WhatTheCardsAnswered(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body"}, store.Note{ID: "N-0002", Title: "Bravo", Reason: "bravo body"}, store.Note{ID: "N-0003", Title: "Charlie", Reason: "charlie body"})
	h := noteHashes(t, repo, "N-0001", "N-0002", "N-0003")
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "merge", Target: "N-0001,N-0002", Text: "one", From: store.DreamFromNotes, NoteHashes: map[string]string{"N-0001": h["N-0001"], "N-0002": h["N-0002"]}},
		store.DreamProposal{Kind: "retire", Target: "N-0003", From: store.DreamFromNotes, Why: "in-code", NoteHashes: map[string]string{"N-0003": h["N-0003"]}},
		store.DreamProposal{Kind: "retire", Target: "N-0001", Text: "said in 3 sessions"})
	if _, err := AddErrata(repo, proj, "N-0003", "it changed", "human"); err != nil {
		t.Fatal(err)
	}
	answerCard(t, repo, "F-0001", 1, "", "N-0001,N-0003", `{"N-0001":["prompt","link"],"N-0003":["link"]}`)
	views, err := DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 3 {
		t.Fatalf("%d views, %v", len(views), err)
	}
	merge, sessions, stale := views[0], views[1], views[2]
	want := NoteCards{Noise: 1, NoiseCards: []string{"F-0001"}, Feedback: []ContextFeedback{{"link", 0, 1, 0}, {"prompt", 0, 1, 0}}}
	if len(merge.Notes) != 2 || !reflect.DeepEqual(merge.Notes[0].NoteCards, want) || !reflect.DeepEqual(merge.Notes[1].NoteCards, NoteCards{}) || !merge.Unmeasured || merge.FeedbackUnread {
		t.Errorf("merge = %+v", merge)
	}
	if sessions.Notes != nil || sessions.FeedbackUnread || stale.Notes != nil || stale.FeedbackUnread || !stale.Stale() {
		t.Errorf("sessions = %+v, stale = %+v", sessions, stale)
	}
	tornEvents(t, repo)
	views, err = DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 3 {
		t.Fatalf("%d views, %v", len(views), err)
	}
	merge = views[0]
	if !merge.FeedbackUnread || len(merge.Notes) != 2 || !reflect.DeepEqual(merge.Notes[0].NoteCards, NoteCards{}) || views[1].FeedbackUnread || views[2].FeedbackUnread {
		t.Errorf("unread: %+v", views)
	}
}
