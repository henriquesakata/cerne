package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// Two notes, a decision and CLAUDE.md that disagree about the deploy day.
const (
	conflictN1    = "Deploy only on Tuesdays, says the owner."
	conflictN2    = "Deploy on any day of the week, Friday included."
	conflictD     = "We freeze deploys on every Monday."
	conflictClaud = "Deploy whenever the pipeline is green."
	conflictRule  = "Only the   on-call person may deploy."
)

func conflictFixture(t *testing.T) (repo, proj, cache string, pass DreamNotesPass) {
	t.Helper()
	repo, proj, cache = notesProject(t, map[string]string{"CLAUDE.md": "# Rules\n\n" + conflictClaud + "\npassword = hunter2hunter2\n" + conflictRule + "\n", "a.go": "package a\n"})
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Alpha", Reason: conflictN1},
		store.Note{ID: "N-0002", Title: "Bravo", Reason: conflictN2},
		store.Note{ID: "N-0003", Title: "Echo", State: "superseded", Reason: "An old note that is retired."})
	conflictDecision(t, repo, proj, "D-0001", "active", "## Decision\n\n"+conflictD+"\n\n## Consequences\n\nOutside the decision section.\n", time.Now())
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now(), conflictInstr(t, proj)...)
	if err != nil {
		t.Fatal(err)
	}
	return repo, proj, cache, pass
}

func conflictInstr(t *testing.T, proj string) []lint.InstructionFile {
	t.Helper()
	return []lint.InstructionFile{{Path: "CLAUDE.md", Text: readFile(t, proj, "CLAUDE.md")}}
}

// sideNote is a side on a note: other, its gist and removed list are the new
// text of the OTHER side.
func side(id, quote, other string) map[string]any {
	return map[string]any{"id": id, "quote": quote, "other": other, "stake": "The deploy job has to change.", "gist": "Deploy day.", "removed": []string{}}
}

func conflictRaw(t *testing.T, sides ...map[string]any) string {
	t.Helper()
	data, err := json.Marshal([]any{map[string]any{"kind": "conflict", "question": "Which day may a deploy run?", "sides": sides, "reason": "They give different days.", "settle": "Read the deploy job."}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func twoNotes(t *testing.T) string {
	return conflictRaw(t, side("N-0001", conflictN1, "Bravo now says Tuesdays."), side("N-0002", conflictN2, "Alpha now says any day."))
}

// F-0735 crit. 4
func TestFilterDreamNotes_Conflict(t *testing.T) {
	repo, proj, _, pass := conflictFixture(t)
	good := side("N-0001", conflictN1, "Say Tuesdays there.")
	with := func(m map[string]any, k string, v any) map[string]any {
		out := map[string]any{}
		for key, val := range m {
			out[key] = val
		}
		out[k] = v
		return out
	}
	two := side("N-0002", conflictN2, "Alpha now says any day.")
	dec := side("D-0001", conflictD, "Alpha now says Mondays are frozen.")
	file := side("CLAUDE.md", conflictClaud, "Alpha now says any green pipeline.")
	for _, c := range []struct {
		name, drop string
		sides      []map[string]any
	}{
		{"two notes", "", []map[string]any{good, two}},
		{"note and decision", "", []map[string]any{good, dec}},
		{"instruction and note", "", []map[string]any{file, good}},
		{"one side", DreamDropSides, []map[string]any{good}},
		{"three sides", DreamDropSides, []map[string]any{good, two, dec}},
		{"same side twice", DreamDropSameSides, []map[string]any{good, good}},
		{"no note", DreamDropNoNote, []map[string]any{dec, file}},
		{"not literal", DreamDropQuote, []map[string]any{good, with(two, "quote", "Deploy on any day of the month.")}},
		{"no quote", DreamDropQuote, []map[string]any{good, with(two, "quote", "")}},
		{"short quote", DreamDropShortQuote, []map[string]any{good, with(two, "quote", "Deploy on")}},
		{"outside the decision section", DreamDropQuote, []map[string]any{good, with(dec, "quote", "Outside the decision section.")}},
		{"secret quote", DreamDropSecret, []map[string]any{good, with(file, "quote", "password = hunter2hunter2")}},
		{"retired note", DreamDropSide, []map[string]any{good, side("N-0003", "An old note that is retired.", "x")}},
		{"unknown decision", DreamDropSide, []map[string]any{good, with(dec, "id", "D-0009")}},
		{"file not shown", DreamDropSide, []map[string]any{good, side("a.go", "package a // whatever", "x")}},
		{"no stake", DreamDropNoStake, []map[string]any{good, with(two, "stake", " ")}},
		{"no other text", DreamDropNoOther, []map[string]any{good, with(two, "other", " ")}},
		{"no other line", DreamDropNoOther, []map[string]any{with(good, "other", ""), dec}},
		{"secret in other", DreamDropSecret, []map[string]any{good, with(two, "other", "password = hunter2hunter2")}},
		{"secret in other line", DreamDropSecret, []map[string]any{with(good, "other", "password = hunter2hunter2"), dec}},
		{"bad gist", DreamDropGist, []map[string]any{with(good, "gist", ""), two}},
		{"no removed list", DreamDropRemoved, []map[string]any{with(good, "removed", nil), two}},
	} {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, conflictRaw(t, c.sides...))
		if c.drop != "" {
			if len(kept) != 0 || len(dropped[c.drop]) != 1 {
				t.Errorf("%s: kept %d, dropped %v, want %s", c.name, len(kept), dropped, c.drop)
			}
			continue
		}
		if len(kept) != 1 {
			t.Errorf("%s: dropped %v", c.name, dropped)
		}
	}

	kept, _ := triggerFilter(t, repo, proj, pass, nil, conflictRaw(t, dec, good))
	p := kept[0]
	if p.Settle != "Read the deploy job." || p.Target != "N-0001" || p.Question != "Which day may a deploy run?" || len(p.Sides) != 2 || p.Sides[0].ID != "D-0001" || p.Sides[0].Quote != conflictD ||
		p.Sides[1].Other != "Say Tuesdays there." || p.Sides[1].Stake != "The deploy job has to change." || p.NoteHashes["N-0001"] != pass.Hashes["N-0001"] || len(p.NoteHashes) != 1 {
		t.Errorf("kept %+v", p)
	}
	for name, drop := range map[string]string{`"question":""`: DreamDropNoQuestion, `"reason":""`: DreamDropNoReason, `"settle":""`: DreamDropNoSettle} {
		raw := twoNotes(t)
		key, _, _ := strings.Cut(name, ":")
		i := strings.Index(raw, key+`:"`) + len(key) + 2
		j := i + strings.Index(raw[i:], `"`)
		_, dropped := triggerFilter(t, repo, proj, pass, nil, raw[:i]+raw[j:])
		if len(dropped[drop]) != 1 {
			t.Errorf("%s: %v", name, dropped)
		}
	}
}

// F-0735 crit. 4: neither new field ever carries a secret.
func TestFilterDreamNotes_ConflictSecretsInStakeAndSettle(t *testing.T) {
	repo, proj, _, pass := conflictFixture(t)
	raw := strings.NewReplacer("Read the deploy job.", "password = hunter2hunter2", "The deploy job has to change.", "token = hunter2hunter2").Replace(twoNotes(t))
	kept, dropped := triggerFilter(t, repo, proj, pass, nil, raw)
	if len(kept) != 1 || strings.Contains(kept[0].Settle+kept[0].Sides[0].Stake+kept[0].Sides[1].Stake, "hunter2") {
		t.Errorf("kept %+v, dropped %v", kept, dropped)
	}
}

// F-0735 crit. 4: the same pair does not come back while it waits, nor once a
// person rejected or accepted it with the same texts, in either order.
func TestFilterDreamNotes_ConflictDoesNotComeBack(t *testing.T) {
	repo, proj, _, pass := conflictFixture(t)
	n1, n2 := side("N-0001", conflictN1, "Say Tuesdays there."), side("N-0002", conflictN2, "Say any day there.")
	dec := side("D-0001", conflictD, "Say Mondays are frozen.")
	for _, pair := range [][]map[string]any{{n1, n2}, {n1, dec}} {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, conflictRaw(t, pair...))
		if len(kept) != 1 {
			t.Fatalf("%v", dropped)
		}
		reversed := conflictRaw(t, pair[1], pair[0])
		for status, reason := range map[string]string{store.DreamOpen: DreamDropAlready, store.DreamAccepted: DreamDropAlready, store.DreamRejected: DreamDropRejected} {
			was := kept[0]
			was.Status = status
			if again, d := triggerFilter(t, repo, proj, pass, []store.DreamProposal{was}, reversed); len(again) != 0 || len(d[reason]) != 1 {
				t.Errorf("%s again = %+v, %v", status, again, d)
			}
			for _, id := range strings.Split(was.Target, ",") {
				if lines := dreamNotesDecided(repo, proj, []store.DreamProposal{was}, pass.Hashes)[id]; len(lines) != 1 {
					t.Errorf("%s: not listed under %s", status, id)
				}
			}
		}
	}
	// the same answer twice
	raw := conflictRaw(t, n1, n2)
	raw = raw[:len(raw)-1] + "," + conflictRaw(t, n2, n1)[1:]
	if kept, d := triggerFilter(t, repo, proj, pass, nil, raw); len(kept) != 1 || len(d[DreamDropAlready]) != 1 {
		t.Errorf("twice in one answer: %d, %v", len(kept), d)
	}
	// another pair on the same note is another proposal; a conflict takes no note out
	raw = conflictRaw(t, n1, n2)
	raw = raw[:len(raw)-1] + "," + conflictRaw(t, n1, dec)[1:]
	raw = raw[:len(raw)-1] + `,{"kind":"supersede","target":"N-0001","text":"Shorter.","gist":"g","removed":[],"reason":"r"}]`
	if kept, d := triggerFilter(t, repo, proj, pass, nil, raw); len(kept) != 3 {
		t.Errorf("kept %d, %v", len(kept), d)
	}
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// F-0735 crit. 4: a file, a decision or a long note says many things: another
// contradiction between the same two is another proposal.
func TestFilterDreamNotes_AnotherContradictionOnTheSamePair(t *testing.T) {
	repo, proj, _, pass := conflictFixture(t)
	const n1, rule = "Deploy only on Tuesdays", "Only the on-call person may deploy."
	note, file := side("N-0001", n1+", says the owner.", "x"), side("CLAUDE.md", conflictClaud, "y")
	two := side("N-0002", conflictN2, "z")
	with := func(m map[string]any, quote string) map[string]any {
		out := map[string]any{}
		for k, v := range m {
			out[k] = v
		}
		out["quote"] = quote
		return out
	}
	for name, c := range map[string]struct {
		was, again []map[string]any
		same       bool
	}{
		"another line of the file":   {[]map[string]any{note, file}, []map[string]any{note, with(file, conflictRule)}, false},
		"part of the old line":       {[]map[string]any{note, file}, []map[string]any{note, with(file, "whenever the pipeline is green")}, true},
		"the note quoted otherwise":  {[]map[string]any{note, file}, []map[string]any{with(note, n1), file}, true},
		"other words of both notes":  {[]map[string]any{with(note, n1), with(two, "Deploy on any day")}, []map[string]any{with(note, "Tuesdays, says the owner."), with(two, "Friday included.")}, false},
		"part of each old quote":     {[]map[string]any{note, two}, []map[string]any{with(note, n1), with(two, "Deploy on any day")}, true},
		"a different part of a note": {[]map[string]any{with(note, n1), two}, []map[string]any{with(note, "Tuesdays, says the owner."), two}, false},
	} {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, conflictRaw(t, c.was...))
		if len(kept) != 1 {
			t.Fatalf("%s: %v", name, dropped)
		}
		for _, status := range []string{store.DreamOpen, store.DreamAccepted, store.DreamRejected} {
			was := kept[0]
			was.Status = status
			if again, d := triggerFilter(t, repo, proj, pass, []store.DreamProposal{was}, conflictRaw(t, c.again...)); (len(again) == 0) != c.same {
				t.Errorf("%s, %s: kept %d, %v", name, status, len(again), d)
			}
		}
	}
	// spaces do not tell one quote from another
	was, _ := triggerFilter(t, repo, proj, pass, nil, conflictRaw(t, note, with(file, conflictRule)))
	was[0].Sides[1].Quote = rule
	if again, _ := triggerFilter(t, repo, proj, pass, was, conflictRaw(t, note, with(file, conflictRule))); len(again) != 0 {
		t.Error("the same line with other spacing came back")
	}
	// the request says which contradiction was decided
	was[0].Status = store.DreamRejected
	lines := dreamNotesDecided(repo, proj, was, pass.Hashes)["N-0001"]
	got := renderDreamNote(store.Note{ID: "N-0001"}, "", dreamNoteData{decided: map[string][]store.DreamProposal{"N-0001": lines}})
	for _, want := range []string{`N-0001 "Deploy only on Tuesdays, says the owner."`, `CLAUDE.md "` + rule + `"`, "Do not propose this contradiction again"} {
		if !strings.Contains(got, want) {
			t.Errorf("the request lacks %q:\n%s", want, got)
		}
	}
}

// F-0735 crit. 4: the backend is shared, so a side path that leaves the project
// through a linked folder is never read.
func TestDreamSideText_NeverThroughALink(t *testing.T) {
	repo, proj, _, _ := conflictFixture(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secrets.md"), []byte("Deploy whenever you like, nobody checks."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(proj, "docs")); err != nil {
		t.Skip("no symlinks here")
	}
	if text, ok := dreamSideText(repo, proj, "docs/secrets.md"); ok {
		t.Errorf("read outside the project: %q", text)
	}
	if _, ok := dreamSideText(repo, proj, "CLAUDE.md"); !ok {
		t.Error("a file of the project is not read")
	}
}
