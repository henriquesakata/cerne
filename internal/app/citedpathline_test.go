package app

import (
	"reflect"
	"testing"

	"github.com/henriquesakata/cerne/internal/doccheck"
)

// F-0619 crit. 1
func TestCitedPathLinesKeepTheLine(t *testing.T) {
	text := "`internal/x/y.go` `internal/x/y.go:12` `internal/x/z.go:12-30` `./a/b.md` `https://h/a/b.md` `a/*.go` `internal/x` `internal/x/y.go:99`"
	want := []doccheck.CitedPath{
		{Path: "internal/x/y.go"},
		{Path: "internal/x/y.go", Line: "12"},
		{Path: "internal/x/z.go", Line: "12-30"},
		{Path: "a/b.md"},
		{Path: "internal/x/y.go", Line: "99"},
	}
	if got := doccheck.CitedPathLines(text); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	// citedPaths keeps answering the bare, de-duplicated paths.
	if got := citedPaths(text); !reflect.DeepEqual(got, []string{"internal/x/y.go", "internal/x/z.go", "a/b.md"}) {
		t.Fatalf("citedPaths = %v", got)
	}
}
