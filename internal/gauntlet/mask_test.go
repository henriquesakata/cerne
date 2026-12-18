package gauntlet

import (
	"errors"
	"strings"
	"testing"
)

func TestMaskParseApply(t *testing.T) { // F-0609 crit. 1
	m, err := ParseMask([]byte("# Resposta==>Resposta\n\nfoo==>bar\nbar==>\n=>x==>y\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	if m.Len() != 4 {
		t.Fatalf("pairs = %d", m.Len())
	}
	// in order: foo->bar, then bar->"" ; exact case; all occurrences; first ==> splits
	if got := m.Apply("# Resposta foo FOO foo =>x"); got != "Resposta  FOO  y" {
		t.Fatalf("got %q", got)
	}
}

func TestMaskParseRefusals(t *testing.T) { // F-0609 crit. 2
	for _, c := range []struct{ in, line string }{
		{"a==>b\nno arrow\n", "2"},
		{"==>b\n", "1"},
		{"\n\n", "0"},
		{"", "0"},
	} {
		_, err := ParseMask([]byte(c.in), "")
		if !errors.Is(err, ErrMaskLine) {
			t.Fatalf("%q: %v", c.in, err)
		}
		if c.line != "0" && !strings.Contains(err.Error(), "line "+c.line) {
			t.Fatalf("%q: no line number: %v", c.in, err)
		}
	}
}

func TestMaskScan(t *testing.T) { // F-0609 crit. 5
	m, err := ParseMask([]byte("cerne==>x\n/Users/me/run==>\n# Resposta==>\n"), "acme")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join([]string{
		"concerne is fine",         // 1 whole word only
		"the Cerne project",        // 2 case-insensitive
		"see /Users/me/run/a",      // 3 path edge with "/" matches anywhere
		"lado a lado is fine",      // 4
		"x lado A, Side-B, lado_A", // 5
		"Acme_corp is fine, acme.", // 6 only the last
		"## # Resposta here",       // 7 term starting with #
		"inside A is fine",         // 8
	}, "\n")
	got := m.Scan("src.md", text, true)
	want := []string{"src.md:2: Cerne", "src.md:3: /Users/me/run", "src.md:5: lado A", "src.md:5: Side-B", "src.md:5: lado_A", "src.md:6: acme", "src.md:7: # Resposta"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestMaskScanReportsAnOccurrenceOnce(t *testing.T) { // F-0609 crit. 6
	m, _ := ParseMask([]byte("cerne==>X\n"), "cerne")
	if got := m.Scan("f.md", "a\nb\nCerne here", true); len(got) != 1 || got[0] != "f.md:3: Cerne" {
		t.Fatalf("got %q", got)
	}
}

func TestMaskParseStripsBOM(t *testing.T) { // F-0609 crit. 1
	m, err := ParseMask([]byte("\ufefffoo==>bar\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Apply("foo"); got != "bar" {
		t.Fatalf("got %q", got)
	}
}
