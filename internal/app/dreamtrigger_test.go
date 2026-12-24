package app

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// triggerAnswer is what one delivered card said of one note, per context.
func triggerAnswer(t *testing.T, repo, proj, card, note string, helped bool, contexts ...string) {
	t.Helper()
	side := "noise"
	if helped {
		side = "helped"
	}
	raw, err := json.Marshal(map[string][]string{note: contexts})
	if err != nil {
		t.Fatal(err)
	}
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		return "cerne: answer", store.AppendEvent(repo, domain.NewEvent(card, eventNoteFeedback,
			map[string]string{side: note, "contexts": string(raw)}, "human"))
	}); err != nil {
		t.Fatal(err)
	}
}

// triggerFixture: N-0001 is like this project's N-0162 (helped by the path,
// noise by two wide components), N-0002 helped by a command and a component,
// N-0003 was never noise.
func triggerFixture(t *testing.T) (repo, proj, cache string) {
	t.Helper()
	repo, proj, cache = notesProject(t, map[string]string{"internal/cli/a.go": "package cli\n", "internal/cli/b.go": "package cli\n", "internal/app/c.go": "package app\n"})
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body", When: []string{"edit:internal/cli/**"}, Components: []string{"cli", "testing"}},
		store.Note{ID: "N-0002", Title: "Bravo", Reason: "bravo body", When: []string{"bash:git tag"}, Components: []string{"app", "ui"}},
		store.Note{ID: "N-0003", Title: "Charlie", Reason: "charlie body", Components: []string{"cli"}})
	triggerAnswer(t, repo, proj, "F-0001", "N-0001", true, "path:internal/cli/**", "path:internal/app/c.go", "link")
	triggerAnswer(t, repo, proj, "F-0002", "N-0001", false, "component:cli", "component:testing")
	triggerAnswer(t, repo, proj, "F-0003", "N-0002", true, "bash", "component:app")
	triggerAnswer(t, repo, proj, "F-0004", "N-0002", false, "component:ui")
	triggerAnswer(t, repo, proj, "F-0005", "N-0003", true, "component:cli")
	return repo, proj, cache
}

func triggerFilter(t *testing.T, repo, proj string, pass DreamNotesPass, queue []store.DreamProposal, answer string) ([]store.DreamProposal, map[string][]string) {
	t.Helper()
	kept, dropped, err := FilterDreamNotes(repo, proj, pass, queue, rawNotes(t, answer))
	if err != nil {
		t.Fatal(err)
	}
	return kept, dropped
}

func triggerRaw(target, lists string) string {
	return `[{"kind":"trigger","target":"` + target + `",` + lists + `"reason":"r"}]`
}

// F-0732 crit. 2, 3: what is queued and, one by one, why the rest is not.
func TestFilterDreamNotes_Trigger(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ target, lists, drop string }{
		"the wide components leave":          {"N-0001", `"components":[],`, ""},
		"a wider trigger still covers":       {"N-0001", `"when":["edit:internal/**"],"components":[],`, ""},
		"a narrower trigger loses a file":    {"N-0001", `"when":["edit:internal/cli/a.go"],`, DreamDropHelped},
		"the trigger that helped leaves":     {"N-0001", `"when":[],`, DreamDropHelped},
		"the component that was noise":       {"N-0002", `"components":["app"],`, ""},
		"the component that helped":          {"N-0002", `"components":["ui"],`, DreamDropHelped},
		"the command that helped":            {"N-0002", `"when":["edit:internal/app/**"],`, DreamDropHelped},
		"the command stays beside another":   {"N-0002", `"when":["bash:git tag","bash:git push"],`, ""},
		"never noise":                        {"N-0003", `"components":[],`, DreamDropNoNoise},
		"no list":                            {"N-0001", ``, DreamDropNothing},
		"the same lists in another order":    {"N-0001", `"when":["edit:./internal/cli/**"],"components":["testing","cli"],`, DreamDropNothing},
		"an invalid trigger":                 {"N-0001", `"when":["edit:/abs"],`, DreamDropTrigger},
		"a trigger that matches no file":     {"N-0001", `"when":["edit:internal/cli/**","edit:gone/**"],`, DreamDropDeadTrigger},
		"a component the project never used": {"N-0001", `"components":["nope"],`, DreamDropComponent},
		"two notes":                          {"N-0001,N-0002", `"components":[],`, DreamDropTarget},
	} {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, triggerRaw(tc.target, tc.lists))
		if tc.drop == "" {
			if len(kept) != 1 || len(dropped) != 0 {
				t.Errorf("%s: kept %d, dropped %v", name, len(kept), dropped)
			}
		} else if len(kept) != 0 || len(dropped[tc.drop]) != 1 {
			t.Errorf("%s: kept %d, dropped %v, want %s", name, len(kept), dropped, tc.drop)
		}
	}

	kept, _ := triggerFilter(t, repo, proj, pass, nil, triggerRaw("N-0001", `"when":["edit:internal/**"],`))
	p := kept[0]
	if p.NewWhen == nil || !reflect.DeepEqual(*p.NewWhen, []string{"edit:internal/**"}) || p.NewComponents != nil ||
		!reflect.DeepEqual(p.WhenBefore, []string{"edit:internal/cli/**"}) || !reflect.DeepEqual(p.ComponentsBefore, []string{"cli", "testing"}) || p.NoteHashes["N-0001"] == "" {
		t.Errorf("proposal = %+v", p)
	}
	p.Status = store.DreamOpen
	queue := []store.DreamProposal{p}
	if _, dropped := triggerFilter(t, repo, proj, pass, queue, triggerRaw("N-0001", `"when":["edit:internal/**"],`)); len(dropped[DreamDropAlready]) != 1 {
		t.Errorf("the same change again: %v", dropped)
	}
	if kept, dropped := triggerFilter(t, repo, proj, pass, queue, triggerRaw("N-0001", `"components":[],`)); len(kept) != 1 {
		t.Errorf("another change of the same note: %v", dropped)
	}
	// A note that changes place does not leave: it can stand for a repeated one.
	dup := `{"kind":"retire","target":"N-0003","why":"duplicate","proof":[{"note":"N-0001"}],"reason":"r"}`
	both := strings.TrimSuffix(triggerRaw("N-0001", `"components":[],`), "]") + "," + dup + "]"
	if kept, dropped := triggerFilter(t, repo, proj, pass, nil, both); len(kept) != 2 {
		t.Errorf("trigger and keeper: kept %d, %v", len(kept), dropped)
	}
	if kept, dropped := triggerFilter(t, repo, proj, pass, queue, "["+dup+"]"); len(kept) != 1 {
		t.Errorf("keeper with a trigger waiting: kept %d, %v", len(kept), dropped)
	}

	if _, err := SetNoteWhen(repo, proj, "N-0001", []string{"edit:internal/**"}); err != nil {
		t.Fatal(err)
	}
	if _, dropped := triggerFilter(t, repo, proj, pass, nil, triggerRaw("N-0001", `"components":[],`)); len(dropped[DreamDropNoteChanged]) != 1 {
		t.Errorf("moved after the pass: %v", dropped)
	}
	tornEvents(t, repo)
	if _, dropped := triggerFilter(t, repo, proj, pass, nil, triggerRaw("N-0002", `"components":["app"],`)); len(dropped[DreamDropCardsUnread]) != 1 {
		t.Errorf("answers unread: %v", dropped)
	}
}

// F-0732 crit. 1
func TestBuildDreamNotes_OffersTheTriggerKind(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	pass, prompts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`{"kind": "trigger"`, `"when": [`, `"components": [`, "edit:<path>", "bash:<words>", "Components the project uses: app, cli, testing, ui", "Noise is never a reason nor a proof for a note to leave"} {
		if !slices.ContainsFunc(prompts, func(p string) bool { return strings.Contains(p, want) }) {
			t.Errorf("the request lacks %q", want)
		}
	}
	if !reflect.DeepEqual(pass.When["N-0002"], []string{"bash:git tag"}) || !reflect.DeepEqual(pass.Components["N-0001"], []string{"cli", "testing"}) {
		t.Errorf("pass = %+v", pass)
	}
	// What waits says which lists, so another change is still open to propose.
	kept, _ := triggerFilter(t, repo, proj, pass, nil, triggerRaw("N-0001", `"components":[],`))
	kept[0].Status = store.DreamOpen
	dreamQueued(t, repo, proj, cache, kept[0])
	_, prompts, _ = BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if !strings.Contains(prompts[0], "Already proposed: trigger N-0001 (components: none)") {
		t.Error("the open trigger proposal does not say its lists")
	}
}
