package app

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var dueT0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func dueDay(n int) time.Time { return dueT0.AddDate(0, 0, n) }

// dueAnswer is what card said of one note on a day, per context.
func dueAnswer(day int, card, side, note string, contexts ...string) domain.Event {
	raw, _ := json.Marshal(map[string][]string{note: contexts})
	return dreamEv(dueDay(day), card, eventNoteFeedback, map[string]string{side: note, "contexts": string(raw)})
}

func dueSeed(t *testing.T, repo, proj string, events ...domain.Event) {
	t.Helper()
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		for _, ev := range events {
			if err := store.AppendEvent(repo, ev); err != nil {
				return "", err
			}
		}
		return "cerne: seed events", nil
	}); err != nil {
		t.Fatal(err)
	}
}

func dueIDs(due []dueNote) []string {
	var ids []string
	for _, d := range due {
		ids = append(ids, d.note.ID)
	}
	return ids
}

// F-0801 crit. 1, 2, 3, 4: which notes wait for a review of their place.
func TestDueNotes(t *testing.T) {
	edit := store.Note{ID: "N-0001", State: domain.NoteActive, CreatedAt: dueT0, When: []string{"edit:a/**"}, Components: []string{"cli"}}
	subject := store.Note{ID: "N-0001", State: domain.NoteActive, CreatedAt: dueT0, Components: []string{"cli"}}
	noise := func(day int, card string, ctx ...string) domain.Event {
		if len(ctx) == 0 {
			ctx = []string{"link"}
		}
		return dueAnswer(day, card, "noise", "N-0001", ctx...)
	}
	helped := func(day int, card string, ctx ...string) domain.Event {
		return dueAnswer(day, card, "helped", "N-0001", ctx...)
	}
	two := []domain.Event{noise(1, "F-0001"), noise(2, "F-0002")}
	pass := func(day int, payload map[string]string) domain.Event {
		return dreamEv(dueDay(day), "dream", "dream.notes_ingested", payload)
	}
	for name, tc := range map[string]struct {
		note   store.Note
		events []domain.Event
		signs  []missSign
		queue  []store.DreamProposal
		waits  bool
	}{
		"two cards called it noise":         {note: subject, events: two, waits: true},
		"one card":                          {note: subject, events: two[:1]},
		"as many helps as noises":           {note: subject, events: append(slices.Clone(two), helped(1, "F-0003", "link"), helped(1, "F-0004", "link"))},
		"the same card twice":               {note: subject, events: []domain.Event{noise(1, "F-0001"), noise(2, "F-0001")}},
		"by component, with its own moment": {note: edit, events: []domain.Event{noise(1, "F-0001", "component:cli"), noise(2, "F-0002", "component:cli")}},
		"by component, with none":           {note: subject, events: []domain.Event{noise(1, "F-0001", "component:cli"), noise(2, "F-0002", "component:cli")}, waits: true},
		// F-0825 crit. 4: noise before the moment does not make a note wait.
		"by component and the file reminder":  {note: edit, events: []domain.Event{noise(1, "F-0001", "component:cli", "edit:a/x"), noise(2, "F-0002", "bash:make")}, waits: true},
		"by the package alone":                {note: edit, events: []domain.Event{noise(1, "F-0001", "path:a/x"), noise(2, "F-0002", "path:a/x")}},
		"one before, one at its moment":       {note: edit, events: []domain.Event{noise(1, "F-0001", "link"), noise(2, "F-0002", "edit:a/x")}},
		"missed on two":                       {note: subject, events: []domain.Event{helped(1, "F-0001", "search"), helped(2, "F-0002", "search")}, waits: true},
		"missed on one and learned on other":  {note: subject, events: []domain.Event{helped(1, "F-0001", "search"), dreamEv(dueDay(2), "F-0002", eventLearningsTriaged, map[string]string{"covered_by": "N-0001"})}, waits: true},
		"missed and learned on the same card": {note: subject, events: []domain.Event{helped(1, "F-0001", "search"), dreamEv(dueDay(2), "F-0001", eventLearningsTriaged, map[string]string{"covered_by": "N-0001"})}},
		"cited and not shown":                 {note: subject, signs: []missSign{{note: "N-0001", card: "F-0001", at: dueDay(1)}, {note: "N-0001", card: "F-0002", at: dueDay(1)}}, waits: true},
		"an open proposal":                    {note: subject, events: two, queue: []store.DreamProposal{{Target: "N-0002,N-0001", Status: store.DreamOpen}}},
		"a decided proposal":                  {note: subject, events: two, queue: []store.DreamProposal{{Target: "N-0001", Status: store.DreamRejected}}, waits: true},
		"its condition changed since":         {note: subject, events: append(slices.Clone(two), dreamEv(dueDay(3), "N-0001", "note.when", map[string]string{"when": "bash:x"}))},
		"noise again after the change":        {note: subject, events: append(slices.Clone(two), dreamEv(dueDay(0), "N-0001", "note.when", nil)), waits: true},
		"its components changed since":        {note: subject, events: append(slices.Clone(two), dreamEv(dueDay(3), "N-0001", "note.retagged", map[string]string{"components": "cli", "components_before": "app"}))},
		"only its facets changed":             {note: subject, events: append(slices.Clone(two), dreamEv(dueDay(3), "N-0001", "note.retagged", map[string]string{"components": "cli", "components_before": "cli"})), waits: true},
		"only its facets, as an older cerne wrote": {note: subject, events: append(slices.Clone(two), dreamEv(dueDay(0), "N-0001", "note.retagged", map[string]string{"components": "cli"}),
			dreamEv(dueDay(3), "N-0001", "note.retagged", map[string]string{"components": "cli"})), waits: true},
		"a pass read it":               {note: subject, events: append(slices.Clone(two), pass(3, map[string]string{"parts": "2", "answered": "1", "notes_read": "N-0009,N-0001"}))},
		"a pass read others":           {note: subject, events: append(slices.Clone(two), pass(3, map[string]string{"parts": "2", "answered": "1", "notes_read": "N-0009"})), waits: true},
		"an older pass, all answered":  {note: subject, events: append(slices.Clone(two), pass(3, map[string]string{"parts": "2", "answered": "2"}))},
		"an older pass, half answered": {note: subject, events: append(slices.Clone(two), pass(3, map[string]string{"parts": "2", "answered": "1"})), waits: true},
		"answers given while the pass was open": {note: subject, events: append(slices.Clone(two),
			pass(3, map[string]string{"parts": "1", "answered": "1", "notes_read": "N-0001", "pass": dueDay(0).Format(time.RFC3339Nano)})), waits: true},
		"a cited miss before the review": {note: subject, events: []domain.Event{pass(3, map[string]string{"parts": "1", "answered": "1"})},
			signs: []missSign{{note: "N-0001", card: "F-0001", at: dueDay(1)}, {note: "N-0001", card: "F-0002", at: dueDay(4)}}},
	} {
		due := dueNotes([]store.Note{tc.note}, tc.queue, tc.events, append(eventMissSigns(tc.events), tc.signs...))
		if (len(due) == 1) != tc.waits {
			t.Errorf("%s: waits = %v, want %v", name, len(due) == 1, tc.waits)
		}
	}
	gone := subject
	gone.State = domain.NoteSuperseded
	if due := dueNotes([]store.Note{gone}, nil, two, nil); len(due) != 0 {
		t.Error("a note that left waits")
	}
}

// F-0801 crit. 4: the ones with most signals first, by id among equals.
func TestDueNotes_MostSignalsFirst(t *testing.T) {
	var notes []store.Note
	var events []domain.Event
	for i, cards := range []int{2, 4, 2, 3} {
		id := fmt.Sprintf("N-%04d", i+1)
		notes = append(notes, store.Note{ID: id, State: domain.NoteActive})
		for c := range cards {
			events = append(events, dueAnswer(1, fmt.Sprintf("F-%d%03d", i+1, c), "noise", id, "link"))
		}
	}
	if got := dueIDs(dueNotes(notes, nil, events, nil)); !slices.Equal(got, []string{"N-0002", "N-0004", "N-0001", "N-0003"}) {
		t.Fatalf("order = %v", got)
	}
}

// dueFixture: N-0001 was noise on two cards since it moved from no condition to
// one, N-0002 was missed on two, N-0003 is fine.
func dueFixture(t *testing.T) (repo, proj, cache string) {
	t.Helper()
	repo, proj, cache = notesProject(t, map[string]string{"internal/cli/a.go": "package cli\n", "internal/cli/b.go": "package cli\n"})
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body", Gist: "a", Components: []string{"cli"}, CreatedAt: dueT0},
		store.Note{ID: "N-0002", Title: "Bravo", Reason: "bravo body", Gist: "b", When: []string{"bash:git tag"}, Components: []string{"app"}, CreatedAt: dueT0},
		store.Note{ID: "N-0003", Title: "Charlie", Reason: "charlie body", Gist: "charlie gist", When: []string{"edit:internal/cli/b.go"}, Components: []string{"ui"}, CreatedAt: dueT0})
	if _, err := SetNoteWhen(repo, proj, "N-0001", []string{"edit:internal/cli/**"}); err != nil {
		t.Fatal(err)
	}
	later := time.Now().UTC().Add(time.Second)
	day := int(later.Sub(dueT0).Hours()/24) + 2
	dueSeed(t, repo, proj,
		dueAnswer(day, "F-0001", "noise", "N-0001", "edit:internal/cli/a.go"), dueAnswer(day, "F-0002", "noise", "N-0001", "edit:internal/cli/a.go"),
		dueAnswer(day, "F-0003", "helped", "N-0001", "edit:internal/cli/b.go"), dueAnswer(day, "F-0004", "noise", "N-0001", "link"),
		dueAnswer(day, "F-0005", "helped", "N-0002", "search"), dueAnswer(day, "F-0006", "helped", "N-0002", "search"))
	return repo, proj, cache
}

func dueBuild(t *testing.T, repo, proj, cache string) (DreamNotesPass, string, int) {
	t.Helper()
	pass, request, counts, err := BuildDreamNotesDue(repo, proj, cache, "Only the release matters.", "due-1.json", time.Now().AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	return pass, request, counts.Left
}

// F-0801 crit. 1, 4, 6, 8: the request brings the waiting notes whole, the one
// with most signals first, with the place each had before, and nothing of the
// others.
func TestBuildDreamNotesDue(t *testing.T) {
	repo, proj, cache := dueFixture(t)
	pass, request, waiting := dueBuild(t, repo, proj, cache)
	if !pass.Due || pass.Parts != 1 || waiting != 0 || len(pass.Hashes) != 2 || !slices.Equal(pass.PartNotes[0], []string{"N-0001", "N-0002"}) {
		t.Fatalf("pass = %+v, %d waiting", pass, waiting)
	}
	for _, want := range []string{"alpha body", "bravo body", "Cards: helped on 1 (F-0003), noise on 3", "Missed on: F-0005, F-0006",
		"it showed up on triggers: none; components: cli", ": noise at its moment on F-0001, F-0002; noise before its moment on F-0004; helped on F-0003\n",
		"edit:<path>", "subject: only", "Components the project uses: app, cli, ui", "Only the release matters.", "due-1.json", "left_out"} {
		if !strings.Contains(request, want) {
			t.Errorf("the request lacks %q", want)
		}
	}
	if !regexp.MustCompile(`Until \d{4}-\d\d-\d\d it showed up on triggers: none`).MatchString(request) {
		t.Error("the request does not say when the note moved")
	}
	if strings.Index(request, "=== Note N-0001") > strings.Index(request, "=== Note N-0002") {
		t.Error("the note with most signals is not the first")
	}
	for _, not := range []string{"N-0003", "charlie", "instruction files", `"kind": "retire"`, `"kind": "conflict"`, `"kind": "supersede"`, "All the active notes"} {
		if strings.Contains(request, not) {
			t.Errorf("the request carries %q", not)
		}
	}
}

// F-0801 crit. 4: a pass takes 15 at most and says how many are left.
func TestBuildDreamNotesDue_FifteenAtMost(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	var notes []store.Note
	var events []domain.Event
	for i := range 17 {
		id := fmt.Sprintf("N-%04d", i+1)
		notes = append(notes, store.Note{ID: id, Title: "Title " + id, Reason: "body", Gist: "g"})
		events = append(events, dueAnswer(1, fmt.Sprintf("F-1%03d", i), "noise", id, "link"), dueAnswer(1, fmt.Sprintf("F-2%03d", i), "noise", id, "link"))
	}
	seedNotes(t, repo, proj, notes...)
	dueSeed(t, repo, proj, events...)
	if pass, _, waiting := dueBuild(t, repo, proj, cache); len(pass.Hashes) != 15 || waiting != 2 {
		t.Fatalf("%d notes, %d waiting; want 15 and 2", len(pass.Hashes), waiting)
	}
}

// F-0801 crit. 2, 7, 10, 16: only a change of place is queued, by the filters
// of the whole pass; the event says it was the short one and which notes were
// read, so a left_out note waits again only for a new answer.
func TestIngestDreamNotesDue(t *testing.T) {
	repo, proj, cache := dueFixture(t)
	pass, _, _ := dueBuild(t, repo, proj, cache)
	got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, `[
		{"kind":"retire","target":"N-0001","why":"in-code","proof":[{"file":"internal/cli/a.go","text":"package cli"}],"reason":"r"},
		{"kind":"trigger","target":"N-0001","when":["edit:internal/cli/a.go"],"reason":"r"},
		{"kind":"trigger","target":"N-0003","when":["edit:internal/cli/a.go"],"reason":"r"},
		{"kind":"trigger","target":"N-0002","when":["bash:git tag","bash:git push"],"reason":"r"},
		{"kind":"left_out","text":"N-0001: seen","reason":"its place is right"}]`), DreamRun{Pass: pass.At.Format(time.RFC3339Nano)}, pass.At)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Queued) != 1 || got.Queued[0].Target != "N-0002" || got.LeftOutTotal != 1 {
		t.Fatalf("queued %+v, left out %d", got.Queued, got.LeftOutTotal)
	}
	for reason, target := range map[string]string{DreamDropNotPlace: "N-0001", DreamDropHelped: "N-0001", DreamDropNoteChanged: "N-0003"} {
		if !slices.Equal(got.Dropped[reason], []string{target}) {
			t.Errorf("%s = %v, want %s", reason, got.Dropped[reason], target)
		}
	}
	p := dreamEvent(t, repo, "dream.notes_ingested").Payload
	if p["due"] != "true" || p["notes_read"] != "N-0001,N-0002" || p["notes"] != "2" {
		t.Errorf("payload = %v", p)
	}
	rep := dreamGroups(mustEvents(t, repo))
	if run := rep[len(rep)-1].run(); run.Type != "notes_due" || run.Read != 2 {
		t.Errorf("run = %+v", run)
	}
	if n, err := NotesDue(repo); err != nil || n != 0 {
		t.Fatalf("NotesDue = %d, %v after the pass; want 0", n, err)
	}
	after := int(pass.At.Sub(dueT0).Hours()/24) + 1
	dueSeed(t, repo, proj, dueAnswer(after, "F-0011", "noise", "N-0001", "edit:internal/cli/a.go"), dueAnswer(after, "F-0012", "noise", "N-0001", "edit:internal/cli/a.go"))
	if n, err := NotesDue(repo); err != nil || n != 1 {
		t.Fatalf("NotesDue = %d, %v after new noise; want 1", n, err)
	}
}

// F-0801 crit. 2: of a pass in parts, only the notes of the answered ones were
// read; a pass an older cerne wrote does not say which were in each.
func TestIngestDreamNotes_SaysWhichNotesWereRead(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	pass.Parts = 2
	all := slices.Sorted(func(yield func(string) bool) {
		for id := range pass.Hashes {
			if !yield(id) {
				return
			}
		}
	})
	for name, tc := range map[string]struct {
		parts    [][]string
		answered []int
		want     string
	}{
		"half":                        {[][]string{{"N-0001"}, {"N-0002", "N-0003"}}, []int{2}, "N-0002,N-0003"},
		"half, without the parts":     {nil, []int{2}, ""},
		"answered, without the parts": {nil, []int{1, 2}, strings.Join(all, ",")},
	} {
		pass.PartNotes = tc.parts
		if _, err := IngestDreamNotes(repo, proj, pass, tc.answered, nil, DreamRun{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		evs := mustEvents(t, repo)
		if p := evs[len(evs)-1].Payload; p["notes_read"] != tc.want || p["answered"] != fmt.Sprint(len(tc.answered)) || p["due"] != "" {
			t.Errorf("%s: payload = %v", name, p)
		}
	}
}

func mustEvents(t *testing.T, repo string) []domain.Event {
	t.Helper()
	evs, err := store.ReadEvents(repo)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}
