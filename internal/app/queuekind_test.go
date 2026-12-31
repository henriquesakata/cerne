package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// F-0806 crit. 11: every kind the queue declares says what it writes, on what,
// with which text and how: a new one that misses any of them fails here.
func TestEveryQueuedKindSaysWhatItIs(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "queue.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	ast.Inspect(f, func(n ast.Node) bool {
		if v, ok := n.(*ast.ValueSpec); ok && len(v.Values) == 1 && strings.HasPrefix(v.Names[0].Name, "queued") {
			if lit, ok := v.Values[0].(*ast.BasicLit); ok {
				kind, _ := strconv.Unquote(lit.Value)
				kinds = append(kinds, kind)
			}
		}
		return true
	})
	if len(kinds) < 3 {
		t.Fatalf("kinds = %v", kinds)
	}
	for _, kind := range kinds {
		s := queued{queuedArgs: queuedArgs{Kind: kind, Work: "W-0001", Card: "F-0001", IDs: []string{"F-0002"}, Text: "t", Reason: "r"}}.says()
		if s.what == "" || s.what == unknownWhat || len(s.targets) == 0 || len(s.writes) == 0 || s.text == "" || s.mutate == nil {
			t.Errorf("kind %q says %+v", kind, s)
		}
	}
}
