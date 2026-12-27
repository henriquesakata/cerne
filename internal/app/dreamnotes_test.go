package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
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
			if note, why := DreamStale(repo, proj, p); why != "" {
				t.Fatalf("stale before any change: %s %s", note, why)
			}
			if err := tc.change(repo, proj, target, keeper); err != nil {
				t.Fatal(err)
			}
			if note, why := DreamStale(repo, proj, p); note != tc.note(target, keeper) || why != tc.why {
				t.Fatalf("DreamStale = %q, %q; want %q, %q", note, why, tc.note(target, keeper), tc.why)
			}
			head, _ := gitback.HeadSHA(repo)
			if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); !errors.Is(err, ErrDreamStale) {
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
		if _, err := AcceptDream(repo, proj, cache, nil, ref, "", "", ""); !errors.Is(err, ErrDreamStale) {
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
	if _, err := AcceptDream(repo, proj, t.TempDir(), nil, "1", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if n, _ := store.LoadNote(repo, target); n.State != "superseded" || n.SupersededBy != keeper {
		t.Fatalf("%s = %s by %q, want superseded by %s", target, n.State, n.SupersededBy, keeper)
	}
}

// notesProject is a backend with a project under git: files is what the
// project versions.
func notesProject(t *testing.T, files map[string]string) (repo, proj, cache string) {
	t.Helper()
	repo, proj, _ = newFeatureBackend(t)
	gitIn(t, proj, "init", "-q")
	for name, body := range files {
		p := filepath.Join(proj, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, proj, "add", "-f", name)
	}
	return repo, proj, t.TempDir()
}

// seedNotes writes notes N-0001… straight into the clone, in one commit.
func seedNotes(t *testing.T, repo, proj string, notes ...store.Note) {
	t.Helper()
	err := MutateAndSnapshot(repo, proj, func() (string, error) {
		for _, n := range notes {
			body := n.Reason // the body, in a test note
			n.Reason = ""
			if n.State == "" {
				n.State = domain.NoteActive
			}
			if err := store.SaveNote(repo, n); err != nil {
				return "", err
			}
			if err := writeNoteBody(repo, n.ID, n.Title, body); err != nil {
				return "", err
			}
		}
		return "cerne: seed notes", nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func notesFile(part int, ext string) string { return fmt.Sprintf("notes-%d.%s", part, ext) }

// F-0724 crit. 1, 2: with a collection bigger than one part, every active note
// is in the request exactly once and whole, its errata included; every part
// lists all of them; a component that fits is not split; a retired note is out.
func TestBuildDreamNotes_EveryActiveNoteOnceAndWholeAcrossParts(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	long := func(tag string, n int) string {
		return "START-" + tag + " " + strings.Repeat("palavra é ", n/10) + " END-" + tag
	}
	note := func(id, comp, body string) store.Note {
		n := store.Note{ID: id, Title: "Title of " + id, Gist: "Gist of " + id, Reason: body}
		if comp != "" {
			n.Components = []string{comp, "other"}
		}
		return n
	}
	retired := note("N-0009", "alpha", "START-N-0009 END-N-0009")
	retired.State = domain.NoteSuperseded
	seedNotes(t, repo, proj,
		note("N-0001", "beta", long("N-0001", 45_000)), note("N-0002", "alpha", long("N-0002", 40_000)), note("N-0003", "beta", long("N-0003", 45_000)),
		note("N-0004", "alpha", long("N-0004", 40_000)), note("N-0005", "beta", long("N-0005", 45_000)), note("N-0006", "gamma", long("N-0006", 130_000)),
		note("N-0007", "", long("N-0007", 100)), retired)
	if _, err := AddErrata(repo, proj, "N-0007", "The erratum of N-0007.", "human"); err != nil {
		t.Fatal(err)
	}
	pass, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) < 3 || pass.Parts != len(parts) || len(pass.Hashes) != 7 || pass.Hashes["N-0009"] != "" {
		t.Fatalf("%d parts, pass = %+v; want 3 or more over the 7 active notes", len(parts), pass)
	}
	all := strings.Join(parts, "\n")
	in := map[string]int{}
	for i := 1; i <= 7; i++ {
		id := fmt.Sprintf("N-%04d", i)
		body, _ := dreamNoteText(repo, id)
		if n := strings.Count(all, body); n != 1 {
			t.Errorf("the whole text of %s is in the request %d times, want 1", id, n)
		}
		for k, p := range parts {
			if strings.Contains(p, "=== Note "+id+" ===") {
				in[id] = k
			}
			if !strings.Contains(p, "Title of "+id) || !strings.Contains(p, "Gist of "+id) {
				t.Errorf("part %d does not list %s with its title and gist", k+1, id)
			}
		}
	}
	if in["N-0002"] != in["N-0004"] {
		t.Errorf("alpha fits in a part and was split: %v", in)
	}
	if strings.Contains(all, "N-0009") {
		t.Error("a retired note is in the request")
	}
	if !strings.Contains(all, "The erratum of N-0007.") {
		t.Error("the errata are not in the request")
	}
	for i, p := range parts {
		if !strings.Contains(p, notesFile(i+1, "json")) {
			t.Errorf("part %d does not say where its answer goes", i+1)
		}
	}
}

// F-0724 crit. 1: each note brings its gist, triggers, components, links, the
// deliveries and uses of this machine and the files that cite its id, read with
// one git grep; a grep that fails is said, never shown as no citation.
func TestBuildDreamNotes_EachNoteBringsItsUseAndTheFilesThatCiteIt(t *testing.T) {
	repo, proj, cache := notesProject(t, map[string]string{
		"internal/a.go":           "// see N-0001 and N-0001.\n",
		"b.go":                    "// N-0001; RN-0002, N-00021 and X-N-0002 are other ids\n",
		".docs/notes/N-0001.md":   "N-0001 cites N-0002\n",
		"dir with space/ç \"q.go": "// N-0002\n",
	})
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Alpha", Gist: "Do alpha", When: []string{"edit:internal/**"}, Components: []string{"cli"}, Informs: []string{"F-0001"}, Reason: "token=hunter22 stays out"},
		store.Note{ID: "N-0002", Title: "Bravo", Reason: "bravo body"})
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	RecordNoteDeliveries(cache, t0, DeliveryEdit, "a.go", "s1", []string{"N-0001"})
	RecordNoteDeliveries(cache, t0, DeliveryEdit, "a.go", "s2", []string{"N-0001"})
	RecordNoteUse(cache, "N-0001", "s1", t0.Add(time.Minute))
	RecordNoteUse(cache, "N-0001", "s3", t0.Add(time.Minute)) // nobody delivered it there
	_, parts, err := BuildDreamNotes(repo, proj, cache, "Only what hurts.", notesFile, time.Now())
	if err != nil || len(parts) != 1 {
		t.Fatalf("%d parts, %v", len(parts), err)
	}
	for _, want := range []string{"Gist: Do alpha", "Triggers: edit:internal/**", "Components: cli", "Links: F-0001",
		"Use: 2 deliveries, 2 uses (this machine, since 2026-12-01)", "Files that cite it: b.go, internal/a.go\n",
		"Use: 0 deliveries, 0 uses", "Files that cite it: dir with space/ç \"q.go\n", "Only what hurts."} {
		if !strings.Contains(parts[0], want) {
			t.Errorf("the request lacks %q", want)
		}
	}
	if strings.Contains(parts[0], "hunter22") {
		t.Error("a secret went to the request")
	}

	noGit := t.TempDir()
	_, parts, err = BuildDreamNotes(repo, noGit, t.TempDir(), "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(parts[0], "Files that cite it: not read") || strings.Contains(parts[0], "Files that cite it: (none)") || !strings.Contains(parts[0], "Use: not measured on this machine") {
		t.Errorf("with no git and no log the request shows zeros:\n%s", parts[0])
	}
}

// F-0724 crit. 3, 4: the request says what a note is worth keeping for, asks
// the two questions, keeps in doubt, and joins only notes of the same moment.
func TestBuildDreamNotes_TheCriterionIsInEveryPart(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Alpha", Reason: strings.Repeat("a ", 40_000)}, store.Note{ID: "N-0002", Title: "Bravo", Reason: strings.Repeat("b ", 40_000)})
	_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil || len(parts) != 2 {
		t.Fatalf("%d parts, %v", len(parts), err)
	}
	for i, p := range parts {
		for _, want := range []string{
			"it says what the code cannot: a decision of the owner, how the team works, how an outside system behaves, an attempt that failed",
			"Would whoever needs this open the file that explains it anyway?",
			"does it fail before the push, and does its message say the way out?",
			"In doubt, keep it",
			"Few deliveries or uses are no reason to retire",
			"Join only notes that are needed at the same moment",
			"Same subject with different triggers: leave them apart",
			"check that your search works",
		} {
			if !strings.Contains(p, want) {
				t.Errorf("part %d lacks %q", i+1, want)
			}
		}
	}
}

// F-0724 crit. 11: what waits for a person, and what one rejected for the same
// text, is said beside the note; once the text changes it is not.
func TestBuildDreamNotes_SaysWhatWasAlreadyProposed(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body"}, store.Note{ID: "N-0002", Title: "Bravo", Reason: "bravo body"})
	h := noteHashes(t, repo, "N-0001", "N-0002")
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "retire", Target: "N-0001", From: store.DreamFromNotes, NoteHashes: map[string]string{"N-0001": h["N-0001"]}},
		store.DreamProposal{Kind: "merge", Target: "N-0001,N-0002", From: store.DreamFromNotes, NoteHashes: h},
		store.DreamProposal{Kind: "retire", Target: "N-0002"}) // of the sessions: another pass
	if _, err := RejectDream(repo, proj, cache, "1", "the reason I gave"); err != nil {
		t.Fatal(err)
	}
	request := func() string {
		_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
		if err != nil || len(parts) != 1 {
			t.Fatalf("%d parts, %v", len(parts), err)
		}
		return parts[0]
	}
	got := request()
	if strings.Count(got, "Already rejected by a person, for this same text: retire N-0001 (the reason I gave)") != 1 || strings.Count(got, "Already proposed: merge N-0001, N-0002, waiting for a person") != 2 || strings.Contains(got, "retire N-0002") {
		t.Errorf("request = %s", got)
	}
	if _, err := AddErrata(repo, proj, "N-0001", "more", "human"); err != nil {
		t.Fatal(err)
	}
	if got := request(); strings.Contains(got, "Already") {
		t.Errorf("the text changed and the request still says it was proposed:\n%s", got)
	}
}

// tornEvents leaves a line of the event log half written, the one kind the
// read of the cards' answers fails on.
func tornEvents(t *testing.T, repo string) {
	t.Helper()
	p := filepath.Join(repo, "events", "torn.ndjson")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"type":"feature.note_feedback","ent`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F-0730 crit. 1, 2: each note some card answered about says in how many it
// helped and was noise, with or without a delivery measured here; every part
// says how to read it.
func TestBuildDreamNotes_WhatTheCardsAnswered(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Alpha", Reason: strings.Repeat("a ", 40_000)},
		store.Note{ID: "N-0002", Title: "Bravo", Reason: strings.Repeat("b ", 40_000)},
		store.Note{ID: "N-0003", Title: "Charlie", Reason: "charlie body"})
	answerCard(t, repo, "F-0001", 1, "N-0001", "", `{"N-0001":["prompt"]}`)
	answerCard(t, repo, "F-0001", 2, "", "N-0001", `{"N-0001":["prompt","link","component:ui"]}`)
	answerCard(t, repo, "F-0002", 3, "N-0002", "", "")
	answerCard(t, repo, "F-0003", 4, "N-0001", "", `{"N-0001":["prompt"]}`)
	build := func() []string {
		_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
		if err != nil || len(parts) != 2 {
			t.Fatalf("%d parts, %v", len(parts), err)
		}
		return parts
	}
	all := strings.Join(build(), "\n")
	for _, want := range []string{
		"Use: not measured on this machine\nCards: helped on 1 (F-0003), noise on 1 (F-0001). By context: component:ui: helped 0, noise 1; link: helped 0, noise 1; prompt: helped 1, noise 1\n",
		"Use: not measured on this machine\nCards: helped on 1 (F-0002), noise on 0\n",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("the request lacks %q", want)
		}
	}
	if n := strings.Count(all, "\nCards: "); n != 2 {
		t.Errorf("%d Cards lines, want 2: a note nobody answered about has none", n)
	}
	RecordNoteDeliveries(cache, time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), DeliveryEdit, "a.go", "s1", []string{"N-0001"})
	parts := build()
	if all := strings.Join(parts, "\n"); !strings.Contains(all, "since 2026-12-01)\nCards: helped on 1 (F-0003), noise on 1 (F-0001). By") {
		t.Error("measured deliveries moved the Cards line")
	}
	for i, p := range parts {
		for _, want := range []string{
			"A note without the line was not answered by any card.",
			"Noise in a context means the note showed up where it did not serve, not that it is wrong.",
			"A note that was noise in several contexts and never helped is one of the first to check",
			"Noise is never a reason nor a proof for a note to leave.",
		} {
			if !strings.Contains(p, want) {
				t.Errorf("part %d lacks %q", i+1, want)
			}
		}
	}
}

// F-0730 crit. 6: a log of answers that does not open leaves the request as it
// was and says the answers were not read, in place of the rule of the note
// without the line.
func TestBuildDreamNotes_AnswersThatCannotBeRead(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body"})
	build := func() string {
		_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
		if err != nil || len(parts) != 1 {
			t.Fatalf("%d parts, %v", len(parts), err)
		}
		return parts[0]
	}
	before := build()
	answerCard(t, repo, "F-0001", 1, "", "N-0001", "")
	tornEvents(t, repo)
	got := build()
	const unread = "The cards' answers were not read (the event log did not open)"
	if strings.Count(got, unread) != 1 || strings.Contains(got, "\nCards: ") || strings.Contains(got, "was not answered by any card") {
		t.Fatalf("request = %s", got)
	}
	rule := func(s string) string {
		lines := strings.Split(s, "\n")
		return strings.Join(slices.DeleteFunc(lines, func(l string) bool {
			return strings.Contains(l, unread) || strings.Contains(l, "was not answered by any card")
		}), "\n")
	}
	if rule(got) != rule(before) {
		t.Errorf("the rest changed:\n%s\n---\n%s", before, got)
	}
}
