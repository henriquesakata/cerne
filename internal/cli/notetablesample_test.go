package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// The sample backend of F-0819: one card, F-0001, and one note for each row of
// the table and each way a note has of escaping it by little. The delivered
// cards F-0100 to F-0129 are the history its ratings and its rare words come
// from. Every title word is invented: "zanzibar" is rare (only the card has
// it), "narwhal" and "worker" are common (three delivered cards have them).
type tableSample struct {
	projDir, repoDir, cache string
	reading                 *int // counts the readings: a hook names a note once a session
}

// sampleNote is a note of the sample: its number, title, components and
// conditions.
type sampleNote struct {
	n           int
	title       string
	comps, when []string
}

var sampleNotes = []sampleNote{
	// Brought by the component of the card.
	{10, "Zanzibar plain", []string{"queue"}, nil},
	{11, "Otter unrelated", []string{"queue"}, nil},
	{12, "Otter house style", []string{"queue", "convention"}, nil},
	{13, "Otter twice noise", []string{"queue"}, nil},
	{14, "Otter helped once and twice noise", []string{"queue"}, nil},
	{15, "Zanzibar waits for its edit", []string{"queue"}, []string{"edit:other/**"}},
	{16, "Zanzibar waits and helped", []string{"queue"}, []string{"edit:other/**"}},
	{17, "Zanzibar sibling noise", []string{"queue"}, nil},
	{18, "Zanzibar left unread", []string{"queue"}, nil},
	{19, "Zanzibar never cited", []string{"queue"}, nil},
	{20, "Zanzibar about something else", []string{"queue"}, []string{"about:xylophone"}},
	{21, "Zanzibar only for its subject", []string{"queue"}, []string{"subject"}},
	// A rule of every card, a linked note and a glossary term.
	{22, "Otter holds everywhere", nil, []string{"always"}},
	{23, "Otter linked and twice noise", []string{"queue"}, nil},
	{24, "backoff", []string{"glossary"}, nil},
	// Brought by the text of the card alone.
	{25, "Zanzibar retries", nil, nil},
	{26, "Worker drops", nil, nil},
	// Brought by the file of an edit.
	{30, "Otter edit twice noise", nil, []string{"edit:src/edit/**"}},
	{31, "Otter edit rule twice noise", []string{"convention"}, []string{"edit:src/edit/**"}},
	{32, "Otter edit helped and noise", nil, []string{"edit:src/edit/**"}},
	{33, "Otter edit plain", nil, []string{"edit:src/edit/**"}},
	{34, "Otter edit about else", nil, []string{"edit:src/edit/**", "about:xylophone"}},
	// Brought by a command.
	{40, "Otter command twice noise", nil, []string{"bash:make deploy"}},
	{41, "Otter command rule twice noise", []string{"convention"}, []string{"bash:make deploy"}},
	{42, "Otter command plain", nil, []string{"bash:make deploy"}},
	{43, "Otter command about else", nil, []string{"bash:make deploy", "about:xylophone"}},
	// Brought by the words of a prompt.
	{50, "Flamingo timeout plain", nil, nil},
	{51, "Flamingo timeout twice noise", nil, nil},
	{52, "Flamingo timeout rule twice noise", []string{"convention"}, nil},
	{53, "Flamingo timeout sibling noise", nil, nil},
	{54, "Narwhal deadlock", nil, nil},
}

const sampleSpec = `## Problem

The zanzibar worker drops a job on the first error, with no backoff.

## Design

Retry in ` + "`src/queue/worker.go`" + `.
`

func sampleID(n int) string { return fmt.Sprintf("N-%04d", n) }

func newTableSample(t *testing.T) tableSample {
	t.Helper()
	// B-0206: what the hooks decide is read here, never how fast they are.
	budget := notesBudget
	notesBudget = time.Minute
	t.Cleanup(func() { notesBudget = budget })
	noSession(t)
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, repoDir := setupProjectIn(t, "en")
	s := tableSample{projDir, repoDir, filepath.Dir(repoDir), new(int)}
	// A list long enough to show which notes it takes, not only the first 3.
	if err := project.SetSetting(projDir, "notes.suggest_max", project.ScopeProject, "20"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	s.cards(t, now)
	s.notes(t, now.Add(-90*24*time.Hour))
	s.answers(t, now)
	commitBackend(t, repoDir)
	if err := index.Rebuild(repoDir, filepath.Join(s.cache, "index.db"), time.Time{}); err != nil {
		t.Fatal(err)
	}
	s.log(now)
	return s
}

func (s tableSample) cards(t *testing.T, now time.Time) {
	t.Helper()
	cards := []store.Feature{
		{ID: "F-0001", Title: "Queue retries", State: domain.StateInDevelopment, Components: []string{"queue"}, Parent: "E-0001"},
		{ID: "E-0001", Title: "Reliability", State: domain.StateApproved},
		{ID: "F-0090", Title: "Sibling", State: domain.StateDone, Parent: "E-0001"},
	}
	for i := range 30 {
		title := fmt.Sprintf("Filler number%d", i)
		if i >= 20 && i < 23 {
			title += " narwhal worker"
		}
		cards = append(cards, store.Feature{ID: fmt.Sprintf("F-%04d", 100+i), Title: title, State: domain.StateDone})
	}
	for _, f := range cards {
		f.CreatedAt, f.UpdatedAt = now, now
		if err := store.SaveFeature(s.repoDir, f); err != nil {
			t.Fatal(err)
		}
	}
	writeDocRaw(t, s.repoDir, "F-0001", "spec.md", "---\ncerne_id: F-0001\n---\n\n# Queue retries\n\n"+sampleSpec)
}

func (s tableSample) notes(t *testing.T, at time.Time) {
	t.Helper()
	for _, x := range sampleNotes {
		n := store.Note{ID: sampleID(x.n), Title: x.title, State: domain.NoteActive, Components: x.comps, When: x.when,
			CreatedAt: at, UpdatedAt: at}
		if x.n == 23 {
			n.Informs = []string{"F-0001"}
		}
		if err := store.SaveNote(s.repoDir, n); err != nil {
			t.Fatal(err)
		}
		writeNoteBody(t, s.repoDir, n.ID, "Body of "+sampleID(x.n)+".")
	}
}

func writeNoteBody(t *testing.T, repoDir, id, body string) {
	t.Helper()
	p := filepath.Join(repoDir, "content", "notes", id+".md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// answers are the events of the delivered cards: who helped, who was noise,
// and the three cards that got N-0019 and cited it neither way.
func (s tableSample) answers(t *testing.T, now time.Time) {
	t.Helper()
	add := func(card, typ string, payload map[string]string, at time.Time) {
		t.Helper()
		ev := domain.NewEvent(card, typ, payload, "agent")
		ev.At = at
		if err := store.AppendEvent(s.repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	answer := func(card string, helped, noise []int) {
		t.Helper()
		contexts := map[string][]string{}
		ids := func(ns []int) string {
			var out []string
			for _, n := range ns {
				out = append(out, sampleID(n))
				// The noise about the hooks' notes is at their moment, which row 6
			// counts (F-0825); the rest came by component.
			c := "component:queue"
			switch {
			case n >= 30 && n < 40:
				c = "edit:src/edit/a.go"
			case n >= 40 && n < 50:
				c = "bash:make deploy"
			}
			contexts[sampleID(n)] = []string{c}
			}
			return strings.Join(out, ",")
		}
		h, x := ids(helped), ids(noise)
		raw, err := json.Marshal(contexts)
		if err != nil {
			t.Fatal(err)
		}
		add(card, "feature.note_feedback", map[string]string{"helped": h, "noise": x, "contexts": string(raw)}, now.Add(-time.Hour))
	}
	twice := []int{13, 14, 23, 30, 31, 32, 40, 41, 51, 52}
	answer("F-0100", nil, twice)
	answer("F-0101", nil, twice)
	answer("F-0102", []int{14, 16, 32}, nil)
	answer("F-0090", nil, []int{17, 53})
	for _, card := range []string{"F-0103", "F-0104", "F-0105"} {
		record, err := json.Marshal(app.CardUsage{V: 1, Shown: []app.CardNote{{ID: sampleID(19), Contexts: []string{"component:queue"}, Times: 1}}})
		if err != nil {
			t.Fatal(err)
		}
		add(card, domain.EventCardUsage, map[string]string{"record": string(record)}, now.Add(-2*time.Hour))
		answer(card, []int{99}, nil)
	}
}

// log is this machine's delivery log: N-0018 reached the two last cards that
// got it by the component, and neither opened it.
func (s tableSample) log(now time.Time) {
	app.RecordNoteUse(s.cache, sampleID(99), "before", now.Add(-48*time.Hour))
	for _, card := range []string{"F-0106", "F-0107"} {
		app.RecordContextDeliveries(s.cache, now.Add(-24*time.Hour), app.DeliveryContext, card, "s-"+card,
			[]string{sampleID(18)}, map[string]string{sampleID(18): "component:queue"})
	}
}

// bound is a new session of the sample, on its card.
func (s tableSample) bound(t *testing.T, sess string) string {
	t.Helper()
	if err := app.BindSession(s.cache, sess, "F-0001"); err != nil {
		t.Fatal(err)
	}
	return sess
}

// points is what each of the six points delivers of the sample, ids in order.
// A line "left <ids>" names what the point says it left out.
func (s tableSample) points(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	*s.reading++
	sess := func(point string) string { return s.bound(t, fmt.Sprint(point, *s.reading)) }
	// The list first and on the log as it was: the package adds deliveries.
	var list strings.Builder
	printTaskIndex(&list, s.projDir, s.repoDir, "F-0001", "", false)
	for _, l := range outLines(list.String()) {
		switch {
		case strings.HasPrefix(l, "  ["):
			out["list"] = append(out["list"], strings.Fields(l)[1])
		case strings.HasPrefix(l, "  and "):
			out["list"] = append(out["list"], strings.Fields(l)[1]+" more")
		case strings.HasPrefix(l, "Left out"):
			out["list-left"] = append(out["list-left"], noteIDsIn(l)...)
		}
	}
	var pack struct {
		Items   []struct{ ID, Ring string }
		LeftOut []struct{ ID string } `json:"left_out"`
	}
	raw := mustCerne(t, "context", "F-0001", "--json", "--dir", s.projDir)
	if err := json.Unmarshal([]byte(raw), &pack); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	for _, it := range pack.Items {
		out["package"] = append(out["package"], it.ID)
	}
	for _, it := range pack.LeftOut {
		out["package-left"] = append(out["package-left"], it.ID)
	}
	_, out["edit"] = pathNotesBlock(s.cache, s.repoDir, s.projDir, sess("edit"), "", "src/edit/a.go", "")
	_, out["command"] = projectNotesBlock(s.cache, s.repoDir, s.projDir, sess("command"), "", "make deploy", "", false)
	for i, prompt := range []string{"why does the flamingo timeout after the release?", "there is a narwhal deadlock after the release, what now?"} {
		_, ids := promptNotesBlock(s.projDir, sess(fmt.Sprint("prompt", i, "-")), prompt)
		out[fmt.Sprint("prompt", i)] = ids
	}
	block := app.ProjectBlock(s.cache, s.repoDir, s.projDir, false)(4000)
	out["session"] = noteIDsIn(block)
	return out
}

// noteIDsIn are the note ids of text, in order.
func noteIDsIn(text string) []string {
	return slices.Clone(sampleIDRe.FindAllString(text, -1))
}
