package gauntlet

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// fileDiff is a one-hunk git diff of path; each line opens with ' ', '-' or '+'.
func fileDiff(path string, lines ...string) string {
	var old, new int
	for _, l := range lines {
		if l[0] != '+' {
			old++
		}
		if l[0] != '-' {
			new++
		}
	}
	return fmt.Sprintf("diff --git a/%[1]s b/%[1]s\n--- a/%[1]s\n+++ b/%[1]s\n@@ -10,%d +10,%d @@\n%s\n",
		path, old, new, strings.Join(lines, "\n"))
}

// loosened is the block of loosened tests of the bundle of diff.
func loosened(t *testing.T, diff string, patterns ...string) string {
	t.Helper()
	got, err := Assemble(Input{Lang: doclang.EN, Spec: specPT, Diff: diff, TestPatterns: patterns})
	if err != nil {
		t.Fatal(err)
	}
	block := between(t, got, "=== LOOSENED TESTS (start) ===\n", "=== LOOSENED TESTS (end) ===")
	if strings.Index(got, "=== LOOSENED TESTS (end) ===") > strings.Index(got, "=== DIFF (start) ===") {
		t.Errorf("the block must come before the diff:\n%s", got)
	}
	return block
}

// signals is the item lines of the block.
func signals(block string) []string {
	var out []string
	for _, l := range strings.Split(block, "\n") {
		if item, ok := strings.CutPrefix(l, "- "); ok {
			out = append(out, item)
		}
	}
	return out
}

func wantSignals(t *testing.T, diff string, want ...string) {
	t.Helper()
	if got := signals(loosened(t, diff)); !slices.Equal(got, want) {
		t.Errorf("signals:\n%q\nwant:\n%q\nfor:\n%s", got, want, diff)
	}
}

// F-0833 crit. 8
func TestLoosenedTestGone(t *testing.T) {
	wantSignals(t, fileDiff("a/x_test.go", " package a", "-func TestGone(t *testing.T) {", "-}", "-\tt.Run(\"sub\", f)"),
		"test gone: `TestGone`, `a/x_test.go`:11", "test gone: `sub`, `a/x_test.go`:13")
	wantSignals(t, fileDiff("w.test.ts", "-it('adds two', () => {", "-test.each([1])(\"n %s\", f)", "-describe.skip(`group`, f)"),
		"test gone: `adds two`, `w.test.ts`:10", "test gone: `n %s`, `w.test.ts`:11", "test gone: `group`, `w.test.ts`:12")
	wantSignals(t, fileDiff("test_a.py", "-class TestThing:", "-    async def test_one(self):"),
		"test gone: `TestThing`, `test_a.py`:10", "test gone: `test_one`, `test_a.py`:11")
	// Moved to another file, or removed and brought back in a later commit: no signal.
	wantSignals(t, fileDiff("a_test.go", "-func TestMoved(t *testing.T) {")+fileDiff("b_test.go", "+func TestMoved(t *testing.T) {"))
	wantSignals(t, "commit 1 x\n"+fileDiff("a_test.go", "-func TestBack(t *testing.T) {")+"commit 2 y\n"+fileDiff("a_test.go", "+func TestBack(t *testing.T) {"))
	// Two of a name removed and one added is still one gone.
	wantSignals(t, fileDiff("a_test.go", "-func TestTwin(t *testing.T) {")+fileDiff("b_test.go", "-func TestTwin(t *testing.T) {", "+func TestTwin(t *testing.T) {"),
		"test gone: `TestTwin`, `a_test.go`:10")
	// Outside a test file, in a comment or inside a string: not a declaration.
	wantSignals(t, fileDiff("a.go", "-func TestHelper() {"))
	wantSignals(t, fileDiff("w.test.ts", "-// it('old', f)", "-const s = \"it('x')\"", "-re.test('abc')"))
	// A renamed file is not a removed test.
	wantSignals(t, "diff --git a/a_test.go b/b_test.go\nsimilarity index 100%\nrename from a_test.go\nrename to b_test.go\n")
}

// F-0833 crit. 8
func TestLoosenedFewerChecks(t *testing.T) {
	wantSignals(t, fileDiff("a_test.go", " func TestA(t *testing.T) {", "-\tt.Fatal(1)", "-\tb.Errorf(\"x\")", "-\trequire.NoError(t, err)", "+\tassert.True(t, ok)"),
		"fewer check lines: `a_test.go`:11 (3 removed, 1 added)")
	wantSignals(t, fileDiff("w.spec.js", "-  expect(a).toBe(1)", "-  assert.equal(a, 1)", "-  assert(a)"),
		"fewer check lines: `w.spec.js`:10 (3 removed, 0 added)")
	wantSignals(t, fileDiff("test_a.py", "-    assert x", "-    self.assertEqual(x, 1)", "-    with pytest.raises(ValueError):"),
		"fewer check lines: `test_a.py`:10 (3 removed, 0 added)")
	// Not a check: an error's text, the logger, a helper of the project, a comment.
	wantSignals(t, fileDiff("a_test.go", "-\ts := err.Error()", "-\tlog.Fatal(err)", "-\tmustEqual(t, a, b)", "-\t// t.Fatal(1)"))
	// As many added as removed, and a file that is no test.
	wantSignals(t, fileDiff("a_test.go", "-\tt.Fatal(1)", "+\tt.Fatal(2)"))
	wantSignals(t, fileDiff("a.go", "-\tt.Fatal(1)"))
	// The count follows a renamed file across commits.
	rename := "diff --git a/a_test.go b/b_test.go\nrename from a_test.go\nrename to b_test.go\n"
	wantSignals(t, fileDiff("a_test.go", "+\tt.Fatal(1)")+rename+fileDiff("b_test.go", "-\tt.Fatal(1)"))
}

// F-0833 crit. 8, 12: what is in a hunk is content, whatever it looks like,
// and the names and paths, written by the author of the diff, stay on one line.
func TestLoosenedContentIsNotStructure(t *testing.T) {
	wantSignals(t, fileDiff("a_test.go",
		"--- a/other.go", "-++ b/other.go", "-@@ -1 +1 @@", "-diff --git a/x b/x",
		"+++ b/evil.go", "+-- a/evil.go", "+@@ -9,9 +9,9 @@", "+diff --git a/y b/y",
		"-\tt.Fatal(1)"),
		"fewer check lines: `a_test.go`:14 (1 removed, 0 added)")
	long := strings.Repeat("n", 200)
	wantSignals(t, fileDiff("w.test.js", "-it('a`b\x1b\u2028c "+long+"', f)"),
		"test gone: `abc "+long[:116]+"`, `w.test.js`:10")
	// A path git quotes: non-ASCII, and a space with the tab git closes it with.
	wantSignals(t, "diff --git \"a/caf\\303\\251_test.go\" \"b/caf\\303\\251_test.go\"\n--- \"a/caf\\303\\251_test.go\"\n+++ /dev/null\n@@ -1 +0,0 @@\n-func TestC(t *testing.T) {\n"+
		"diff --git a/a b_test.go b/a b_test.go\n--- a/a b_test.go\t\n+++ /dev/null\n@@ -1 +0,0 @@\n-func TestD(t *testing.T) {\n",
		"test gone: `TestC`, `café_test.go`:1", "test gone: `TestD`, `a b_test.go`:1")
}

// F-0833 crit. 9, 11
func TestLoosenedWords(t *testing.T) {
	for _, tc := range []struct {
		lang                     doclang.Lang
		start, end, ask, nothing string
	}{
		{doclang.EN, "=== LOOSENED TESTS (start) ===", "=== LOOSENED TESTS (end) ===",
			"Each item is a place to look, not a defect: report as a finding only what weakened the proof with no reason in the criteria or in the declared deviations.",
			"No signal found. The search only knows Go, JavaScript, TypeScript and Python: for any other language this says nothing."},
		{doclang.PT, "=== TESTES AFROUXADOS (início) ===", "=== TESTES AFROUXADOS (fim) ===",
			"Cada item é um lugar para olhar, não um defeito: aponte como achado só o que afrouxou a prova sem motivo nos critérios ou nos desvios declarados.",
			"Nenhum sinal encontrado. A busca só conhece Go, JavaScript, TypeScript e Python: sobre outra linguagem isto não diz nada."},
	} {
		for diff, want := range map[string]string{
			"d": tc.nothing,
			fileDiff("a_test.go", "-func TestA(t *testing.T) {"): tc.ask,
		} {
			got, err := Assemble(Input{Lang: tc.lang, Spec: specPT, Diff: diff})
			if err != nil {
				t.Fatal(err)
			}
			block := between(t, got, tc.start, tc.end)
			if !strings.Contains(block, "\n"+want+"\n") {
				t.Errorf("%s: block lacks the line %q:\n%s", tc.lang, want, block)
			}
		}
	}
}

// F-0833 crit. 8
func TestLoosenedSkipAdded(t *testing.T) {
	wantSignals(t, fileDiff("a_test.go", "+\tt.Skip(\"later\")", "+\t\tb.Skipf(\"x\")", "+\ttb.SkipNow()"),
		"skip or focus added: `a_test.go`:10", "skip or focus added: `a_test.go`:11", "skip or focus added: `a_test.go`:12")
	for _, line := range []string{"it.skip('a', f)", "test.todo('a')", "test.only('a', f)", "test.describe.skip('a', f)",
		"it.concurrent.skip('a', f)", "xit('a', f)", "xtest('a', f)", "xdescribe('a', f)", "fit('a', f)", "fdescribe('a', f)",
		"describe.skip.each([1])('a', f)", "test.fixme()", "it.skipIf(ci)('a', f)", "test.skip(isWindows, 'x')"} {
		diff := fileDiff("w.test.ts", "+  "+line)
		if got := signals(loosened(t, diff)); !slices.Equal(got, []string{"skip or focus added: `w.test.ts`:10"}) {
			t.Errorf("%s: %q", line, got)
		}
	}
	for _, line := range []string{"@pytest.mark.skip", "@pytest.mark.skipif(x, reason='y')", "@unittest.skip('a')",
		"@unittest.skipUnless(x, 'a')", "    pytest.skip('a')", "    self.skipTest('a')", "pytestmark = pytest.mark.skip"} {
		diff := fileDiff("test_a.py", "+"+line)
		if got := signals(loosened(t, diff)); !slices.Equal(got, []string{"skip or focus added: `test_a.py`:10"}) {
			t.Errorf("%s: %q", line, got)
		}
	}
	// Not a skip: a query's skip, a fit of the code, a removed skip, a comment, no test file.
	wantSignals(t, fileDiff("w.test.ts", "+query.skip(10)", "+model.fit(x)", "+profit(x)", "-it.skip('a', f)", "+it('a', f)", "+// it.skip('a')"))
	wantSignals(t, fileDiff("a.go", "+\tt.Skip()"))
}

// F-0833 crit. 8: a silencer counts in any file, written as the comment it is.
func TestLoosenedCheckerSilenced(t *testing.T) {
	for file, line := range map[string]string{
		"a.ts": "// eslint-disable-next-line no-console", "b.ts": "// @ts-ignore", "c.ts": "// @ts-nocheck",
		"d.ts": "{/* biome-ignore lint: x */}", "e.go": "x() //nolint:errcheck", "f.py": "import x  # noqa: F401",
		"g.py": "y = f()  # type: ignore", "h.js": "/* istanbul ignore next */", "i.js": "eval(x) // nosemgrep",
		"j.yml": "key: abc # gitleaks:allow", "k_test.go": "//nolint", "l.vue": "<!-- eslint-disable -->",
	} {
		diff := fileDiff(file, "+"+line)
		if got := signals(loosened(t, diff)); !slices.Equal(got, []string{"checker silenced: `" + file + "`:10"}) {
			t.Errorf("%s: %q", line, got)
		}
	}
	// Removed, or only named in a string or in prose.
	wantSignals(t, fileDiff("a.go", "-x() //nolint", "+var re = \"eslint-disable|nolint|noqa\"", "+// the noqa comments", "+type: ignore"))
}

// F-0833 crit. 10
func TestLoosenedAtMostTwenty(t *testing.T) {
	var lines []string
	for range 25 {
		lines = append(lines, "+\tt.Skip()")
	}
	for i := range 3 {
		lines = append(lines, fmt.Sprintf("+x%d() //nolint", i))
	}
	diff := fileDiff("a_test.go", lines...) + fileDiff("b_test.go", "-func TestLast(t *testing.T) {", "-\tt.Fatal(1)")
	block := loosened(t, diff)
	got := signals(block)
	// One of each kind per turn: the few of the other kinds all fit, and the
	// rest are the first skips; they are listed in the order of the diff.
	want := []string{}
	for i := range 15 {
		want = append(want, fmt.Sprintf("skip or focus added: `a_test.go`:%d", 10+i))
	}
	want = append(want, "checker silenced: `a_test.go`:35", "checker silenced: `a_test.go`:36", "checker silenced: `a_test.go`:37",
		"test gone: `TestLast`, `b_test.go`:10", "fewer check lines: `b_test.go`:11 (1 removed, 0 added)")
	if !slices.Equal(got, want) {
		t.Errorf("signals:\n%q\nwant:\n%q", got, want)
	}
	if !strings.Contains(block, "\nLeft out: skip or focus added 10.\n") {
		t.Errorf("no count of what was left out:\n%s", block)
	}
	// Twenty fit whole.
	whole := loosened(t, fileDiff("a_test.go", lines[:20]...))
	if len(signals(whole)) != 20 || strings.Contains(whole, "Left out") {
		t.Errorf("20 signals fit:\n%s", whole)
	}
}

// F-0833 crit. 8: a test that writes a skip, a check or a silencer in a string,
// as the fixtures of a scanner do, did not add or remove one.
func TestLoosenedNotInsideAString(t *testing.T) {
	wantSignals(t, fileDiff("a_test.go",
		`+	src := "t.Skip()"`, "+	raw := `x() //nolint`", `+	re := "// eslint-disable"`, `-	want("t.Fatal(1)")`, `-	c := '"'; s := "assert.True(t)"`))
	wantSignals(t, fileDiff("w.test.ts", `+const a = "it.skip('x')"`, `-const b = 'expect(1)'`))
	// An apostrophe in a comment does not hide the silencer after it.
	wantSignals(t, fileDiff("f.py", "+x = 1  # don't  # noqa"), "checker silenced: `f.py`:10")
}

// changed asserts the signals of one changed line of file.
func changed(t *testing.T, file, line string, kinds ...string) {
	t.Helper()
	var want []string
	for _, k := range kinds {
		switch k {
		case "checks":
			want = append(want, "fewer check lines: `"+file+"`:10 (1 removed, 0 added)")
		case "skip":
			want = append(want, "skip or focus added: `"+file+"`:10")
		case "silenced":
			want = append(want, "checker silenced: `"+file+"`:10")
		}
	}
	op := "+"
	if slices.Contains(kinds, "checks") {
		op = "-"
	}
	if got := signals(loosened(t, fileDiff(file, op+line))); !slices.Equal(got, want) {
		t.Errorf("%s %q: %q, want %q", file, line, got, want)
	}
}

// F-0833 crit. 8: a line is read once, left to right, so a quote or a star in a
// comment or a pattern does not hide the code after it.
func TestLoosenedLineReadLeftToRight(t *testing.T) {
	for _, line := range []string{"/* c */ it.skip('a', f)", "foo(/* don't */); it.skip('a', f)",
		"re(/['x]/); it.skip('a', f)", "*/ it.skip('a', f)", "const u = 'http://x'; it.skip('a', f)",
		"x = a / b; it.skip('a', '/')"} {
		changed(t, "w.test.ts", line, "skip")
	}
	changed(t, "a_test.go", "*p = 1; t.Skip()", "skip")
	changed(t, "a_test.go", "/* a */ t.Fatal(1)", "checks")
	changed(t, "a_test.go", "*got = 1; t.Fatal()", "checks")
	changed(t, "w.test.ts", `const m = /"/; expect(x).toBe("a")`, "checks")
	changed(t, "w.test.tsx", `<A {...p} /> // eslint-disable-line`, "silenced")
	changed(t, "w.test.tsx", `return <p>a</p> // eslint-disable-line`, "silenced")
	changed(t, "c.yml", "k: it's a 'b' # gitleaks:allow", "silenced")
	// What a comment says is no code, and a star before a space opens one.
	wantSignals(t, fileDiff("w.test.ts", "-run() // was expect(r).toBe(1)", "-\t * expect(a)", "-*", "+// it.skip('a')", "+x(/* it.skip('a') */)"))
	// So replacing the real check with such a comment is seen.
	wantSignals(t, fileDiff("w.test.ts", "-expect(r).toBe(1)", "+run() // was expect(r).toBe(1)"),
		"fewer check lines: `w.test.ts`:10 (1 removed, 0 added)")
}

// F-0833 crit. 8
func TestLoosenedSilencerForms(t *testing.T) {
	for _, line := range []string{"# flake8: noqa", "# ruff: noqa", "# ruff: noqa: E501", "x()  # test fixture gitleaks:allow"} {
		changed(t, "f.py", line, "silenced")
	}
	changed(t, "a.go", "x()  // test fixture gitleaks:allow", "silenced")
	changed(t, "a.go", `x("test fixture gitleaks:allow")`)
}

// F-0833 crit. 8
func TestLoosenedMoreForms(t *testing.T) {
	for _, line := range []string{"expect.soft(a).toBe(1)", "await expect.poll(f).toBe(1)", "expect<string>(a).toBe(b)",
		"assertEquals(a, b)", "assert.strict.equal(a, b)"} {
		changed(t, "w.test.ts", line, "checks")
	}
	changed(t, "w.test.ts", "x(expect.any(String), expect.objectContaining({}))")
	for _, line := range []string{"this.skip()", "t.skip('later')", "ctx.skip()", "suite.skip('a', f)", "fit('a', f)", "fdescribe(`a`, f)", "fit("} {
		changed(t, "w.test.js", line, "skip")
	}
	changed(t, "w.test.js", "fit(model, data)")
	changed(t, "w.test.js", "fdescribe(x)")
	for _, line := range []string{"raise unittest.SkipTest('a')", "raise SkipTest"} {
		changed(t, "test_a.py", line, "skip")
	}
	changed(t, "test_a.py", "from unittest import SkipTest")
}

// binaryDiff is what git writes for a changed file it shows as binary.
func binaryDiff(old, new string) string {
	side := func(prefix, p string) string {
		if p == "" {
			return "/dev/null"
		}
		return prefix + p
	}
	return fmt.Sprintf("diff --git a/x b/x\nindex 1..2 100644\nBinary files %s and %s differ\n", side("a/", old), side("b/", new))
}

// F-0833 crit. 8, 11: a test file git shows as binary is not read, and the
// block says so instead of passing it for searched.
func TestLoosenedBinaryTestFiles(t *testing.T) {
	note := "\nTest files the diff shows as binary, which were not read: "
	block := loosened(t, binaryDiff("a_test.go", "a_test.go")+binaryDiff("img.png", "img.png"))
	if !strings.Contains(block, "No signal found.") || !strings.HasSuffix(block, note+"`a_test.go`.\n") {
		t.Errorf("after the sentence:\n%s", block)
	}
	// After the items, deleted and created ones too, each once, five at most,
	// and none counts among the twenty.
	diff := fileDiff("z_test.go", slices.Repeat([]string{"+\tt.Skip()"}, 20)...) +
		binaryDiff("a_test.go", "") + binaryDiff("", "b_test.go") + binaryDiff("", "b_test.go") +
		binaryDiff("c d and e_test.go", "c d and e_test.go")
	for _, n := range []string{"f", "g", "h", "i"} {
		diff += binaryDiff(n+"_test.go", n+"_test.go")
	}
	block = loosened(t, diff)
	want := note + "`a_test.go`, `b_test.go`, `c d and e_test.go`, `f_test.go`, `g_test.go` (and 2 more).\n"
	if !strings.HasSuffix(block, want) || len(signals(block)) != 20 || strings.Contains(block, "Left out") {
		t.Errorf("want %q at the end of:\n%s", want, block)
	}
	// None in a bundle with no binary test file.
	if got := loosened(t, binaryDiff("img.png", "img.png")); strings.Contains(got, "binary") {
		t.Errorf("no test file is binary:\n%s", got)
	}
}

// F-0833 crit. 10: the limit falls in the middle of a turn.
func TestLoosenedLimitInTheMiddleOfATurn(t *testing.T) {
	var lines []string
	for i := range 10 {
		lines = append(lines, fmt.Sprintf("-func TestG%d(t *testing.T) {", i), "+\tt.Skip()", "+x() //nolint")
	}
	block := loosened(t, fileDiff("a_test.go", lines...))
	if n := len(signals(block)); n != 20 {
		t.Errorf("%d signals:\n%s", n, block)
	}
	if !strings.Contains(block, "\nLeft out: test gone 3; skip or focus added 3; checker silenced 4.\n") {
		t.Errorf("counts:\n%s", block)
	}
}

// F-0833 crit. 8: the sides of a diff that have no name or no newline.
func TestLoosenedEdgesOfADiff(t *testing.T) {
	// A removed line is of the old file: a test renamed to a name that is no
	// test is gone.
	wantSignals(t, "diff --git a/x_test.go b/x.bak\nrename from x_test.go\nrename to x.bak\n--- a/x_test.go\n+++ b/x.bak\n@@ -3 +3 @@\n-func TestOld(t *testing.T) {\n+// gone\n",
		"test gone: `TestOld`, `x_test.go`:3")
	// The marker of a missing newline counts as no line.
	wantSignals(t, "diff --git a/a_test.go b/a_test.go\n--- a/a_test.go\n+++ b/a_test.go\n@@ -1 +1,2 @@\n-x\n\\ No newline at end of file\n+x\n+\tt.Skip()\n",
		"skip or focus added: `a_test.go`:2")
	// /dev/null is no name: deleted files are counted each on its own.
	var deleted string
	for _, f := range []string{"a_test.go", "b_test.go"} {
		deleted += "diff --git a/" + f + " b/" + f + "\ndeleted file mode 100644\n--- a/" + f + "\n+++ /dev/null\n@@ -1 +0,0 @@\n-\tt.Fatal(1)\n"
	}
	wantSignals(t, deleted+"diff --git a/c_test.go b/c_test.go\nnew file mode 100644\n--- /dev/null\n+++ b/c_test.go\n@@ -0,0 +1 @@\n+\tt.Fatal(1)\n",
		"fewer check lines: `a_test.go`:1 (1 removed, 0 added)", "fewer check lines: `b_test.go`:1 (1 removed, 0 added)")
}
