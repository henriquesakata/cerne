package lint

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanTrackedTestMarksReadsTheListedFiles(t *testing.T) { // F-0592 crit. 5
	dir := t.TempDir()
	for rel, body := range map[string]string{
		"a_test.go":              "// F-0001 crit. 1\n",
		"node_modules/b_test.go": "// F-0001 crit. 2\n",
		"notes.md":               "// F-0001 crit. 3\n",
		"unlisted_test.go":       "// F-0001 crit. 4\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	idx := (*Reuse)(nil).ScanTrackedTestMarks(dir, []string{"a_test.go", "node_modules/b_test.go", "notes.md", "gone_test.go"}, nil)
	if idx.Files != 1 || len(idx.Marks) != 1 || idx.Marks[0].File != "a_test.go" || idx.Marks[0].Nums[0] != 1 {
		t.Fatalf("idx = %+v", idx)
	}
	if IsTestFile("big_test.go", maxTestFileBytes+1, nil) || !IsTestFile("sub/x_test.go", 10, nil) || IsTestFile("vendor/x_test.go", 10, nil) {
		t.Error("IsTestFile filter wrong")
	}
}
