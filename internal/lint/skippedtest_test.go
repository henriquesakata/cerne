package lint

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// skippedNums reads the fixture lines as file and returns, per criterion number,
// whether its mark was read as inside an always skipped test.
func skippedNums(file string, lines []string) map[int]bool {
	out := map[int]bool{}
	for _, m := range ParseTestMarks(file, strings.Join(lines, "\n")) {
		for _, n := range m.Nums {
			out[n] = m.Skipped
		}
	}
	return out
}

// checkSkipped wants the numbers of skipped read as skipped and those of runs
// as running; every one of them must be a mark of the fixture.
func checkSkipped(t *testing.T, file string, lines []string, skipped, runs []int) {
	t.Helper()
	got := skippedNums(file, lines)
	for want, nums := range map[bool][]int{true: skipped, false: runs} {
		for _, n := range nums {
			if v, ok := got[n]; !ok || v != want {
				t.Errorf("%s: mark %d skipped = %v (read: %v), want %v", file, n, v, ok, want)
			}
		}
	}
}

func mk(n string) string { return "// F-9001 crit. " + n }

// F-0833 crit. 3
func TestSkippedMarks_JavaScriptDeclarations(t *testing.T) {
	heads := []string{"it.skip", "test.skip", "it.todo", "test.todo", "test.fixme", "xit", "xtest", "describe.skip", "test.describe.skip", "xdescribe"}
	for _, h := range heads {
		checkSkipped(t, "a.test.ts", []string{h + "('name', () => {", "  " + mk("1"), "})"}, []int{1}, nil)
		checkSkipped(t, "a.test.js", []string{h + ".each(table)('name %s', (v) => {", "  " + mk("1"), "})"}, []int{1}, nil)
	}
	checkSkipped(t, "a.test.tsx", []string{
		"  it.skip(", "    `a ${name}`,", "    () => {", "      " + mk("1"), "    },", "  )",
		"xit.each([", "  [1],", "])('b', () => { " + mk("2"), "})",
	}, []int{1, 2}, nil)
	for _, first := range []string{"test.skip()", "test.fixme();", "test.skip() // why"} {
		checkSkipped(t, "a.spec.ts", []string{"test('a', async ({", "  page,", "}) => {", "  // note", "  " + first, "  " + mk("1"), "})"}, []int{1}, nil)
		checkSkipped(t, "a.spec.ts", []string{mk("1"), "it('a', function () {", "  " + first, "})"}, []int{1}, nil)
	}
	checkSkipped(t, "a.spec.ts", []string{"test('a', () => { test.skip() }) " + mk("1")}, []int{1}, nil)
}

// F-0833 crit. 3
func TestSkippedMarks_PythonAndGo(t *testing.T) {
	for _, deco := range []string{"@pytest.mark.skip", `@pytest.mark.skip(reason="x")`, `@unittest.skip("x")`} {
		checkSkipped(t, "test_a.py", []string{deco, "def test_a():", "    # F-9001 crit. 1"}, []int{1}, nil)
		checkSkipped(t, "test_a.py", []string{deco, "class TestA:", "    def test_b(self):", "        pass  # F-9001 crit. 1"}, []int{1}, nil)
	}
	for _, first := range []string{`pytest.skip("x")`, `self.skipTest("x")`} {
		checkSkipped(t, "a_test.py", []string{
			"async def test_a(", "    self, x: int = f(1),", ") -> None:",
			`    """Doc.`, "", `    More."""`, "", "    # why", "    " + first, "    # F-9001 crit. 1",
		}, []int{1}, nil)
		checkSkipped(t, "a_test.py", []string{"def test_a(self): " + first + "  # F-9001 crit. 1"}, []int{1}, nil)
	}
	for _, first := range []string{`t.Skip("later")`, `t.Skipf("%s", x)`, "t.SkipNow()"} {
		checkSkipped(t, "a_test.go", []string{
			mk("1"), "func TestA(t *testing.T) {", "\tt.Parallel()", "\tt.Helper()", "\t// why", "\t" + first, "\t" + mk("2"), "}",
		}, []int{1, 2}, nil)
	}
	checkSkipped(t, "a_test.go", []string{"func TestA(t *testing.T) { t.Skip() } " + mk("1")}, []int{1}, nil)
}

// F-0833 crit. 4
func TestSkippedMarks_ConditionalSkipsKeepTheProof(t *testing.T) {
	checkSkipped(t, "a.test.ts", []string{
		"test('a', ({ browserName }) => {", "  test.skip(browserName === 'x', 'why')", "  " + mk("1"), "})",
		"test('b', () => {", "  if (ci) {", "    test.skip()", "  }", "  " + mk("2"), "})",
		"test('c', () => {", "  setup()", "  test.skip()", "  " + mk("3"), "})",
		"test.skip(isCI, 'why') " + mk("4"),
		"describe('d', () => {", "  test.skip()", "  " + mk("5"), "})",
	}, nil, []int{1, 2, 3, 4, 5})
	checkSkipped(t, "test_a.py", []string{
		`@pytest.mark.skipif(X, reason="x")`, "def test_a(): pass  # F-9001 crit. 1",
		`@unittest.skipIf(X, "x")`, "def test_b(): pass  # F-9001 crit. 2",
		`@unittest.skipUnless(X, "x")`, "def test_c(): pass  # F-9001 crit. 3",
		"def test_d():", "    if X:", `        pytest.skip("x")`, "    # F-9001 crit. 4",
		"def test_e():", "    setup()", `    pytest.skip("x")`, "    # F-9001 crit. 5",
		"def helper():", `    pytest.skip("x")`, "    # F-9001 crit. 6",
	}, nil, []int{1, 2, 3, 4, 5, 6})
	checkSkipped(t, "a_test.go", []string{
		"func TestA(t *testing.T) {", "\tif windows {", "\t\tt.Skip()", "\t}", "\t" + mk("1"), "}",
		"func TestB(t *testing.T) {", "\tsetup()", "\tt.Skip()", "\t" + mk("2"), "}",
		"func helper(t *testing.T) {", "\tt.Skip()", "\t" + mk("3"), "}",
		"func TestC(t *testing.T) {", `	t.Run("x", func(t *testing.T) {`, "\t\tt.Skip()", "\t\t" + mk("4"), "\t})", "}",
	}, nil, []int{1, 2, 3, 4})
}

// F-0833 crit. 5
func TestSkippedMarks_WhereTheMarkSits(t *testing.T) {
	// after the end of a skipped test, a helper and an ordinary group prove
	checkSkipped(t, "a_test.go", []string{
		mk("1"), "", "// doc", "func TestA(t *testing.T) {", "\tt.Skip()", "}", "",
		mk("2"), "func helper() {}",
	}, []int{1}, []int{2})
	checkSkipped(t, "a.test.ts", []string{
		"it.skip('a', () => {", "})", "", mk("1"), "describe('g', () => {", "  it('b', () => {}) " + mk("2"), "})",
		"describe.skip('h', () => {", "  " + mk("3"), "  it('c', () => {", "    " + mk("4"), "  })", "})",
		"x := 1 " + mk("5"), "it.skip('d', () => {})",
	}, []int{3, 4}, []int{1, 2, 5})
	checkSkipped(t, "test_a.py", []string{
		"# F-9001 crit. 1", "@pytest.mark.skip(", `    reason="x",`, ")", "# F-9001 crit. 2", "@other",
		"class TestA:", "    def test_b(self):  # F-9001 crit. 3", "        pass", "",
		"    def test_c(self):", "        pass  # F-9001 crit. 4", "def helper():  # F-9001 crit. 5", "    pass",
	}, []int{1, 2, 3, 4}, []int{5})
	// another language is read as before
	checkSkipped(t, "a.test.rb", []string{"xit('a') do # F-9001 crit. 1", "end"}, nil, []int{1})
	checkSkipped(t, "a.test.rs", []string{"it.skip('a') // F-9001 crit. 1"}, nil, []int{1})
}

// This repository's own skips all depend on the environment, so the reading
// must call none of its marks skipped. Only a file with a skipped line has its
// marks read: parsing every file takes minutes and proves the same.
// F-0833 crit. 4
func TestSkippedMarks_NoneInThisRepository(t *testing.T) {
	files := 0
	err := filepath.WalkDir("../..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			if d != nil && p != "../.." && skipScanDirs[d.Name()] {
				return filepath.SkipDir
			}
			return err
		}
		if !matchesAny(DefaultTestPatterns, d.Name()) {
			return nil
		}
		files++
		b, err := os.ReadFile(p)
		if err != nil || !slices.Contains(skippedLines(p, string(b)), true) {
			return err
		}
		for _, m := range ParseTestMarks(p, string(b)) {
			if m.Skipped {
				t.Errorf("%s:%d: %s read as an always skipped test", m.File, m.Line, m.ID)
			}
		}
		return nil
	})
	if err != nil || files < 500 {
		t.Fatalf("scanned %d test files (%v), want the whole repository", files, err)
	}
}

// A skipped declaration under a condition is a conditional skip too.
// F-0833 crit. 4
func TestSkippedMarks_DeclaredInsideAnIfKeepTheProof(t *testing.T) {
	checkSkipped(t, "a.test.ts", []string{
		"if (ci) {", "  it.skip('a', () => {", "    " + mk("1"), "  })", "} else {", "  xit('b', () => {}) " + mk("2"), "}",
		"it.skip('c', () => {}) " + mk("3"),
	}, []int{3}, []int{1, 2})
	checkSkipped(t, "test_a.py", []string{
		"if X:", "    @pytest.mark.skip", "    def test_a(): pass  # F-9001 crit. 1",
		"else:", "    def test_b():", `        pytest.skip("x")`, "        # F-9001 crit. 2", "    y = 1",
		"@pytest.mark.skip", "def test_c(): pass  # F-9001 crit. 3",
	}, []int{3}, []int{1, 2})
}

// The signature stops at its own parenthesis: a later "):" is a condition.
// F-0833 crit. 4
func TestSkippedMarks_PythonConditionAfterTheSignature(t *testing.T) {
	for _, cond := range []string{
		`if sys.platform.startswith("win"):`, "except (ImportError, OSError):",
		"if not os.path.exists(P):", "with lock():", "for x in items():",
	} {
		for _, skip := range []string{`pytest.skip("x")`, `self.skipTest("x")`} {
			checkSkipped(t, "test_a.py", []string{
				"def test_a(self):", "    " + cond, "        " + skip, "    # F-9001 crit. 1",
			}, nil, []int{1})
		}
	}
}

// A comment or docstring ends at its first closer: what follows it is a statement.
// F-0833 crit. 4
func TestSkippedMarks_StatementBetweenTwoCommentsKeepsTheProof(t *testing.T) {
	checkSkipped(t, "a.test.ts", []string{
		"test('a', () => {", "  /* a */ doIt();", "  /* b */ test.skip()", "  " + mk("1"), "})",
	}, nil, []int{1})
	checkSkipped(t, "a_test.go", []string{
		"func TestA(t *testing.T) {", "\t/* a */ doIt()", "\t/* b */ t.Skip()", "\t" + mk("1"), "}",
	}, nil, []int{1})
	for _, q := range []string{`"""`, "'''"} {
		checkSkipped(t, "test_a.py", []string{
			"def test_a():", "    " + q + "doc" + q, "    do_it()", "    x = " + q + "y" + q,
			`    pytest.skip("x")`, "    # F-9001 crit. 1",
		}, nil, []int{1})
		checkSkipped(t, "test_a.py", []string{
			"def test_b():", "    " + q + "doc" + q, "    do_it()", "    " + q + "y" + q,
			`    pytest.skip("x")`, "    # F-9001 crit. 1",
		}, nil, []int{1})
	}
}

// The first-statement form is about a test: a group or a hook does not count.
// F-0833 crit. 3
func TestSkippedMarks_FirstStatementOfAGroupOrHookKeepsTheProof(t *testing.T) {
	for _, head := range []string{"test.describe('g', () => {", "test.describe.only('g', () => {", "test.beforeEach(async () => {"} {
		checkSkipped(t, "a.spec.ts", []string{head, "  test.skip();", "  " + mk("1"), "})"}, nil, []int{1})
	}
	checkSkipped(t, "a.spec.ts", []string{"test.only('a', () => {", "  test.skip();", "  " + mk("1"), "})"}, []int{1}, nil)
}
