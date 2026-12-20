package gauntlet

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

func packSources(t *testing.T) (ours, bar []string) {
	t.Helper()
	d := t.TempDir()
	for i, name := range []string{"entrega-um.png", "entrega-dois.png"} {
		p := filepath.Join(d, name)
		os.WriteFile(p, []byte{0, 1, byte(i)}, 0o644)
		ours = append(ours, p)
		q := filepath.Join(d, "ref-"+name)
		os.WriteFile(q, []byte{9, 8, byte(i)}, 0o644)
		bar = append(bar, q)
	}
	return ours, bar
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBuildPackNamesAndBytes(t *testing.T) { // F-0596 crit. 1
	for _, side := range []string{"A", "B"} {
		other := map[string]string{"A": "B", "B": "A"}[side]
		ours, bar := packSources(t)
		out := filepath.Join(t.TempDir(), "judge")
		if err := BuildPack(out, ours, bar, side, "q?", doclang.PT, nil, nil); err != nil {
			t.Fatal(err)
		}
		for i := range ours {
			n := string(rune('1' + i))
			if got := read(t, filepath.Join(out, side+"-"+n+".png")); got != read(t, ours[i]) {
				t.Errorf("side %s: %s-%s.png is not our file %d", side, side, n, i)
			}
			if got := read(t, filepath.Join(out, other+"-"+n+".png")); got != read(t, bar[i]) {
				t.Errorf("side %s: %s-%s.png is not the bar file %d", side, other, n, i)
			}
		}
	}
}

func TestRequestContent(t *testing.T) { // F-0596 crit. 2
	pairs := [][2]string{{"A-1.png", "B-1.png"}, {"A-2.png", "B-2.png"}}
	for l, want := range map[doclang.Lang][]string{
		doclang.PT: {"qual é melhor?", "A-1.png", "B-2.png", "VEREDITO: A", "VEREDITO: B", "VEREDITO: EMPATE", "aspas"},
		doclang.EN: {"qual é melhor?", "A-1.png", "B-2.png", "VERDICT: A", "VERDICT: B", "VERDICT: TIE", "quotes"},
	} {
		got := Request("qual é melhor?", pairs, l, nil)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: request lacks %q:\n%s", l, w, got)
			}
		}
		last := strings.TrimSpace(got[strings.LastIndex(strings.TrimSpace(got), "\n")+1:])
		if _, ok := doclang.JudgeVerdict(last); ok {
			t.Errorf("%s: the last line must not be a verdict a reader could mistake: %q", l, last)
		}
		if !strings.HasSuffix(strings.TrimSpace(got), "TIE") && !strings.HasSuffix(strings.TrimSpace(got), "EMPATE") {
			t.Errorf("%s: the request does not end with the fixed line:\n%s", l, got)
		}
	}
}

func TestBuildPackRequestHasNoSourceNames(t *testing.T) { // F-0596 crit. 2
	ours, bar := packSources(t)
	out := filepath.Join(t.TempDir(), "judge")
	if err := BuildPack(out, ours, bar, "A", "q?", doclang.EN, nil, nil); err != nil {
		t.Fatal(err)
	}
	req := read(t, filepath.Join(out, "request.md"))
	for _, p := range append(ours, bar...) {
		if strings.Contains(req, filepath.Base(p)) || strings.Contains(req, filepath.Dir(p)) {
			t.Errorf("request names a source %s:\n%s", p, req)
		}
	}
}

func TestBuildPackRefusals(t *testing.T) { // F-0596 crit. 4
	ours, bar := packSources(t)
	full := t.TempDir()
	os.WriteFile(filepath.Join(full, "x"), nil, 0o644)
	empty := t.TempDir()
	for name, c := range map[string]struct {
		out       string
		ours, bar []string
		want      error
	}{
		"count":      {filepath.Join(t.TempDir(), "o"), ours, bar[:1], ErrPackCount},
		"none":       {filepath.Join(t.TempDir(), "o"), nil, nil, ErrPackCount},
		"unreadable": {filepath.Join(t.TempDir(), "o"), append([]string{"/nope"}, ours[1:]...), bar, ErrPackUnread},
		"not empty":  {full, ours, bar, ErrPackNotEmpty},
	} {
		if err := BuildPack(c.out, c.ours, c.bar, "A", "q?", doclang.EN, nil, nil); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
		if name != "not empty" {
			if _, err := os.Stat(c.out); err == nil {
				t.Errorf("%s: refusal created %s", name, c.out)
			}
		}
	}
	if es, _ := os.ReadDir(full); len(es) != 1 {
		t.Errorf("the non-empty folder changed: %v", es)
	}
	// an existing empty folder is fine
	if err := BuildPack(empty, ours, bar, "B", "q?", doclang.EN, nil, nil); err != nil {
		t.Errorf("empty existing dir: %v", err)
	}
}

func TestDrawSideIsABoth(t *testing.T) { // F-0596 crit. 1
	seen := map[string]bool{}
	for range 200 {
		s := ""
		var err error
		if s, err = realDrawSide(); err != nil {
			t.Fatal(err)
		}
		seen[s] = true
	}
	if !seen["A"] || !seen["B"] || len(seen) != 2 {
		t.Errorf("draw gave %v", seen)
	}
}

func TestBuildPackNeutralTimes(t *testing.T) { // F-0596 crit. 2, review 3
	ours, bar := packSources(t)
	out := filepath.Join(t.TempDir(), "judge")
	if err := BuildPack(out, ours, bar, "A", "q?", doclang.EN, nil, nil); err != nil {
		t.Fatal(err)
	}
	es, _ := os.ReadDir(out)
	var want int64
	for i, e := range append(es, dirEntryOf(t, out)) {
		fi, err := os.Stat(filepath.Join(out, e.Name()))
		if e.Name() == "." {
			fi, err = os.Stat(out)
		}
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			want = fi.ModTime().UnixNano()
		}
		if fi.ModTime().UnixNano() != want {
			t.Errorf("%s mtime %d differs from %d", e.Name(), fi.ModTime().UnixNano(), want)
		}
	}
}

type dotEntry struct{ os.DirEntry }

func (dotEntry) Name() string { return "." }

func dirEntryOf(t *testing.T, dir string) os.DirEntry { return dotEntry{} }

func TestBuildPackRefusesMismatchedExtensions(t *testing.T) { // F-0596 crit. 1, review 4
	d := t.TempDir()
	a, b := filepath.Join(d, "a.png"), filepath.Join(d, "b.jpg")
	os.WriteFile(a, []byte("1"), 0o644)
	os.WriteFile(b, []byte("2"), 0o644)
	out := filepath.Join(t.TempDir(), "o")
	err := BuildPack(out, []string{a}, []string{b}, "A", "q?", doclang.EN, nil, nil)
	if !errors.Is(err, ErrPackExt) || !strings.Contains(err.Error(), ".png") {
		t.Errorf("err = %v, want ErrPackExt naming the extensions", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the refusal created the folder")
	}
}

func maskSources(t *testing.T) (ours, bar []string) {
	t.Helper()
	d := t.TempDir()
	w := func(n, s string) string {
		p := filepath.Join(d, n)
		os.WriteFile(p, []byte(s), 0o644)
		return p
	}
	return []string{w("o.md", "l1 acme\nl2 acme\n")}, []string{w("b.md", "l1\nl2 other acme\n")}
}

func TestBuildPackMasksBothSides(t *testing.T) { // F-0609 crit. 3
	ours, bar := maskSources(t)
	m, _ := ParseMask([]byte("acme==>X\n"), "")
	out := filepath.Join(t.TempDir(), "o")
	if err := BuildPack(out, ours, bar, "A", "about acme?", doclang.EN, m, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(out, "A-1.md")); got != "l1 X\nl2 X\n" {
		t.Errorf("A-1 = %q", got)
	}
	if got := read(t, filepath.Join(out, "B-1.md")); got != "l1\nl2 other X\n" {
		t.Errorf("B-1 = %q", got)
	}
	if r := read(t, filepath.Join(out, "request.md")); !strings.Contains(r, "about X?") || strings.Contains(r, "acme") {
		t.Errorf("request.md = %q", r)
	}
}

func TestBuildPackMaskRefusesNonText(t *testing.T) { // F-0609 crit. 4
	ours, bar := packSources(t)
	m, _ := ParseMask([]byte("acme==>X\n"), "")
	out := filepath.Join(t.TempDir(), "o")
	err := BuildPack(out, ours, bar, "A", "q?", doclang.EN, m, nil)
	if !errors.Is(err, ErrMaskBinary) || !strings.Contains(err.Error(), ours[0]) {
		t.Fatalf("err = %v", err)
	}
	if _, e := os.Stat(out); e == nil {
		t.Error("folder created")
	}
}

func TestBuildPackMaskLeak(t *testing.T) { // F-0609 crit. 6
	ours, bar := maskSources(t)
	m, _ := ParseMask([]byte("acme==>X\n"), "other")
	out := filepath.Join(t.TempDir(), "o")
	err := BuildPack(out, ours, bar, "B", "q about ACME?", doclang.EN, m, nil)
	if !errors.Is(err, ErrPackLeak) {
		t.Fatalf("err = %v", err)
	}
	for _, want := range []string{bar[0] + ":2: other", "request.md: ACME"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "A-1") || strings.Contains(err.Error(), "B-1") {
		t.Errorf("refusal names a pack file: %v", err)
	}
	if _, e := os.Stat(out); e == nil {
		t.Error("folder created")
	}
}

func TestBuildPackWithoutMaskCopiesAndSearchesNothing(t *testing.T) { // F-0609 crit. 7 (pins existing behavior)
	ours, bar := maskSources(t)
	out := filepath.Join(t.TempDir(), "o")
	if err := BuildPack(out, ours, bar, "A", "lado A?", doclang.EN, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(out, "A-1.md")); got != "l1 acme\nl2 acme\n" {
		t.Errorf("A-1 = %q", got)
	}
}

// B-0129: the project name tells the sides apart only when one file of a pair
// has it and the other does not; request.md is the same for both sides.
func TestBuildPackMaskProjectOnlyWhereItTellsTheSidesApart(t *testing.T) {
	d := t.TempDir()
	w := func(n, s string) string {
		p := filepath.Join(d, n)
		os.WriteFile(p, []byte(s), 0o644)
		return p
	}
	m, _ := ParseMask([]byte("zeta==>X\n"), "acme")
	build := func(o, b string) error {
		return BuildPack(filepath.Join(t.TempDir(), "o"), []string{w("o.md", o)}, []string{w("b.md", b)}, "A", "what did acme give?", doclang.EN, m, nil)
	}
	if err := build("acme ran zeta\n", "l1\nAcme tool\n"); err != nil {
		t.Fatalf("project on both sides and in the question: %v", err)
	}
	err := build("acme ran zeta\n", "l1\ntool\n")
	if !errors.Is(err, ErrPackLeak) || !strings.Contains(err.Error(), filepath.Join(d, "o.md")+":1: acme") || strings.Contains(err.Error(), "request.md") {
		t.Errorf("project on one side: err = %v", err)
	}
	err = build("acme ran Zeta\n", "Zeta and acme\n")
	if !errors.Is(err, ErrPackLeak) || !strings.Contains(err.Error(), filepath.Join(d, "o.md")+":1: Zeta") || !strings.Contains(err.Error(), filepath.Join(d, "b.md")+":1: Zeta") {
		t.Errorf("mask term left on both sides: err = %v", err)
	}
}

func packUsage() *PackUsage {
	return &PackUsage{
		Ours: []UsageRow{{Weighted: 1000, Input: 10, CacheCreation: 20, CacheRead: 30, Output: 40}, {Weighted: 2000, Input: 11, CacheCreation: 21, CacheRead: 31, Output: 41}},
		Bar:  []UsageRow{{Weighted: 3000, Input: 12, CacheCreation: 22, CacheRead: 32, Output: 42}, {Weighted: 4000, Input: 13, CacheCreation: 23, CacheRead: 33, Output: 43}},
	}
}

// F-0683 crit. 1: one row per file, labelled as the files, in the language of the project.
func TestRequestCarriesUsageTable(t *testing.T) {
	pairs := [][2]string{{"A-1.png", "B-1.png"}}
	rows := []UsageRow{{Label: "A-1", Weighted: 84153.4, Input: 1, CacheCreation: 2, CacheRead: 3, Output: 4}, {Label: "B-1", Weighted: 99127, Input: 5, CacheCreation: 6, CacheRead: 7, Output: 8}}
	for l, want := range map[doclang.Lang][]string{
		doclang.PT: {"Custo de cada registro (tokens ponderados, a conta do cerne cost)", "| A-1 | 84153,4 | 1 | 2 | 3 | 4 |", "| B-1 | 99127 | 5 | 6 | 7 | 8 |"},
		doclang.EN: {"Cost of each record (weighted tokens, the cerne cost formula)", "| A-1 | 84153.4 | 1 | 2 | 3 | 4 |", "| B-1 | 99127 | 5 | 6 | 7 | 8 |"},
	} {
		got := Request("q?", pairs, l, rows)
		last := strings.Index(got, "VERDICT")
		if l == doclang.PT {
			last = strings.Index(got, "VEREDITO")
		}
		for _, w := range want {
			i := strings.Index(got, w)
			if i < 0 || i < strings.Index(got, "A-1.png / B-1.png") || i > last {
				t.Errorf("%v: %q not between the pairs and the verdict line in\n%s", l, w, got)
			}
		}
	}
	if got := Request("q?", pairs, doclang.EN, nil); strings.Contains(got, "|") {
		t.Errorf("no usage, still a table:\n%s", got)
	}
}

// F-0683 crit. 1: the labels follow the draw and no path or transcript name enters the pack.
func TestBuildPackUsageFollowsTheDraw(t *testing.T) {
	for _, side := range []string{"A", "B"} {
		other := map[string]string{"A": "B", "B": "A"}[side]
		ours, bar := packSources(t)
		out := filepath.Join(t.TempDir(), "judge")
		if err := BuildPack(out, ours, bar, side, "q?", doclang.EN, nil, packUsage()); err != nil {
			t.Fatal(err)
		}
		req := read(t, filepath.Join(out, "request.md"))
		for _, w := range []string{
			"| " + side + "-1 | 1000 | 10 | 20 | 30 | 40 |", "| " + side + "-2 | 2000 | 11 | 21 | 31 | 41 |",
			"| " + other + "-1 | 3000 | 12 | 22 | 32 | 42 |", "| " + other + "-2 | 4000 | 13 | 23 | 33 | 43 |",
		} {
			if !strings.Contains(req, w) {
				t.Errorf("side %s: %q missing in\n%s", side, w, req)
			}
		}
		if strings.Contains(req, filepath.Dir(ours[0])) || strings.Contains(req, ".jsonl") {
			t.Errorf("a path or transcript name entered the request:\n%s", req)
		}
	}
}

// F-0683 crit. 4: a count of usage that is not one per file refuses, writing nothing.
func TestBuildPackUsageCountRefuses(t *testing.T) {
	ours, bar := packSources(t)
	u := packUsage()
	u.Bar = u.Bar[:1]
	out := filepath.Join(t.TempDir(), "judge")
	if err := BuildPack(out, ours, bar, "A", "q?", doclang.EN, nil, u); !errors.Is(err, ErrPackUsage) {
		t.Fatalf("err = %v, want ErrPackUsage", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the refusal created the folder")
	}
}

// F-0683 crit. 2: the value is printed whole (two decimals at most, none when zero), never rounded.
func TestFormatWeighted(t *testing.T) {
	for _, c := range []struct {
		v    float64
		l    doclang.Lang
		want string
	}{{84153.4, doclang.EN, "84153.4"}, {99127, doclang.EN, "99127"}, {7.35, doclang.EN, "7.35"}, {7.35, doclang.PT, "7,35"}, {0, doclang.PT, "0"}} {
		if got := FormatWeighted(c.v, c.l); got != c.want {
			t.Errorf("FormatWeighted(%v, %v) = %q, want %q", c.v, c.l, got, c.want)
		}
	}
}
