package cost

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// F-0708 crit. 19: the dashboard reads each result once, so the report must
// come out of the body it already holds, as StampedReport reads it.
func TestStampedReportFromTheBodyAlreadyRead(t *testing.T) {
	repoDir := t.TempDir()
	body, err := Stamp("# F-0001\n", Report{ID: "F-0001", Counters: Counters{Input: 7}, Messages: 1, Sessions: 1,
		ByModel: map[string]Counters{"model-a": {Input: 7}}})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repoDir, "content", "features", "F-0001")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	want, _ := StampedReport(repoDir, "F-0001")
	got, ok := StampedReportFrom(repoDir, "F-0001", []byte(body))
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (%v), want %+v", got, ok, want)
	}
	if _, ok := StampedReportFrom(repoDir, "F-0002", nil); ok {
		t.Error("no result and no errata: not stamped")
	}
}
