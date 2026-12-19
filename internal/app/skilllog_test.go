package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/skills"
)

var skillT0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

// F-0667 crit. 1
func TestRecordSkillCallWritesOneLine(t *testing.T) {
	dir := t.TempDir()
	RecordSkillCall(dir, skillT0, "sess1", "learned-x")
	raw, err := os.ReadFile(filepath.Join(dir, "skilllog.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"ts":"2026-12-10T12:00:00Z","session":"sess1","kind":"call","skill":"learned-x"}` + "\n"
	if string(raw) != want {
		t.Fatalf("line = %q, want %q", raw, want)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "skilllog.ndjson")); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
}

// F-0667 crit. 2
func TestRecordSkillListingWritesOneLine(t *testing.T) {
	dir := t.TempDir()
	RecordSkillListing(dir, skillT0, "s", []skills.ListedSkill{{Name: "a", Bytes: 5, Scope: "project", ID: "N-1"}})
	RecordSkillListing(dir, skillT0, "s2", nil)
	rs := readSkillLog(dir)
	if len(rs) != 2 || rs[0].Kind != "list" || len(rs[0].Listed) != 1 || rs[0].Listed[0].ID != "N-1" {
		t.Fatalf("records = %+v", rs)
	}
	if rs[1].Listed == nil || len(rs[1].Listed) != 0 {
		t.Errorf("empty listing must be an empty list, got %#v", rs[1].Listed)
	}
}

// F-0667 crit. 5
func TestSkillLogFailOpen(t *testing.T) {
	RecordSkillCall(filepath.Join(t.TempDir(), "nope"), skillT0, "s", "a")
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "skilllog.ndjson"), 0o755); err != nil {
		t.Fatal(err)
	}
	RecordSkillCall(dir, skillT0, "s", "a")
	RecordSkillListing(dir, skillT0, "s", nil)

	dir = t.TempDir()
	RecordSkillCall(dir, skillT0, "a/b", "x")
	RecordSkillCall(dir, skillT0, "", "x")
	RecordSkillCall(dir, skillT0, "ok", "")
	RecordSkillListing(dir, skillT0, "a.b", nil)
	if _, err := os.Stat(filepath.Join(dir, "skilllog.ndjson")); err == nil {
		t.Error("unsafe session or empty name wrote a line")
	}

	p := filepath.Join(dir, "skilllog.ndjson")
	if err := os.WriteFile(p, []byte(`{"ts":"2026-12-10T12:00:00Z","session":"s","kind":"call","skill":"a"}`+"\n"+`{"ts":"2026-12`), 0o600); err != nil {
		t.Fatal(err)
	}
	RecordSkillCall(dir, skillT0, "s", "b")
	rs := readSkillLog(dir)
	if len(rs) != 2 || rs[1].Skill != "b" {
		t.Fatalf("records = %+v", rs)
	}
	if raw, _ := os.ReadFile(p); strings.Count(string(raw), "\n") < 3 {
		t.Errorf("torn line swallowed the next write: %q", raw)
	}
}
