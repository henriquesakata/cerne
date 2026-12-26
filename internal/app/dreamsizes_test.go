package app

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0731 crit. 5
func TestAcceptDream_RecordsWhatItDidToTheNotes(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	a, b := dreamNote(t, repo, proj, "Alpha vocabulary"), dreamNote(t, repo, proj, "Bravo vocabulary")
	c, d, e := dreamNote(t, repo, proj, "Charlie vocabulary"), dreamNote(t, repo, proj, "Delta vocabulary"), dreamNote(t, repo, proj, "Echo vocabulary")
	f := dreamNote(t, repo, proj, "Foxtrot vocabulary")
	size := func(id string) int {
		text, err := dreamNoteText(repo, id)
		if err != nil {
			t.Fatal(err)
		}
		return utf8.RuneCountInString(text)
	}
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "retire", Target: a.ID, Text: "Gone.", Reason: "r"},
		store.DreamProposal{Kind: "merge", Target: b.ID + "," + c.ID + "," + d.ID, Title: "All three", Text: "Três em uma.", Reason: "r"},
		store.DreamProposal{Kind: "supersede", Target: e.ID, Title: "Echo, shorter", Text: "Short.", Reason: "r"},
		store.DreamProposal{Kind: "new", Title: "Use go test", Text: "Run go test.", Reason: "r"},
		store.DreamProposal{Kind: "errata", Target: f.ID, Text: "The command changed.", Reason: "r"},
	)
	before := map[string]int{"retire": size(a.ID), "merge": size(b.ID) + size(c.ID) + size(d.ID), "supersede": size(e.ID), "new": 0, "errata": size(f.ID)}
	for i, want := range []struct {
		kind    string
		out, in int
	}{{"retire", 1, 0}, {"merge", 3, 1}, {"supersede", 1, 1}, {"new", 0, 1}, {"errata", 0, 0}} {
		got, err := AcceptDream(repo, proj, cache, nil, strconv.Itoa(i+1), "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		after := 0
		if want.kind != "retire" {
			after = size(got.ID)
		}
		p := dreamEvent(t, repo, "dream.accepted").Payload
		for k, v := range map[string]int{"notes_out": want.out, "notes_in": want.in, "chars_before": before[want.kind], "chars_after": after} {
			if p[k] != strconv.Itoa(v) {
				t.Errorf("%s: %s = %q, want %d", want.kind, k, p[k], v)
			}
		}
		if want.kind == "errata" && after <= before["errata"] {
			t.Errorf("errata: the text did not grow: %d -> %d", before["errata"], after)
		}
	}
}

// F-0731 crit. 5
func TestAcceptDream_AnInstructionChangesNoNote(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	const text = "Run `make test`.\n"
	if err := os.WriteFile(filepath.Join(proj, "AGENTS.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "instruction", Target: "AGENTS.md", Line: "Run `make test`.", Text: "Run `go test`.", Reason: "r"})
	if _, err := AcceptDream(repo, proj, cache, []lint.InstructionFile{{Path: "AGENTS.md", Text: text}}, "1", "", "", ""); err != nil {
		t.Fatal(err)
	}
	p := dreamEvent(t, repo, "dream.accepted").Payload
	for _, k := range []string{"notes_out", "notes_in", "chars_before", "chars_after"} {
		if p[k] != "0" {
			t.Errorf("%s = %q, want 0", k, p[k])
		}
	}
}

// F-0731 crit. 5, 13: a text that cannot be read is not measured, never 0.
func TestAcceptDream_AnUnreadableTextWritesNoSize(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	a := dreamNote(t, repo, proj, "Alpha vocabulary")
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "retire", Target: a.ID, Text: "Gone.", Reason: "r"})
	// a folder where the errata would be: reading them fails
	if err := os.MkdirAll(filepath.Join(repo, "content", "errata", a.ID+".md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); err != nil {
		t.Fatal(err)
	}
	p := dreamEvent(t, repo, "dream.accepted").Payload
	for _, k := range []string{"chars_before", "chars_after"} {
		if v, ok := p[k]; ok {
			t.Errorf("%s = %q, want it absent", k, v)
		}
	}
	if p["notes_out"] != "1" {
		t.Errorf("notes_out = %q", p["notes_out"])
	}
}
