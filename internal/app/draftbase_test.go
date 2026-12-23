package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0714 crit. 1, 2
func TestDraftBaseLineInAndOut(t *testing.T) {
	stored := []byte("---\ncerne_id: F-0001\nk: v\n---\n\n# Title\n")
	line := "cerne_base: " + ContentHash(stored)[:12] + "\n"
	want := "---\ncerne_id: F-0001\n" + line + "k: v\n---\n\n# Title"
	body := strings.TrimRight(string(stored), "\n")
	if got := AddDraftBase(body, stored); got != want {
		t.Errorf("AddDraftBase:\n%q\nwant\n%q", got, want)
	}
	if got := AddDraftBase(strings.Replace(want, line, "cerne_base: 000000000000\n", 1), stored); got != want {
		t.Errorf("an old line is replaced:\n%q", got)
	}
	for _, plain := range []string{"# Title", "---\n\ntext\n---\n", "---\nother: 1\n---\n\nx"} {
		if got := AddDraftBase(plain, stored); got != plain {
			t.Errorf("no cerne_id block: %q became %q", plain, got)
		}
	}
	if got := StripDraftBase("\ufeff\r\n---\r\ncerne_id: F-0001\r\ncerne_base: abc\r\n---\r\n\r\ncerne_base: kept\r\n"); got != "\ufeff\r\n---\r\ncerne_id: F-0001\r\n---\r\n\r\ncerne_base: kept\r\n" {
		t.Errorf("strip: %q", got)
	}
}

// F-0714 crit. 2
func TestStampedDocDropsDraftBase(t *testing.T) {
	got, err := stampedDoc("F-0001", "spec", "---\ncerne_id: F-0001\ncerne_base: 0123456789ab\n---\n\nbody\n", false)
	if err != nil {
		t.Fatal(err)
	}
	if got != "---\ncerne_id: F-0001\n---\n\nbody\n" {
		t.Errorf("stored: %q", got)
	}
}

// F-0714 crit. 4, 5, 7
func TestDraftBaseRule(t *testing.T) {
	me := draftWriter{session: "s-me", actor: "agent:m"}
	other := func(session, actor, reason string) *domain.Event {
		return &domain.Event{Actor: actor, Payload: map[string]string{"session": session, "reason": reason}}
	}
	theirs, mine := other("s-other", "agent:m", ""), other("s-me", "agent:m", "")
	doc := func(lines ...string) []byte { return []byte(strings.Join(lines, "\n") + "\n") }
	// w is the write that turned before into after.
	w := func(ev *domain.Event, before, after []byte) draftWrite {
		return draftWrite{before: before, after: after, ev: ev, subject: "s"}
	}
	stub := func(l string) bool { return l == "## Template" }
	base := doc("a", "b")
	for _, tc := range []struct {
		name       string
		writes     []draftWrite // newest first
		cur, draft []byte
		who        draftWriter
		mode       draftMode
		refuse     bool
		lost       []string
		warn       bool
	}{
		{name: "their addition", writes: []draftWrite{w(theirs, base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base, refuse: true, lost: []string{"- c"}},
		{name: "their removal", writes: []draftWrite{w(theirs, base, doc("a"))}, cur: doc("a"), draft: base, refuse: true, lost: []string{"+ b"}},
		{name: "both", writes: []draftWrite{w(theirs, base, doc("a", "B"))}, cur: doc("a", "B"), draft: base, refuse: true, lost: []string{"- B", "+ b"}},
		{name: "nothing to lose", writes: []draftWrite{w(theirs, base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: doc("x", "a", "c")},
		{name: "repeated line", writes: []draftWrite{w(theirs, base, doc("a", "b", "b", "b"))}, cur: doc("a", "b", "b", "b"), draft: doc("a", "b", "b"), refuse: true, lost: []string{"- b"}},
		{name: "order only", writes: []draftWrite{w(theirs, base, doc("b", "a"))}, cur: doc("b", "a"), draft: base},
		{name: "blank and template lines", writes: []draftWrite{w(theirs, base, doc("a", "b", "", "## Template"))}, cur: doc("a", "b", "", "## Template"), draft: base},
		{name: "a later write took it out", writes: []draftWrite{w(mine, doc("a", "b", "c"), base), w(theirs, base, doc("a", "b", "c"))}, cur: base, draft: base},
		{name: "base not in history", writes: []draftWrite{w(mine, base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base, mode: draftUnfound, refuse: true, lost: []string{"- c"}},
		{name: "no author event", writes: []draftWrite{w(nil, base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base, refuse: true, lost: []string{"- c"}},
		{name: "cost stamp of this session", writes: []draftWrite{w(other("s-me", "agent:m", cost.ReasonStamp), base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base, refuse: true, lost: []string{"- c"}},
		{name: "own write in between", writes: []draftWrite{w(mine, doc("a", "b", "c"), doc("a", "b", "c", "d")), w(theirs, base, doc("a", "b", "c"))}, cur: doc("a", "b", "c", "d"), draft: base, refuse: true, lost: []string{"- c"}},
		{name: "own writes only", writes: []draftWrite{w(mine, base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base},
		{name: "person at the terminal", writes: []draftWrite{w(other("", "ana", ""), base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base, who: draftWriter{actor: "ana"}},
		{name: "uncertain", writes: []draftWrite{w(other("", "agent:m", ""), base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base, who: draftWriter{actor: "agent:m"}, warn: true},
		{name: "one side has a session", writes: []draftWrite{w(other("", "agent:m", ""), base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base, refuse: true, lost: []string{"- c"}},
		{name: "written over keeping their text", writes: []draftWrite{w(mine, doc("a", "b", "c"), doc("a", "b", "c", "d")), w(theirs, base, doc("a", "b", "c"))}, cur: doc("a", "b", "c", "d"), draft: doc("a", "b", "d"), refuse: true, lost: []string{"- c"}},

		{name: "no base, own last write", writes: []draftWrite{w(mine, base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base, mode: draftNoBase},
		{name: "no base, their last write", writes: []draftWrite{w(theirs, base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base, mode: draftNoBase, refuse: true, lost: []string{"- c"}},
		{name: "no base, nothing missing", writes: []draftWrite{w(theirs, base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: doc("a", "b", "c", "d"), mode: draftNoBase},
		{name: "no base, one side has a session", writes: []draftWrite{w(other("", "agent:m", ""), base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base, mode: draftNoBase, warn: true},
		{name: "no base, uncertain", writes: []draftWrite{w(other("", "agent:m", ""), base, doc("a", "b", "c"))}, cur: doc("a", "b", "c"), draft: base, who: draftWriter{actor: "agent:m"}, mode: draftNoBase, warn: true},
		{name: "no base, no history", cur: doc("a", "b"), draft: doc("a"), mode: draftNoBase, refuse: true, lost: []string{"- b"}},
	} {
		if tc.who == (draftWriter{}) {
			tc.who = me
		}
		got := judgeDraft(tc.writes, tc.cur, tc.draft, tc.who, stub, tc.mode)
		if got.refuse != tc.refuse || (tc.refuse && !slices.Equal(got.lost, tc.lost)) || (got.warn != "") != tc.warn {
			t.Errorf("%s: refuse %v lost %q warn %q, want %v %q %v", tc.name, got.refuse, got.lost, got.warn, tc.refuse, tc.lost, tc.warn)
		}
	}
	last := judgeDraft([]draftWrite{w(mine, base, doc("a", "b", "c", "d")), {before: base, after: doc("a", "b", "c"), ev: theirs, subject: "theirs"}}, doc("a", "b", "c", "d"), base, me, stub, draftBased).last
	if last == nil || last.subject != "theirs" {
		t.Errorf("last alien write = %+v", last)
	}
}
