package store

import (
	"os"
	"path/filepath"
	"testing"
)

// F-0717 crit. 7: only the lines with the type's text are decoded: a torn line
// of another type is nothing, a torn one of this type or an unreadable file is
// an error.
func TestReadEventsOfType(t *testing.T) {
	repo := t.TempDir()
	dir := filepath.Join(repo, eventsSubdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("2026-01.ndjson", `{"id":"a","type":"feature.note_feedback","entity_id":"F-0001"}
{"id":"b","type":"feature.completed","entity_id":"F-0001","payload":{"why":"feature.note_feedback"}}
{"id":"c","type":"feature.sta
`)
	got, err := ReadEventsOfType(repo, "feature.note_feedback")
	if err != nil || len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("got %+v, %v", got, err)
	}
	write("2026-02.ndjson", `{"id":"d","type":"feature.note_feedback",`)
	if _, err := ReadEventsOfType(repo, "feature.note_feedback"); err == nil {
		t.Fatal("a torn line of the type read as fine")
	}
	write("2026-02.ndjson", "")
	if err := os.Symlink(filepath.Join(repo, "gone"), filepath.Join(dir, "2026-03.ndjson")); err != nil {
		t.Skip(err)
	}
	if _, err := ReadEventsOfType(repo, "feature.note_feedback"); err == nil {
		t.Fatal("an unreadable file read as fine")
	}
}
