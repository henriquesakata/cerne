package app

import "testing"

// An edit: context reads as the file it names: a change that takes the note out
// of the file it helped on stays refused, and the card's record keeps path:.
//
// F-0825 crit. 1
func TestEditContextReadsAsTheFile(t *testing.T) {
	helped := []ContextFeedback{{Context: "edit:a/x.go", Helped: 1}}
	when := []string{"edit:a/**"}
	for name, to := range map[string]struct {
		when  []string
		takes bool
	}{"the file leaves": {[]string{"edit:b/**"}, true}, "no condition": {nil, true}, "the file stays": {[]string{"edit:a/x.go"}, false}} {
		if got := takesHelped(helped, nil, when, to.when, nil, nil); got != to.takes {
			t.Errorf("%s: takes = %v", name, got)
		}
	}
	known := func(string) bool { return true }
	if got := recordContext("edit:a/x.go", nil, nil, known); got != "path:a/x.go" {
		t.Errorf("record = %q", got)
	}
}
