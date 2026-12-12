package lint

import "testing"

func TestScanFilesMarksReadsThroughTheReader(t *testing.T) { // F-0592 crit. 5
	content := map[string]string{
		"a_test.go":              "// F-0001 crit. 1\n",
		"node_modules/b_test.go": "// F-0001 crit. 2\n",
		"notes.md":               "// F-0001 crit. 3\n",
	}
	read := func(rel string) ([]byte, bool) { b, ok := content[rel]; return []byte(b), ok }
	idx := ScanFilesMarks([]string{"a_test.go", "node_modules/b_test.go", "notes.md", "gone_test.go"}, nil, read)
	if idx.Files != 1 || len(idx.Marks) != 1 || idx.Marks[0].File != "a_test.go" || idx.Marks[0].Nums[0] != 1 {
		t.Fatalf("idx = %+v", idx)
	}
	if IsTestFile("big_test.go", maxTestFileBytes+1, nil) || !IsTestFile("sub/x_test.go", 10, nil) || IsTestFile("vendor/x_test.go", 10, nil) {
		t.Error("IsTestFile filter wrong")
	}
}
