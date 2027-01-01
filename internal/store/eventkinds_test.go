package store

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

func eventIDs(events []domain.Event, err error) (out []string, _ error) {
	for _, ev := range events {
		out = append(out, ev.ID)
	}
	return out, err
}

// F-0819 crit. 13: one pass for several kinds of event gives what one read of
// each gave, in the order of the log, with the same torn lines seen and unseen.
func TestReadEventsOfKindsIsTheSeparateReads(t *testing.T) {
	line := func(id, typ string) string {
		return `{"id":"` + id + `","at":"2026-12-01T10:00:00Z","entity_id":"F-0001","type":"` + typ + `","payload":{},"actor":"agent"}` + "\n"
	}
	write := func(files ...string) string {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, eventsSubdir), 0o755); err != nil {
			t.Fatal(err)
		}
		for i, f := range files {
			if err := os.WriteFile(filepath.Join(dir, eventsSubdir, []string{"2026-11.ndjson", "2026-12.ndjson"}[i]), []byte(f), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	const torn = `{"type":"feature.approved",` + "\n"
	dir := write(
		line("1", "note.edited")+torn+line("2", "feature.usage")+line("3", "feature.note_feedback"),
		line("4", "feature.approved")+line("5", "note.gist")+line("6", "feature.usage"))
	ids := func(kinds ...string) (out []string) {
		t.Helper()
		events, err := ReadEventsOfKinds(dir, kinds...)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range events {
			out = append(out, ev.ID)
		}
		return out
	}
	if got, want := ids("feature.note_feedback", "feature.usage", "note."), []string{"1", "2", "3", "5", "6"}; !slices.Equal(got, want) {
		t.Errorf("combined = %v, want %v", got, want)
	}
	var separate []string
	for _, read := range []func() ([]string, error){
		func() ([]string, error) { return eventIDs(ReadEventsOfType(dir, "feature.note_feedback")) },
		func() ([]string, error) { return eventIDs(ReadEventsOfType(dir, "feature.usage")) },
		func() ([]string, error) { return eventIDs(ReadEventsOfPrefix(dir, "note.")) },
	} {
		got, err := read()
		if err != nil {
			t.Fatal(err)
		}
		separate = append(separate, got...)
	}
	slices.Sort(separate)
	if got := ids("feature.note_feedback", "feature.usage", "note."); !slices.Equal(got, separate) {
		t.Errorf("combined = %v, separate = %v", got, separate)
	}
	// A torn line of a wanted kind is an error, each kind's own.
	for _, broken := range []string{"feature.note_feedback", "feature.usage", "note.edited"} {
		dir := write(`{"type":"` + broken + `",` + "\n")
		_, err := ReadEventsOfKinds(dir, "feature.note_feedback", "feature.usage", "note.")
		if err == nil || !strings.Contains(err.Error(), "2026-11.ndjson") {
			t.Errorf("torn %s: %v", broken, err)
		}
	}
}
