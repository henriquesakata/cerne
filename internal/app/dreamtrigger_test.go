package app

import (
	"encoding/json"
	"errors"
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
		store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body", Gist: "a", When: []string{"edit:internal/cli/**"}, Components: []string{"cli", "testing"}},
		store.Note{ID: "N-0002", Title: "Bravo", Reason: "bravo body", Gist: "b", When: []string{"bash:git tag"}, Components: []string{"app", "ui"}},
		store.Note{ID: "N-0003", Title: "Charlie", Reason: "charlie body", Gist: "c", Components: []string{"cli"}})
	triggerAnswer(t, repo, proj, "F-0001", "N-0001", true, "path:internal/cli/**", "path:internal/app/c.go", "link")
	triggerAnswer(t, repo, proj, "F-0002", "N-0001", false, "component:cli", "component:testing")
	triggerAnswer(t, repo, proj, "F-0003", "N-0002", true, "bash", "component:app")
	triggerAnswer(t, repo, proj, "F-0004", "N-0002", false, "component:ui")
	triggerAnswer(t, repo, proj, "F-0005", "N-0003", true, "component:cli")
	return repo, proj, cache
}

func triggerFilter(t *testing.T, repo, proj string, pass DreamNotesPass, queue []store.DreamProposal, answer string) ([]store.DreamProposal, map[string][]string) {
	t.Helper()
	kept, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, queue, rawNotes(t, answer))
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

// triggerQueued is the fixture with one trigger proposal of N-0001 waiting:
// new triggers and no component.
func triggerQueued(t *testing.T) (repo, proj, cache string) {
	t.Helper()
	repo, proj, cache = triggerFixture(t)
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	kept, dropped := triggerFilter(t, repo, proj, pass, nil, triggerRaw("N-0001", `"when":["edit:internal/**"],"components":[],`))
	if len(kept) != 1 {
		t.Fatalf("dropped %v", dropped)
	}
	dreamQueued(t, repo, proj, cache, kept[0])
	return repo, proj, cache
}

// F-0732 crit. 5
func TestAcceptDream_ATriggerChangesThePlaceInOneCommitAndNothingElse(t *testing.T) {
	repo, proj, cache := triggerQueued(t)
	body, _ := store.LoadNoteContent(repo, "N-0001")
	before := headCommits(t, repo)
	got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil || got.ID != "N-0001" {
		t.Fatalf("accept = %+v, %v", got, err)
	}
	// one commit changes the note, one closes the proposal
	if n := headCommits(t, repo) - before; n != 2 {
		t.Errorf("commits = %d, want 2", n)
	}
	n, _ := store.LoadNote(repo, "N-0001")
	if !reflect.DeepEqual(n.When, []string{"edit:internal/**"}) || len(n.Components) != 0 || n.State != domain.NoteActive || n.SupersededBy != "" {
		t.Errorf("note = %+v", n)
	}
	if after, _ := store.LoadNoteContent(repo, "N-0001"); after != body {
		t.Errorf("body changed: %q", after)
	}
	if when, tags := dreamEvent(t, repo, "note.when"), dreamEvent(t, repo, "note.retagged"); when == nil || tags == nil || when.Payload["when"] != "edit:internal/**" || tags.Payload["components"] != "" {
		t.Errorf("events = %+v, %+v", when, tags)
	}
	ev := dreamEvent(t, repo, "dream.accepted")
	if ev == nil || ev.EntityID != "N-0001" || ev.Payload["kind"] != "trigger" || ev.Payload["chars_before"] != "" || ev.Payload["notes_in"] != "" {
		t.Errorf("accepted = %+v; a move has no size", ev)
	}
}

// F-0732 crit. 6
func TestDreamStale_ANoteThatMovedAfterThePass(t *testing.T) {
	for name, move := range map[string]func(repo, proj string) error{
		"triggers": func(repo, proj string) error {
			_, err := SetNoteWhen(repo, proj, "N-0001", []string{"bash:go vet"})
			return err
		},
		"components": func(repo, proj string) error {
			_, err := RetagNote(repo, proj, "N-0001", nil, []string{"cli"}, false, true, false)
			return err
		},
		"text": func(repo, proj string) error {
			_, err := AddErrata(repo, proj, "N-0001", "more", "human")
			return err
		},
	} {
		repo, proj, cache := triggerQueued(t)
		if err := move(repo, proj); err != nil {
			t.Fatal(err)
		}
		views, err := DreamViews(repo, proj, cache, nil)
		if err != nil || len(views) != 1 || views[0].StaleNote != "N-0001" || views[0].StaleWhy != DreamStaleChanged {
			t.Errorf("%s: views = %+v, %v", name, views, err)
		}
		before := headCommits(t, repo)
		if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); !errors.Is(err, ErrDreamStale) || headCommits(t, repo) != before {
			t.Errorf("%s: accept = %v", name, err)
		}
	}
}

// F-0732 crit. 4: the view has the lists and the answers per context, and the
// move is in no sum of notes that leave.
func TestDreamViews_ATriggerProposal(t *testing.T) {
	repo, proj, cache := triggerQueued(t)
	views, err := DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 1 {
		t.Fatal(views, err)
	}
	v := views[0]
	if v.TargetTitle != "Alpha" || v.Current != "" || len(v.Notes) != 1 || v.Notes[0].Noise != 1 || len(v.Notes[0].Feedback) != 5 || v.CitedFiles != nil {
		t.Errorf("view = %+v", v)
	}
	if got := SumDreamNotes(views); got != (DreamNotesTotals{}) {
		t.Errorf("totals = %+v", got)
	}
}

// F-0732 crit. 6: a glossary with forbidden words keeps its component.
func TestAcceptDream_ATriggerDoesNotOrphanTheForbiddenWords(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Word", Reason: "body", Components: []string{domain.GlossaryComponent}, Forbid: []string{"nope"}})
	h := noteHashes(t, repo, "N-0001")
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "trigger", Target: "N-0001", From: store.DreamFromNotes, NoteHashes: h,
		NewComponents: &[]string{}, ComponentsBefore: []string{domain.GlossaryComponent}})
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); !errors.Is(err, domain.ErrForbidNotGlossary) {
		t.Fatalf("accept = %v", err)
	}
}

// triggerDrop filters one trigger answer of a fresh pass and wants it dropped
// for reason, "" for queued.
func triggerDrop(t *testing.T, repo, proj, cache, target, lists, reason string) {
	t.Helper()
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	kept, dropped := triggerFilter(t, repo, proj, pass, nil, triggerRaw(target, lists))
	if reason == "" && len(kept) != 1 || reason != "" && len(dropped[reason]) != 1 {
		t.Errorf("%s %s: kept %d, dropped %v, want %q", target, lists, len(kept), dropped, reason)
	}
}

// F-0732 crit. 3: the answers keep the name a component had.
func TestFilterDreamNotes_TriggerKeepsARenamedComponentThatHelped(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	if _, err := RenameComponent(repo, proj, "app", "backend", false, false); err != nil {
		t.Fatal(err)
	}
	triggerDrop(t, repo, proj, cache, "N-0002", `"components":["ui"],`, DreamDropHelped)
	triggerDrop(t, repo, proj, cache, "N-0002", `"components":["backend"],`, DreamDropHelped) // which one is app now is not told
	triggerDrop(t, repo, proj, cache, "N-0002", `"components":["backend","ui","cli"],`, "")
}

// F-0732 crit. 3: a glob that helped is not narrowed to the files of today.
func TestFilterDreamNotes_TriggerKeepsAGlobThatHelped(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	triggerDrop(t, repo, proj, cache, "N-0001", `"when":["edit:internal/cli/a.go","edit:internal/cli/b.go","edit:internal/app/c.go"],`, DreamDropHelped)
	triggerDrop(t, repo, proj, cache, "N-0001", `"when":["edit:internal/**"],`, "")
}

// F-0732 crit. 2: a trigger the note already had may be dead, only the added
// ones are checked; a list that normalizes to nothing clears nothing.
func TestFilterDreamNotes_TriggerChecksWhatIsAdded(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	if _, err := SetNoteWhen(repo, proj, "N-0001", []string{"edit:internal/cli/**", "edit:other-repo/**"}); err != nil {
		t.Fatal(err)
	}
	triggerDrop(t, repo, proj, cache, "N-0001", `"when":["edit:internal/**","edit:other-repo/**"],`, "")
	triggerDrop(t, repo, proj, cache, "N-0001", `"when":["edit:internal/**","edit:gone/**"],`, DreamDropDeadTrigger)
	triggerDrop(t, repo, proj, cache, "N-0001", `"when":[""],`, DreamDropTrigger)
	triggerDrop(t, repo, proj, cache, "N-0001", `"components":["???"],`, DreamDropComponent)
}

// F-0732 crit. 2: what the accept would refuse for the glossary never waits.
func TestFilterDreamNotes_TriggerAppliesTheGlossaryRules(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Word", Reason: "body", Components: []string{domain.GlossaryComponent, "cli"}, Forbid: []string{"nope"}},
		store.Note{ID: "N-0002", Title: "Nope", Reason: "body", Components: []string{"cli"}})
	triggerAnswer(t, repo, proj, "F-0001", "N-0001", false, "component:cli")
	triggerAnswer(t, repo, proj, "F-0002", "N-0002", false, "component:cli")
	triggerDrop(t, repo, proj, cache, "N-0001", `"components":["cli"],`, DreamDropGlossary)      // orphans the forbidden words
	triggerDrop(t, repo, proj, cache, "N-0002", `"components":["glossary"],`, DreamDropGlossary) // its title is a forbidden word
}

// F-0732 crit. 3, 6: a card that says it helped after the ingest stops the move.
func TestDreamStale_ACardSaidItHelpedAfterTheIngest(t *testing.T) {
	repo, proj, cache := triggerQueued(t) // drops cli and testing
	triggerAnswer(t, repo, proj, "F-0006", "N-0001", true, "component:testing")
	views, err := DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 1 || views[0].StaleNote != "N-0001" || views[0].StaleWhy != DreamStaleHelped {
		t.Fatalf("views = %+v, %v", views, err)
	}
	before := headCommits(t, repo)
	_, err = AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if !errors.Is(err, ErrDreamStale) || !strings.Contains(err.Error(), "helped in a context") || headCommits(t, repo) != before {
		t.Errorf("accept = %v", err)
	}
}

// F-0732 crit. 3: without the answers the accept cannot tell, so it refuses.
func TestAcceptDream_ATriggerNeedsTheAnswers(t *testing.T) {
	repo, proj, cache := triggerQueued(t)
	if err := MutateAndSnapshot(repo, proj, func() (string, error) { // the lock reads what is committed
		tornEvents(t, repo)
		return "cerne: torn", nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); err == nil {
		t.Fatal("accepted with the answers unread")
	}
	if n, _ := store.LoadNote(repo, "N-0001"); len(n.Components) != 2 {
		t.Errorf("note = %+v", n)
	}
}

// F-0732 crit. 5: an older cerne that rewrote the queue dropped the new lists.
func TestAcceptDream_ATriggerWithoutItsNewListsIsRefused(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	n, err := store.LoadNote(repo, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "trigger", Target: "N-0001", From: store.DreamFromNotes,
		NoteHashes: noteHashes(t, repo, "N-0001"), WhenBefore: n.When, ComponentsBefore: n.Components})
	before := headCommits(t, repo)
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); !errors.Is(err, ErrDreamStale) || !strings.Contains(err.Error(), "cerne dream reject 1") || headCommits(t, repo) != before {
		t.Errorf("accept = %v", err)
	}
}
