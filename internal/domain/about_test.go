package domain

import (
	"errors"
	"slices"
	"testing"
)

// F-0816 crit. 1
func TestNormalizeNoteTriggersAbout(t *testing.T) {
	got, err := NormalizeNoteTriggers([]string{"about: Jira , atlassian,JIRA", "bash:git tag", "edit:src/**"})
	want := []string{"bash:git tag", "edit:src/**", "about:jira,atlassian"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
	for _, c := range []struct {
		in   []string
		want error
	}{
		{[]string{"about:jira", "always"}, ErrTriggerAbout},
		{[]string{"subject", "about:jira"}, ErrTriggerAbout},
		{[]string{"about:jira", "about:atlassian"}, ErrTriggerAbout},
		{[]string{"about:"}, ErrTriggerEmpty},
		{[]string{"about:, ,"}, ErrTriggerEmpty},
		// F-0816 crit. 10
		{[]string{"about:jira,ci"}, ErrAboutShort},
	} {
		if got, err := NormalizeNoteTriggers(c.in); !errors.Is(err, c.want) || got != nil {
			t.Errorf("%q: got %q, %v; want %v", c.in, got, err, c.want)
		}
	}
	if _, err := NormalizeTriggers([]string{"about:jira"}); !errors.Is(err, ErrTriggerKind) {
		t.Errorf("a caveat takes no about: %v", err)
	}
}

// F-0816 crit. 8
func TestUnionTriggersAbout(t *testing.T) {
	for _, c := range []struct {
		in   [][]string
		want []string
	}{
		{[][]string{{"edit:a", "about:jira"}, {"bash:x", "about:atlassian,jira"}}, []string{"edit:a", "bash:x", "about:jira,atlassian"}},
		{[][]string{{"edit:a", "about:jira"}, {"bash:x"}}, []string{"edit:a", "bash:x"}},
		{[][]string{{"about:jira"}, nil}, nil},
		{[][]string{{"about:jira"}, {"subject"}}, []string{"subject"}},
		{[][]string{{"about:jira"}}, []string{"about:jira"}},
	} {
		if got := UnionTriggers(c.in...); !slices.Equal(got, c.want) {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
}
