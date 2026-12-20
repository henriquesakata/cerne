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
	_, rs := readSkillLog(dir, time.Time{})
	if len(rs) != 2 || rs[0].Kind != "list" || len(rs[0].Listed) != 1 || rs[0].Listed[0].ID != "N-1" {
		t.Fatalf("records = %+v", rs)
	}
	if rs[1].Listed == nil || len(rs[1].Listed) != 0 {
		t.Errorf("empty listing must be an empty list, got %#v", rs[1].Listed)
	}
}

// F-0667 crit. 5
func TestSkillLogFailOpen(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "nope")
	RecordSkillCall(gone, skillT0, "s", "a") // no panic, nothing created
	if _, err := os.Stat(gone); err == nil {
		t.Error("a missing cache dir was created")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "skilllog.ndjson"), 0o755); err != nil {
		t.Fatal(err)
	}
	RecordSkillCall(dir, skillT0, "s", "a")
	RecordSkillListing(dir, skillT0, "s", nil)
	if ents, _ := os.ReadDir(filepath.Join(dir, "skilllog.ndjson")); len(ents) != 0 {
		t.Errorf("a log that is a folder got files: %v", ents)
	}
	if _, rs := readSkillLog(dir, time.Time{}); len(rs) != 0 {
		t.Errorf("an unreadable log read as %+v", rs)
	}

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
	_, rs := readSkillLog(dir, time.Time{})
	if len(rs) != 2 || rs[1].Skill != "b" {
		t.Fatalf("records = %+v", rs)
	}
	if raw, _ := os.ReadFile(p); strings.Count(string(raw), "\n") < 3 {
		t.Errorf("torn line swallowed the next write: %q", raw)
	}
}

// F-0667 crit. 3
func TestSkillUsageBySkillAndPeriod(t *testing.T) {
	dir := t.TempDir()
	at := func(h int) time.Time { return skillT0.Add(time.Duration(h) * time.Hour) }
	old := skillT0.Add(-40 * 24 * time.Hour)
	RecordSkillListing(dir, old, "s0", []skills.ListedSkill{{Name: "ancient", Bytes: 9, Scope: "project"}})
	RecordSkillListing(dir, at(0), "s1", []skills.ListedSkill{
		{Name: "big", Bytes: 500, Scope: "project", ID: "N-1"}, {Name: "small", Bytes: 20, Scope: "user"}, {Name: "used", Bytes: 50, Scope: "project"}})
	RecordSkillListing(dir, at(1), "s2", []skills.ListedSkill{{Name: "used", Bytes: 50, Scope: "project"}})
	// resume: same session again, the latest listing (F-0681: none removed)
	RecordSkillListing(dir, at(2), "s1", []skills.ListedSkill{
		{Name: "big", Bytes: 510, Scope: "project", ID: "N-1"}, {Name: "small", Bytes: 20, Scope: "user"}, {Name: "used", Bytes: 50, Scope: "project"}})
	RecordSkillCall(dir, old, "s0", "used")
	RecordSkillCall(dir, at(3), "s1", "used")
	RecordSkillCall(dir, at(4), "s2", "used")
	RecordSkillCall(dir, at(5), "s2", "plugin-skill")

	st := SkillUsage(dir, skillT0.Add(-7*24*time.Hour))
	if st.Sessions != 2 || st.Unused != 2 || st.UnusedBytes != 530 {
		t.Fatalf("stats = %+v", st)
	}
	want := []SkillCount{
		{Name: "big", Scope: "project", ID: "N-1", Sessions: 1, Bytes: 510},
		{Name: "small", Scope: "user", Sessions: 1, Bytes: 20},
		{Name: "used", Scope: "project", Sessions: 2, Calls: 2, Bytes: 50},
		{Name: "plugin-skill", Calls: 1},
	}
	if len(st.Skills) != len(want) {
		t.Fatalf("skills = %+v", st.Skills)
	}
	for i := range want {
		if st.Skills[i] != want[i] {
			t.Errorf("skills[%d] = %+v, want %+v", i, st.Skills[i], want[i])
		}
	}
	if st.LogSince == nil || !st.LogSince.Equal(old) {
		t.Errorf("log_since = %v, want the first line (%v)", st.LogSince, old)
	}
	empty := SkillUsage(t.TempDir(), skillT0)
	if empty.Skills == nil || empty.LogSince != nil || empty.Sessions != 0 {
		t.Errorf("empty = %+v", empty)
	}
}

// F-0681 crit. 1, 2, 7: a skill listed in the period but not in its latest
// listing is removed and left out of the unused count; a plugin skill (called,
// never listed) is not removed; the server order is unchanged.
func TestSkillUsageMarksRemoved(t *testing.T) {
	dir := t.TempDir()
	at := func(h int) time.Time { return skillT0.Add(time.Duration(h) * time.Hour) }
	RecordSkillListing(dir, at(0), "s1", []skills.ListedSkill{
		{Name: "gone-big", Bytes: 900, Scope: "project"}, {Name: "gone-used", Bytes: 40, Scope: "project"}, {Name: "kept", Bytes: 30, Scope: "project"}, {Name: "used", Bytes: 50, Scope: "project"}})
	RecordSkillListing(dir, at(1), "s2", []skills.ListedSkill{{Name: "kept", Bytes: 30, Scope: "project"}, {Name: "used", Bytes: 50, Scope: "project"}})
	RecordSkillCall(dir, at(2), "s1", "gone-used")
	RecordSkillCall(dir, at(3), "s2", "used")
	RecordSkillCall(dir, at(4), "s2", "plugin-skill")

	st := SkillUsage(dir, skillT0.Add(-24*time.Hour))
	if st.Unused != 1 || st.UnusedBytes != 30 {
		t.Errorf("unused = %d (%d bytes), want only kept: 1 (30)", st.Unused, st.UnusedBytes)
	}
	want := []SkillCount{
		{Name: "gone-big", Scope: "project", Sessions: 1, Bytes: 900, Removed: true},
		{Name: "kept", Scope: "project", Sessions: 2, Bytes: 30},
		{Name: "gone-used", Scope: "project", Sessions: 1, Calls: 1, Bytes: 40, Removed: true},
		{Name: "plugin-skill", Calls: 1},
		{Name: "used", Scope: "project", Sessions: 2, Calls: 1, Bytes: 50},
	}
	if len(st.Skills) != len(want) {
		t.Fatalf("skills = %+v", st.Skills)
	}
	for i := range want {
		if st.Skills[i] != want[i] {
			t.Errorf("skills[%d] = %+v, want %+v", i, st.Skills[i], want[i])
		}
	}
}

// F-0667 crit. 3: a skill listed by the project and by the user (or the same
// folder twice, project root = HOME) is one row, with the project's scope and bytes.
func TestSkillUsageSharedNameKeepsTheProjectRow(t *testing.T) {
	dir := t.TempDir()
	RecordSkillListing(dir, skillT0, "s1", []skills.ListedSkill{
		{Name: "dup", Bytes: 30, Scope: "project", ID: "N-1"}, {Name: "same", Bytes: 5, Scope: "project"},
		{Name: "dup", Bytes: 99, Scope: "user"}, {Name: "same", Bytes: 5, Scope: "user"}})
	st := SkillUsage(dir, skillT0.Add(-time.Hour))
	if len(st.Skills) != 2 || st.Unused != 2 || st.UnusedBytes != 35 {
		t.Fatalf("stats = %+v", st)
	}
	for _, c := range st.Skills {
		if c.Sessions != 1 || c.Scope != "project" {
			t.Errorf("row = %+v", c)
		}
		if c.Name == "dup" && (c.Bytes != 30 || c.ID != "N-1") {
			t.Errorf("dup = %+v", c)
		}
	}
}

// F-0667 crit. 3: a call with no skill and a listing entry with no name are
// not rows.
func TestReadSkillLogDropsEmptyNames(t *testing.T) {
	dir := t.TempDir()
	lines := `{"ts":"2026-12-10T12:00:00Z","session":"s","kind":"call","skill":""}` + "\n" +
		`{"ts":"2026-12-10T12:00:00Z","session":"s","kind":"list","listed":[{"name":"","bytes":7,"scope":"project"},{"name":"ok","bytes":3,"scope":"project"}]}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "skilllog.ndjson"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	st := SkillUsage(dir, skillT0.Add(-time.Hour))
	if len(st.Skills) != 1 || st.Skills[0].Name != "ok" || st.Sessions != 1 {
		t.Errorf("stats = %+v", st)
	}
}

// F-0667 crit. 3, 5: a skill name past maxSkillName bytes is dropped at write,
// and the read skips old lines before decoding them while the first line of
// the log still gives LogSince.
func TestSkillLogCapsNamesAndSkipsOldLines(t *testing.T) {
	dir := t.TempDir()
	RecordSkillCall(dir, skillT0, "s", strings.Repeat("n", 201))
	if _, err := os.Stat(filepath.Join(dir, "skilllog.ndjson")); err == nil {
		t.Error("a 201-byte name was written")
	}
	RecordSkillCall(dir, skillT0.Add(-40*24*time.Hour), "s", "old")
	RecordSkillCall(dir, skillT0, "s", strings.Repeat("n", 200))
	st := SkillUsage(dir, skillT0.Add(-30*24*time.Hour))
	if len(st.Skills) != 1 || st.Skills[0].Calls != 1 {
		t.Errorf("skills = %+v", st.Skills)
	}
	if st.LogSince == nil || !st.LogSince.Equal(skillT0.Add(-40*24*time.Hour)) {
		t.Errorf("LogSince = %v", st.LogSince)
	}
	if first, rs := readSkillLog(dir, skillT0.Add(-time.Hour)); len(rs) != 1 || first == nil {
		t.Errorf("read kept %d records, first %v", len(rs), first)
	}
}
