package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// conditionFixture: no note was ever noise. N-0001 has a condition and nothing
// else; N-0002 was found only by search; N-0003 was learned again; N-0004 has
// neither condition nor gist; N-0005 is cited by the result of a delivered card
// that never got it; N-0006 is cited by its spec too.
func conditionFixture(t *testing.T) (repo, proj, cache string) {
	t.Helper()
	repo, proj, cache = notesProject(t, map[string]string{"internal/cli/a.go": "package cli\n"})
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body", When: []string{"edit:internal/cli/**"}, Components: []string{"cli"}},
		store.Note{ID: "N-0002", Title: "Bravo", Reason: "bravo body", When: []string{"bash:git tag"}, Gist: "g2"},
		store.Note{ID: "N-0003", Title: "Charlie", Reason: "charlie body", When: []string{"bash:git push"}, Gist: "g3"},
		store.Note{ID: "N-0004", Title: "Delta", Reason: "delta body", Components: []string{"cli"}},
		store.Note{ID: "N-0005", Title: "Echo", Reason: "echo body", When: []string{"bash:make"}, Gist: "g5"},
		store.Note{ID: "N-0006", Title: "Foxtrot", Reason: "foxtrot body", When: []string{"bash:make"}, Gist: "g6"})
	now := time.Now().UTC()
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		for _, id := range []string{"F-0001", "F-0002", "F-0003"} {
			if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, State: domain.StateDone, CreatedAt: now, UpdatedAt: now}); err != nil {
				return "", err
			}
		}
		for name, body := range map[string]string{"spec.md": "see N-0006", "result.md": "we missed N-0005 and N-0006"} {
			p := FeatureDocPath(repo, "F-0003", name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return "", err
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				return "", err
			}
		}
		return "cerne: seed cards", store.AppendEvent(repo, domain.NewEvent("F-0002", eventLearningsTriaged,
			map[string]string{"reason": "r", "covered_by": "N-0003"}, "human"))
	}); err != nil {
		t.Fatal(err)
	}
	triggerAnswer(t, repo, proj, "F-0001", "N-0001", true, "component:cli")
	triggerAnswer(t, repo, proj, "F-0002", "N-0002", true, "search")
	triggerAnswer(t, repo, proj, "F-0004", "N-0004", true, "component:cli")
	return repo, proj, cache
}

// F-0748 crit. 2: a note without noise is eligible when it has no condition,
// was missed on a card or was learned again; its proposal carries the gist the
// note lacks, the evidence, and the accept writes condition and gist together.
func TestDreamConditionForANoteWithoutNoise(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "human")
	repo, proj, cache := conditionFixture(t)
	pass, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	request := strings.Join(parts, "\n")
	for _, want := range []string{"Missed on: F-0002", "Learned again by: F-0002", "Missed on: F-0003", "always", "subject"} {
		if !strings.Contains(request, want) {
			t.Errorf("the request lacks %q", want)
		}
	}
	for name, tc := range map[string]struct{ target, lists, drop string }{
		"a condition and no evidence": {"N-0001", `"when":["edit:internal/**"],`, DreamDropNoNoise},
		"found only by search":        {"N-0002", `"when":["bash:git tag","bash:git push"],`, ""},
		"learned again, kept":         {"N-0003", `"when":["bash:git push","always"],`, ""},
		"no condition, no gist":       {"N-0004", `"when":["bash:go test"],`, DreamDropGist},
		"subject leaves where helped": {"N-0004", `"when":["subject"],"gist":"g",`, DreamDropHelped},
		"no condition":                {"N-0004", `"when":["edit:internal/cli/**"],"gist":"do it",`, ""},
		"cited by the result":         {"N-0005", `"when":["bash:go test"],`, ""},
		"cited by the spec too":       {"N-0006", `"when":["bash:make","bash:go test"],`, DreamDropNoNoise},
		"only components":             {"N-0004", `"components":[],`, DreamDropNoNoise},
	} {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, triggerRaw(tc.target, tc.lists))
		if tc.drop == "" {
			if len(kept) != 1 {
				t.Errorf("%s: dropped %v", name, dropped)
			}
		} else if len(kept) != 0 || len(dropped[tc.drop]) != 1 {
			t.Errorf("%s: kept %d, dropped %v, want %s", name, len(kept), dropped, tc.drop)
		}
	}
	kept, dropped := triggerFilter(t, repo, proj, pass, nil, triggerRaw("N-0005", `"when":["bash:make","bash:go test"],`))
	if len(kept) != 1 || !slices.Equal(kept[0].Missed, []string{"F-0003"}) {
		t.Fatalf("the evidence goes with the proposal: %+v, %v", kept, dropped)
	}

	got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, triggerRaw("N-0004", `"when":["edit:internal/cli/**"],"gist":"do it",`)), DreamRun{}, time.Now())
	if err != nil || len(got.Queued) != 1 || got.Queued[0].Gist != "do it" {
		t.Fatalf("ingest: %+v, %v", got, err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); err != nil {
		t.Fatal(err)
	}
	n, err := store.LoadNote(repo, "N-0004")
	if err != nil || n.Gist != "do it" || !slices.Equal(n.When, []string{"edit:internal/cli/**"}) {
		t.Fatalf("note = %+v, %v", n, err)
	}
	raw, err := exec.Command("git", "-C", repo, "log", "-p", "--grep=cerne: move N-0004").Output()
	if err != nil || !strings.Contains(string(raw), "note.when") || !strings.Contains(string(raw), "note.gist") {
		t.Fatalf("condition and gist are not one commit (%v):\n%s", err, raw)
	}
}

// F-0748 crit. 3: the proposal says in how many delivered cards with a
// transcript the condition would have fired, the others have no record, and
// nothing read from a transcript is stored.
func TestDreamConditionSaysWhereItWouldHaveFired(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	repo, proj, cache := conditionFixture(t)
	for card, call := range map[string]string{
		"F-0001": `"name":"Bash","input":{"command":"echo 'make x' && make secret-target"}`,
		"F-0002": `"name":"Edit","input":{"file_path":"` + filepath.Join(proj, ".claude", "worktrees", "w", "internal", "cli", "a.go") + `"}`,
	} {
		if err := cost.AppendBind(filepath.Dir(repo), cost.Bind{Session: "s-" + card, Entity: card, Harness: cost.HarnessClaudeCode, TS: time.Now().Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, "projects", "p")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		// before the card closed, and after its binding
		line := `{"type":"assistant","timestamp":"` + time.Now().UTC().Add(-time.Minute).Format(time.RFC3339) + `","message":{"content":[{"type":"tool_use",` + call + `}]}}`
		if err := os.WriteFile(filepath.Join(dir, "s-"+card+".jsonl"), []byte(line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, `[
		{"kind":"trigger","target":"N-0002","when":["bash:git tag","bash:make"],"reason":"r"},
		{"kind":"trigger","target":"N-0004","when":["edit:internal/cli/**"],"gist":"do it","reason":"r"},
		{"kind":"trigger","target":"N-0005","when":["always"],"reason":"r"}]`), DreamRun{}, time.Now())
	if err != nil || len(got.Queued) != 3 {
		t.Fatalf("queued %+v, %v", got, err)
	}
	for i, want := range []*store.DreamFired{{Cards: 2, Matched: 1, NoRecord: 1}, {Cards: 2, Matched: 1, NoRecord: 1}, nil} {
		if !reflect.DeepEqual(got.Queued[i].Fired, want) {
			t.Errorf("%s: fired %+v, want %+v", got.Queued[i].Target, got.Queued[i].Fired, want)
		}
	}
	raw, err := os.ReadFile(filepath.Join(repo, "dream", "proposals.json"))
	if err != nil || strings.Contains(string(raw), "secret-target") || strings.Contains(string(raw), "a.go") {
		t.Fatalf("a transcript reached the queue (%v): %s", err, raw)
	}
}
