package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// loggedRows is the row of the last delivery of each note by channel, as the
// delivery log of the project has it.
func loggedRows(t *testing.T, repoDir, channel string) map[string]app.NoteRow {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]app.NoteRow{}
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var d struct {
			Note, Channel string
			app.NoteRow
		}
		if err := json.Unmarshal([]byte(l), &d); err != nil {
			t.Fatal(err)
		}
		if d.Channel == channel {
			out[d.Note] = d.NoteRow
		}
	}
	return out
}

// F-0819 crit. 10: the package, the start list and the prompt reminder log the
// row that decided and the score of row 9; row 2 is exact at the prompt for a
// note nothing would hold.
func TestDeliveriesCarryTheRow(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	seedEditNotes(t, repoDir, map[string][2]string{
		"N-0004": {"Webhook do cliente retorna timeout após deploy", "Body."},
		"N-0005": {"Timeout do webhook no deploy do cliente", "Body."},
	})
	sharedComponent(t, repoDir, id, 1) // N-0001, by component
	now := time.Now().UTC()
	for _, n := range []store.Note{
		{ID: "N-0002", Title: "Every card", When: []string{domain.TriggerAlways}},
		{ID: "N-0005", Title: "Timeout do webhook no deploy do cliente", Informs: []string{id}},
	} {
		n.State, n.CreatedAt, n.UpdatedAt = domain.NoteActive, now, now
		if err := store.SaveNote(repoDir, n); err != nil {
			t.Fatal(err)
		}
	}
	calledNoise(t, repoDir, "N-0005") // the score alone would hold it: the link brings it
	t.Setenv("CERNE_SESSION", "sess-row")
	t.Setenv("CERNE_ACTOR", "agent")

	mustCerne(t, "context", id, "--dir", projDir)
	got := loggedRows(t, repoDir, app.DeliveryContext)
	if got["N-0005"] != (app.NoteRow{Line: 2}) || got["N-0002"] != (app.NoteRow{Line: 3}) {
		t.Errorf("package: linked and always = %+v %+v", got["N-0005"], got["N-0002"])
	}
	if r := got["N-0001"]; r.Line != 9 || r.Score != 4 { // 3.5 and a word nobody else has
		t.Errorf("package: by component = %+v", r)
	}

	if err := os.Remove(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson")); err != nil {
		t.Fatal(err)
	}
	startBoundWork(t, projDir, repoDir, "sess-row", "Mexer", "--ref", id)
	want := map[string]app.NoteRow{"N-0001": {Line: 9, Score: 4}, "N-0002": {Line: 3}, "N-0005": {Line: 2}}
	if got := loggedRows(t, repoDir, app.DeliveryContext); !reflect.DeepEqual(got, want) {
		t.Errorf("start list = %+v, want %+v", got, want)
	}

	if _, err := execCerneStdin(t, promptJSON(t, "sess-row", projDir, promptSymptom), "hook", "prompt-notes"); err != nil {
		t.Fatal(err)
	}
	got = loggedRows(t, repoDir, app.DeliveryReminder)
	if got["N-0005"] != (app.NoteRow{Line: 2}) {
		t.Errorf("prompt: linked = %+v", got["N-0005"])
	}
	if r := got["N-0004"]; r.Line != 9 || r.Score <= 3.5 {
		t.Errorf("prompt: by its words = %+v", r)
	}
}

// F-0819 crit. 10: a glossary term the card's text uses is row 2 at the start
// list and the prompt too, as at the package.
func TestAUsedGlossaryTermIsRowTwo(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	const term = "Webhook do cliente retorna timeout após deploy"
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {term, "Body."}})
	sharedComponent(t, repoDir, id, 0)
	now := time.Now().UTC()
	if err := store.SaveNote(repoDir, store.Note{ID: "N-0001", Title: term, Forbid: []string{"quokka"},
		Components: []string{domain.GlossaryComponent, "x"}, State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	writeDoc(t, repoDir, id, "spec.md", "---\ncerne_id: "+id+"\n---\n\n# Feature A\n\nThe quokka stops.\n")
	commitBackend(t, repoDir)
	t.Setenv("CERNE_SESSION", "sess-term")
	t.Setenv("CERNE_ACTOR", "agent")
	want := app.NoteRow{Line: 2}

	mustCerne(t, "context", id, "--dir", projDir)
	if got := loggedRows(t, repoDir, app.DeliveryContext)["N-0001"]; got != want {
		t.Errorf("package = %+v", got)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson")); err != nil {
		t.Fatal(err)
	}
	startBoundWork(t, projDir, repoDir, "sess-term", "Mexer", "--ref", id)
	if got := loggedRows(t, repoDir, app.DeliveryContext)["N-0001"]; got != want {
		t.Errorf("start list = %+v", got)
	}
	if _, err := execCerneStdin(t, promptJSON(t, "sess-term", projDir, promptSymptom), "hook", "prompt-notes"); err != nil {
		t.Fatal(err)
	}
	if got := loggedRows(t, repoDir, app.DeliveryReminder)["N-0001"]; got != want {
		t.Errorf("prompt = %+v", got)
	}
}
