package doccheck

import (
	"reflect"
	"testing"
)

// F-0619 crit. 1 (the extractor moved from app, behaviour unchanged)
func TestCitedPathLinesKeepTheLine(t *testing.T) {
	text := "`internal/x/y.go` `internal/x/y.go:12` `internal/x/z.go:12-30` `./a/b.md` `https://h/a/b.md` `a/*.go` `internal/x` `internal/x/y.go:99` `a/{b}.go` `a/b/`"
	want := []CitedPath{
		{Path: "internal/x/y.go"},
		{Path: "internal/x/y.go", Line: "12"},
		{Path: "internal/x/z.go", Line: "12-30"},
		{Path: "a/b.md"},
		{Path: "internal/x/y.go", Line: "99"},
	}
	if got := CitedPathLines(text); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
