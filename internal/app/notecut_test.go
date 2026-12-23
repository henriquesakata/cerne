package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// F-0721 crit. 5: a search keeps every result it showed, the group in force
// first and no id twice; top stays as it was, byte for byte.
func TestRecordSearchKeepsEveryShownID(t *testing.T) {
	dir := t.TempDir()
	RecordSearch(dir, qlT0, "s1", "cli", "agent", "q", 7,
		[]string{"N-0001", "N-0002", "N-0003", "N-0004", "N-0005", "D-0001"}, []string{"D-0001", "R-0001"}, false)
	got := readQueryLines(t, dir)
	want := []string{"D-0001", "R-0001", "N-0001", "N-0002", "N-0003", "N-0004", "N-0005"}
	if len(got) != 1 || !slices.Equal(got[0].Shown, want) {
		t.Fatalf("shown = %+v", got)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "querylog.ndjson"))
	if !strings.Contains(string(raw), `"top":["N-0001","N-0002","N-0003"],"session":"s1","current":["D-0001","R-0001"],"shown":[`) {
		t.Fatalf("line: %s", raw)
	}
}

// F-0721 crit. 5: the lines written before the field stay valid beside the new.
func TestOldQueryLinesReadBesideNewOnes(t *testing.T) {
	dir := t.TempDir()
	old := `{"ts":"2026-12-01T10:00:00Z","cmd":"search","channel":"cli","actor":"agent","query":"old","results":1,"top":["N-0001"]}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "querylog.ndjson"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	RecordSearch(dir, qlT0, "s1", "cli", "agent", "new", 1, []string{"N-0002"}, nil, false)
	got := readQueries(dir)
	if len(got) != 2 || got[0].Shown != nil || !slices.Equal(got[1].Shown, []string{"N-0002"}) {
		t.Fatalf("lines = %+v", got)
	}
}

// F-0721 crit. 5: the cut log keeps the ids in order with the card and the
// session, in a file of its own, private to the user.
func TestRecordNoteCut(t *testing.T) {
	dir := t.TempDir()
	RecordNoteCut(dir, qlT0, "F-0001", "s1", 3, []string{"N-0004", "N-0005"})
	raw, err := os.ReadFile(filepath.Join(dir, "notecut.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"ts":"2026-12-10T09:00:00Z","card":"F-0001","session":"s1","shown":3,"cut":["N-0004","N-0005"]}` + "\n"
	if string(raw) != want {
		t.Fatalf("line: %s", raw)
	}
	RecordNoteCut(dir, qlT0, "F-0002", "s1", 1, nil)
	if raw, _ = os.ReadFile(filepath.Join(dir, "notecut.ndjson")); !strings.HasSuffix(string(raw), `"shown":1,"cut":[]}`+"\n") {
		t.Fatalf("a binding point that cut nothing: %s", raw)
	}
	if _, err := os.Stat(filepath.Join(dir, "notedelivery.ndjson")); err == nil {
		t.Fatal("a cut is no delivery")
	}
	RecordNoteCut(filepath.Join(dir, "no", "such"), qlT0, "F-0001", "s1", 3, []string{"N-0004"}) // swallowed
}
