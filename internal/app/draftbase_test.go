package app

import (
	"strings"
	"testing"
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
