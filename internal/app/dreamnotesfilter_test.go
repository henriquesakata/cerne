package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// notesFilterFixture is a project with a versioned file, a link to it, a file
// git does not know, one outside the repository, four active notes, a retired
// one, a decision and a delivered card.
func notesFilterFixture(t *testing.T) (repo, proj string, pass DreamNotesPass) {
	t.Helper()
	repo, proj, cache := notesProject(t, map[string]string{"a.go": "package a\n\nfunc Retry() { backoff(3) }\r\n}\n", "tok.txt": "password = hunter2hunter2\n", ".docs/notes/N-0001.md": "Retry backs off three times, always.\n"})
	outside := "func Outside() { anything() }\n"
	for _, p := range []string{filepath.Join(proj, "untracked.go"), filepath.Join(filepath.Dir(proj), "outside.go")} {
		if err := os.WriteFile(p, []byte(outside), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("a.go", filepath.Join(proj, "link.go")); err != nil {
		t.Skip("no symlinks here")
	}
	gitIn(t, proj, "add", "link.go")
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Alpha", Reason: "Retry backs off three times, always."},
		store.Note{ID: "N-0002", Title: "Bravo", Reason: "The retry function backs off three times."},
		store.Note{ID: "N-0003", Title: "Charlie", Reason: "Deploy only on Tuesdays, says the owner."},
		store.Note{ID: "N-0004", Title: "Delta", Reason: "Ask before a deploy on a Friday."},
		store.Note{ID: "N-0005", Title: "Echo", State: domain.NoteSuperseded, Reason: "An old note that is retired."})
	err := MutateAndSnapshot(repo, proj, func() (string, error) {
		if err := store.SaveDecision(repo, store.Decision{ID: "D-0001", Title: "Any day", State: domain.DecisionActive}); err != nil {
			return "", err
		}
		for path, text := range map[string]string{
			"content/decisions/D-0001.md":       "We deploy on any day of the week.\n",
			"content/features/F-0001/spec.md":   "The spec says a deploy may run on Mondays.\n",
			"content/features/F-0001/result.md": "The result of the card.\n",
		} {
			p := filepath.Join(repo, filepath.FromSlash(path))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return "", err
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				return "", err
			}
		}
		return "cerne: seed docs", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	pass, _, err = BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return repo, proj, pass
}

func rawNotes(t *testing.T, answer string) []RawDreamNote {
	t.Helper()
	raw, err := ParseDreamNotes(answer)
	if err != nil {
		t.Fatalf("%v\n%s", err, answer)
	}
	return raw
}

// F-0724 crit. 5, 6: each kind of evidence that holds is queued, each one that
// does not is dropped with its reason.
func TestFilterDreamNotes_EveryProofAndEveryDrop(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	const inCode = `{"file":"a.go","text":"func Retry() { backoff(3) }"}`
	retire := func(target, why, proof string) string {
		return fmt.Sprintf(`{"kind":"retire","target":%q,"why":%q,"proof":[%s],"reason":"r"}`, target, why, proof)
	}
	file := func(path, text string) string { return fmt.Sprintf(`{"file":%q,"text":%q}`, path, text) }
	const merge = `{"kind":"merge","target":"N-0003, N-0004","text":"Deploys: ask first, never on Fridays.","gist":"Ask before a deploy.","removed":["Tuesdays"],"reason":"r",` +
		`"proof":[{"note":"N-0003","text":"Deploy only on Tuesdays"},{"note":"N-0004","text":"Ask before a deploy"}]}`
	const shorten = `{"kind":"supersede","target":"N-0001","text":"Retry gives up after three.","gist":"Do not retry by hand.","removed":[],"reason":"r"}`
	with := func(s, old, repl string) string {
		if !strings.Contains(s, old) {
			t.Fatalf("no %s in %s", old, s)
		}
		return strings.Replace(s, old, repl, 1)
	}
	for name, tc := range map[string]struct{ answer, drop string }{
		"in-code":                             {retire("N-0001", "in-code", inCode), ""},
		"in-code across a CRLF":               {retire("N-0001", "in-code", file("a.go", "func Retry() { backoff(3) }\n}")), ""},
		"outdated by a file":                  {retire("N-0001", "outdated", `{"note":"N-0001","text":"Retry backs off three"},`+inCode), ""},
		"outdated by a decision":              {retire("N-0003", "outdated", `{"note":"N-0003","text":"Deploy only on Tuesdays"},{"entity":"D-0001","text":"deploy on any day of the week"}`), ""},
		"outdated by the spec of a card":      {retire("N-0003", "outdated", `{"note":"N-0003","text":"Deploy only on Tuesdays"},{"entity":"F-0001","text":"a deploy may run on Mondays"}`), ""},
		"outdated by another note":            {retire("N-0003", "outdated", `{"note":"N-0003","text":"Deploy only on Tuesdays"},{"entity":"N-0004","text":"Ask before a deploy"}`), ""},
		"duplicate":                           {retire("N-0001", "duplicate", `{"note":"N-0002"}`), ""},
		"merge":                               {merge, ""},
		"supersede with nothing left out":     {shorten, ""},
		"unknown kind":                        {with(shorten, "supersede", "errata"), DreamDropKind},
		"a retired note":                      {retire("N-0005", "in-code", inCode), DreamDropTarget},
		"no such note":                        {retire("N-0099", "in-code", inCode), DreamDropTarget},
		"a path for a target":                 {retire("../N-0001", "in-code", inCode), DreamDropTarget},
		"two targets to retire":               {retire("N-0001,N-0002", "in-code", inCode), DreamDropTarget},
		"no why":                              {retire("N-0001", "", inCode), DreamDropNoWhy},
		"little use is no why":                {retire("N-0001", "unused", inCode), DreamDropNoWhy},
		"noise is no why":                     {retire("N-0001", "noise", inCode), DreamDropNoWhy}, // F-0730 crit. 3
		"no reason":                           {with(retire("N-0001", "in-code", inCode), `"reason":"r"`, `"reason":" "`), DreamDropNoReason},
		"no proof":                            {retire("N-0001", "in-code", ""), DreamDropNoProof},
		"a proof of nowhere":                  {retire("N-0001", "in-code", `{"text":"func Retry() { backoff(3) }"}`), DreamDropNoProof},
		"in-code quoting only the note":       {retire("N-0001", "in-code", `{"note":"N-0001","text":"Retry backs off three"}`), DreamDropNoProof},
		"a quote that is not there":           {retire("N-0001", "in-code", file("a.go", "func Retry() { backoff(4) }")), DreamDropQuote},
		"one good quote and one bad":          {retire("N-0001", "in-code", inCode+","+file("a.go", "func Retry() { backoff(4) }")), DreamDropQuote},
		"a quote too short":                   {retire("N-0001", "in-code", file("a.go", "}")), DreamDropShortQuote},
		"spaces do not make a quote":          {retire("N-0001", "in-code", file("a.go", "package a\n\nfunc")), ""},
		"a short quote padded":                {retire("N-0001", "in-code", file("a.go", "a\n\nfunc")), DreamDropShortQuote},
		"a file out of git":                   {retire("N-0001", "in-code", file("untracked.go", "func Outside() { anything() }")), DreamDropFile},
		"a file out of the repository":        {retire("N-0001", "in-code", file("../outside.go", "func Outside() { anything() }")), DreamDropFile},
		"an absolute path":                    {retire("N-0001", "in-code", file(filepath.Join(proj, "a.go"), "func Retry() { backoff(3) }")), DreamDropFile},
		"the note's own projection":           {retire("N-0001", "in-code", file(".docs/notes/N-0001.md", "Retry backs off three times")), DreamDropFile},
		"a link":                              {retire("N-0001", "in-code", file("link.go", "func Retry() { backoff(3) }")), DreamDropFile},
		"a secret in the quote":               {retire("N-0001", "in-code", file("tok.txt", "password = hunter2hunter2")), DreamDropSecret},
		"outdated without quoting the note":   {retire("N-0001", "outdated", inCode), DreamDropNoProof},
		"outdated without what contradicts":   {retire("N-0001", "outdated", `{"note":"N-0001","text":"Retry backs off three"}`), DreamDropNoProof},
		"outdated by itself":                  {retire("N-0001", "outdated", `{"note":"N-0001","text":"Retry backs off three"},{"entity":"N-0001","text":"backs off three times"}`), DreamDropNoProof},
		"an entity that does not exist":       {retire("N-0003", "outdated", `{"note":"N-0003","text":"Deploy only on Tuesdays"},{"entity":"D-0009","text":"deploy on any day of the week"}`), DreamDropEntity},
		"an entity that is a path":            {retire("N-0003", "outdated", `{"note":"N-0003","text":"Deploy only on Tuesdays"},{"entity":"D-0001/../D-0001","text":"deploy on any day of the week"}`), DreamDropEntity},
		"contradicted by a retired note":      {retire("N-0003", "outdated", `{"note":"N-0003","text":"Deploy only on Tuesdays"},{"note":"N-0005","text":"An old note that is retired"}`), DreamDropEntity},
		"a duplicate of itself":               {retire("N-0001", "duplicate", `{"note":"N-0001"}`), DreamDropNoProof},
		"a duplicate of a retired note":       {retire("N-0001", "duplicate", `{"note":"N-0005"}`), DreamDropEntity},
		"a duplicate that quotes what is not": {retire("N-0001", "duplicate", `{"note":"N-0002","text":"the words are not there"}`), DreamDropQuote},
		"a merge of one":                      {with(merge, "N-0003, N-0004", "N-0003"), DreamDropTarget},
		"a merge of the same twice":           {with(merge, "N-0003, N-0004", "N-0003,N-0003"), DreamDropTarget},
		"a merge with a retired one":          {with(merge, "N-0003, N-0004", "N-0003,N-0005"), DreamDropTarget},
		"a merge that quotes only one":        {with(merge, `,{"note":"N-0004","text":"Ask before a deploy"}`, ""), DreamDropNoProof},
		"no text":                             {with(shorten, "Retry gives up after three.", ""), DreamDropText},
		"no gist":                             {with(shorten, "Do not retry by hand.", ""), DreamDropGist},
		"a gist too long":                     {with(shorten, "Do not retry by hand.", strings.Repeat("a", 161)), DreamDropGist},
		"no removed list":                     {with(shorten, `"removed":[],`, ""), DreamDropRemoved},
		"a secret in the new text":            {with(shorten, "after three.", "after token=abc123def."), DreamDropSecret},
		"a new text with what cerne hid":      {with(shorten, "after three.", "after [redacted]."), DreamDropSecret},
	} {
		t.Run(name, func(t *testing.T) {
			kept, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, "["+tc.answer+"]"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.drop == "" {
				if len(kept) != 1 || len(dropped) != 0 {
					t.Fatalf("kept %d, dropped %v; want it kept", len(kept), dropped)
				}
				p := kept[0]
				if p.From != store.DreamFromNotes || p.Status != store.DreamOpen || p.Scope != "project" || p.Reason != "r" || p.Sessions == nil || p.Excerpts == nil || p.NoteHashes[dreamTargets(p)[0]] == "" {
					t.Fatalf("kept = %+v", p)
				}
				return
			}
			if len(kept) != 0 || len(dropped) != 1 || len(dropped[tc.drop]) != 1 {
				t.Fatalf("kept %d, dropped %v; want %s", len(kept), dropped, tc.drop)
			}
		})
	}
}

// F-0724 crit. 5, 6: what is queued carries the evidence, the gist, what left,
// and the marks of its notes, the one that stays included.
func TestFilterDreamNotes_KeepsWhatThePersonDecidesWith(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	kept, _, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, `[
		{"kind":"retire","target":"N-0001","why":"duplicate","proof":[{"note":"N-0001","text":"Retry backs off three"},{"note":"N-0002","text":"backs off three times"}],"reason":"r"},
		{"kind":"merge","target":"N-0004,N-0003","title":"Deploys","text":"Ask first.","gist":" Ask  first. ","removed":["Tuesdays"," "],"reason":"r","proof":[{"note":"N-0003","text":"Deploy only on Tuesdays"},{"note":"N-0004","text":"Ask before a deploy"}]}]`))
	if err != nil || len(kept) != 2 {
		t.Fatalf("kept %+v, %v", kept, err)
	}
	if p := kept[0]; p.Why != "duplicate" || p.Proof[0].Note != "N-0002" || len(p.NoteHashes) != 2 || p.NoteHashes["N-0002"] != pass.Hashes["N-0002"] {
		t.Errorf("duplicate = %+v; want the note that stays first, with its mark", p)
	}
	if p := kept[1]; p.Target != "N-0004,N-0003" || p.Title != "Deploys" || p.Gist != "Ask first." || !reflect.DeepEqual(p.Removed, []string{"Tuesdays"}) || len(p.Proof) != 2 || len(p.NoteHashes) != 2 {
		t.Errorf("merge = %+v", p)
	}
}

// F-0724 crit. 5: two notes that repeat each other never both leave, whatever
// the order, and neither does the one that stays, by another proposal.
func TestFilterDreamNotes_TheNoteThatStaysStays(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	dup := func(a, b string) string {
		return fmt.Sprintf(`{"kind":"retire","target":%q,"why":"duplicate","proof":[{"note":%q}],"reason":"r"}`, a, b)
	}
	inCode := `{"kind":"retire","target":"N-0002","why":"in-code","proof":[{"file":"a.go","text":"func Retry() { backoff(3) }"}],"reason":"r"}`
	for name, tc := range map[string]struct {
		answer, kept string
	}{
		"each of the other":          {dup("N-0001", "N-0002") + "," + dup("N-0002", "N-0001"), "N-0001"},
		"the other leaves later":     {dup("N-0001", "N-0002") + "," + inCode, "N-0002"},
		"the other left before":      {inCode + "," + dup("N-0001", "N-0002"), "N-0002"},
		"a chain":                    {dup("N-0001", "N-0002") + "," + dup("N-0002", "N-0003"), "N-0001"},
		"a refused one does not act": {dup("N-0001", "N-0002") + "," + strings.Replace(inCode, "backoff(3)", "backoff(4)", 1), "N-0001"},
	} {
		kept, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, "["+tc.answer+"]"))
		if err != nil || len(kept) != 1 || kept[0].Target != tc.kept {
			t.Errorf("%s: kept %+v, dropped %v, %v; want only %s", name, kept, dropped, err, tc.kept)
		}
	}
}

// F-0724 crit. 5: the parts of one review may come in two ingestions: the open
// proposals of the first count for the second, in both orders, while they hold.
func TestIngestDreamNotes_TheNoteThatStaysStaysAcrossIngestions(t *testing.T) {
	const dup = `[{"kind":"retire","target":"N-0002","why":"duplicate","proof":[{"note":"N-0001"}],"reason":"r"}]`
	const keeper = `[{"kind":"retire","target":"N-0001","why":"in-code","proof":[{"file":"a.go","text":"func Retry() { backoff(3) }"}],"reason":"r"}]`
	const chain = `[{"kind":"retire","target":"N-0001","why":"duplicate","proof":[{"note":"N-0003"}],"reason":"r"}]`
	for name, tc := range map[string]struct{ first, second, dropped string }{
		"the one that stays leaves later":  {dup, keeper, "N-0001"},
		"the one that stays leaves before": {keeper, dup, "N-0002"},
		"it repeats a third":               {dup, chain, "N-0001"},
	} {
		t.Run(name, func(t *testing.T) {
			repo, proj, pass := notesFilterFixture(t)
			ingest := func(answer string) DreamNotesIngest {
				t.Helper()
				got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, answer), DreamRun{}, time.Now())
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			if got := ingest(tc.first); len(got.Queued) != 1 {
				t.Fatalf("first = %+v", got)
			}
			if got := ingest(tc.second); len(got.Queued) != 0 || !reflect.DeepEqual(got.Dropped, map[string][]string{DreamDropKeeper: {tc.dropped}}) {
				t.Fatalf("second = %+v; want %s dropped", got, tc.dropped)
			}
			if _, err := RejectDream(repo, proj, t.TempDir(), "1", "no"); err != nil {
				t.Fatal(err)
			}
			if got := ingest(tc.second); len(got.Queued) != 1 {
				t.Errorf("once the first is rejected = %+v; want it queued", got)
			}
		})
	}
}

// F-0724 crit. 10: a proposal is stale too when what contradicts its note is not
// there any more: the quoted note left or changed, or the quote left the
// entity. The rest of the entity may change.
func TestDreamStale_WhatTheProofQuotes(t *testing.T) {
	const quoted = `{"note":"N-0003","text":"Deploy only on Tuesdays"}`
	const byNote = quoted + `,{"note":"N-0004","text":"Ask before a deploy"}`
	const byCard = quoted + `,{"entity":"F-0001","text":"a deploy may run on Mondays"}`
	spec := func(text string) func(t *testing.T, repo, proj string) error {
		return func(t *testing.T, repo, proj string) error {
			return MutateAndSnapshot(repo, proj, func() (string, error) {
				return "cerne: edit", os.WriteFile(filepath.Join(repo, "content", "features", "F-0001", "spec.md"), []byte(text), 0o644)
			})
		}
	}
	for name, tc := range map[string]struct {
		proof     string
		act       func(t *testing.T, repo, proj string) error
		note, why string
	}{
		"the quoted note changed": {byNote, func(t *testing.T, repo, proj string) error {
			_, err := AddErrata(repo, proj, "N-0004", "Not any more.", "human")
			return err
		}, "N-0004", DreamStaleChanged},
		"the quoted note left": {byNote, func(t *testing.T, repo, proj string) error {
			_, err := transitionNote(repo, proj, "N-0004", "", "gone", nil, false)
			return err
		}, "N-0004", DreamStaleInactive},
		"the quote left the card":    {byCard, spec("Never on Mondays.\n"), "F-0001", DreamStaleChanged},
		"the card changed elsewhere": {byCard, spec("The spec says a deploy may run on Mondays.\n\n- [x] done\n"), "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			repo, proj, pass := notesFilterFixture(t)
			got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, `[{"kind":"retire","target":"N-0003","why":"outdated","proof":[`+tc.proof+`],"reason":"r"}]`), DreamRun{}, time.Now())
			if err != nil || len(got.Queued) != 1 {
				t.Fatalf("queued %+v, %v", got, err)
			}
			if note, why := DreamStale(repo, proj, got.Queued[0]); why != "" {
				t.Fatalf("stale at birth: %s %s", note, why)
			}
			if err := tc.act(t, repo, proj); err != nil {
				t.Fatal(err)
			}
			if note, why := DreamStale(repo, proj, got.Queued[0]); note != tc.note || why != tc.why {
				t.Errorf("stale = %q %q, want %q %q", note, why, tc.note, tc.why)
			}
			_, err = AcceptDream(repo, proj, t.TempDir(), nil, "1", "", "", "")
			n, _ := store.LoadNote(repo, "N-0003")
			if stale := tc.why != ""; errors.Is(err, ErrDreamStale) != stale || (n.State == domain.NoteActive) != stale {
				t.Errorf("accept: %v, N-0003 is %s", err, n.State)
			}
		})
	}
}

// F-0724 crit. 11: the same action on the same notes, open or rejected, is not
// queued again while their text is the same.
func TestIngestDreamNotes_ARejectedProposalDoesNotComeBackForTheSameText(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	cache := t.TempDir()
	answer := rawNotes(t, `[{"kind":"retire","target":"N-0001","why":"in-code","proof":[{"file":"a.go","text":"func Retry() { backoff(3) }"}],"reason":"r"},
		{"kind":"retire","target":"N-0001","why":"in-code","proof":[{"file":"a.go","text":"func Retry() { backoff(3) }"}],"reason":"twice in one answer"},
		{"kind":"left_out","text":"N-0003: the owner's rule","reason":"the code does not say it"}]`)
	ingest := func(pass DreamNotesPass) DreamNotesIngest {
		t.Helper()
		got, err := IngestDreamNotes(repo, proj, pass, []int{1}, answer, DreamRun{}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := ingest(pass)
	if got.Received != 2 || len(got.Queued) != 1 || got.Queued[0].N != 1 || len(got.Dropped[DreamDropAlready]) != 1 || got.LeftOutTotal != 1 || len(got.LeftOut) != 1 {
		t.Fatalf("first = %+v", got)
	}
	if got := ingest(pass); len(got.Queued) != 0 || len(got.Dropped[DreamDropAlready]) != 2 {
		t.Fatalf("while it is open = %+v", got)
	}
	if _, err := RejectDream(repo, proj, cache, "1", "it stays"); err != nil {
		t.Fatal(err)
	}
	if got := ingest(pass); len(got.Queued) != 0 || len(got.Dropped[DreamDropRejected]) != 2 {
		t.Fatalf("once rejected = %+v", got)
	}
	if _, err := AddErrata(repo, proj, "N-0001", "It changed.", "human"); err != nil {
		t.Fatal(err)
	}
	if got := ingest(pass); len(got.Queued) != 0 || len(got.Dropped[DreamDropNoteChanged]) != 2 {
		t.Fatalf("against a pass older than the text = %+v", got)
	}
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := ingest(pass); len(got.Queued) != 1 || got.Queued[0].N != 2 {
		t.Fatalf("with another text = %+v; want it queued as #2", got)
	}
}

// F-0724 crit. 7, 12: the pass over the notes leaves its own event and changes no note, and
// the reminder of the sessions' pass still comes.
func TestIngestDreamNotes_ItsOwnEventAndNoNoteChanges(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	before, _ := store.LoadAllNotes(repo)
	answer := rawNotes(t, `[{"kind":"retire","target":"N-0001","why":"in-code","proof":[{"file":"a.go","text":"func Retry() { backoff(3) }"}],"reason":"r"},{"kind":"retire","target":"N-0002","why":"in-code","reason":"r"}]`)
	if _, err := IngestDreamNotes(repo, proj, pass, []int{1}, answer, DreamRun{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if after, _ := store.LoadAllNotes(repo); !reflect.DeepEqual(before, after) {
		t.Error("the ingestion changed the notes")
	}
	ev := dreamEvent(t, repo, "dream.notes_ingested")
	if ev == nil || ev.EntityID != "dream" || ev.Payload["accepted"] != "1" || ev.Payload["received"] != "2" || ev.Payload["dropped"] != "no-proof: 1" || ev.Payload["parts"] != "1" || ev.Payload["answered"] != "1" || ev.Payload["notes"] != "4" {
		t.Fatalf("event = %+v", ev)
	}
	if dreamEvent(t, repo, "dream.ingested") != nil {
		t.Error("the event of the sessions' pass was written: its weekly reminder would go quiet")
	}
}

// F-0724 crit. 7: the evidence of this pass counts for nothing in the one over
// the sessions, which still asks for 3 of them.
func TestFilterDreamProposals_StillAsksForThreeSessions(t *testing.T) {
	repo, proj, _ := notesFilterFixture(t)
	pass := DreamPass{}
	for _, id := range []string{"s1", "s2"} {
		pass.Sessions = append(pass.Sessions, DreamSession{ID: id, Text: "retry is in the code"})
	}
	raw, err := ParseDreamProposals(`[{"kind":"retire","scope":"project","target":"N-0001","text":"in the code","why":"in-code","removed":"x","gist":3,"proof":"a.go",
		"excerpts":[{"session":"s1","text":"retry is in the code"},{"session":"s2","text":"retry is in the code"}]}]`)
	if err != nil {
		t.Fatalf("the fields of the other pass broke the reading of this one: %v", err)
	}
	kept, dropped, err := FilterDreamProposals(repo, pass, nil, raw)
	if err != nil || len(kept) != 0 || dropped[DreamDropFewSessions] != 1 {
		t.Fatalf("kept %d, dropped %v, %v; want %s", len(kept), dropped, err, DreamDropFewSessions)
	}
	_ = proj
	if js, _ := json.Marshal(raw[0]); strings.Contains(string(js), "a.go") {
		t.Errorf("raw = %s", js)
	}
}
