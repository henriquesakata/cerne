// Package funclen_test fails when a production function is over 60 lines, or
// when one that already is changes size and the list does not follow (N-0302).
package funclen_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// measure returns the size of every production function, keyed
// "<file> <receiver or -> <name>". A key that repeats (init) keeps the largest.
func measure(fsys fs.FS) (map[string]int, error) {
	sizes := map[string]int{}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			// The directories the go tool ignores.
			if p != "." && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		return measureFile(fsys, p, sizes)
	})
	return sizes, err
}

func measureFile(fsys fs.FS, file string, sizes map[string]int) error {
	src, err := fs.ReadFile(fsys, file)
	if err != nil {
		return err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	add := func(recv, name string, n ast.Node) {
		key := file + " " + recv + " " + name
		lines := fset.PositionFor(n.End()-1, false).Line - fset.PositionFor(n.Pos(), false).Line + 1
		sizes[key] = max(sizes[key], lines)
	}
	for _, decl := range f.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok {
			add(receiver(fn), fn.Name.Name, fn)
			continue
		}
		// A func literal kept in a package variable is a function too.
		for _, spec := range decl.(*ast.GenDecl).Specs {
			v, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, value := range v.Values {
				ast.Inspect(value, func(n ast.Node) bool {
					lit, ok := n.(*ast.FuncLit)
					if ok {
						add("-", v.Names[min(i, len(v.Names)-1)].Name, lit)
					}
					return !ok
				})
			}
		}
	}
	return nil
}

// receiver is the type name of the method, without "*" or type parameters.
func receiver(fn *ast.FuncDecl) string {
	if fn.Recv == nil {
		return "-"
	}
	t := fn.Recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
		case *ast.IndexExpr:
			t = x.X
		case *ast.IndexListExpr:
			t = x.X
		default:
			return types.ExprString(x)
		}
	}
}

const limit = 60

// check returns one sorted line per failure of the tree against the list.
func check(fsys fs.FS, allowed string) ([]string, error) {
	sizes, err := measure(fsys)
	if err != nil {
		return nil, err
	}
	listed, err := parseAllowed(allowed)
	if err != nil {
		return nil, err
	}
	var out []string
	for key, lines := range sizes {
		was, ok := listed[key]
		if lines <= limit || (ok && lines == was) {
			continue
		}
		file, fn := split(key)
		if ok && lines < was {
			// Slack in the list would let the function grow back in silence.
			out = append(out, fmt.Sprintf("internal/funclen/allowed.txt: %s %s has %d lines now; the list says %d (N-0302). "+
				"Lower its number to %d.", file, fn, lines, was, lines))
			continue
		}
		allows, deny := "", "add it to the list"
		if ok {
			allows, deny = fmt.Sprintf("the list allows %d and ", was), "raise the number in the list"
		}
		out = append(out, fmt.Sprintf("%s: %s has %d lines; %sthe limit is %d (N-0302). "+
			"Move the new logic to its own function; do not %s.", file, fn, lines, allows, limit, deny))
	}
	for key := range listed {
		if sizes[key] <= limit {
			file, fn := split(key)
			out = append(out, fmt.Sprintf("internal/funclen/allowed.txt: %s %s no longer exists or fits the limit of %d (N-0302). "+
				"Remove its line from the list.", file, fn, limit))
		}
	}
	slices.Sort(out)
	return out, nil
}

// split turns a key into the file and the name a message shows.
func split(key string) (file, fn string) {
	f := strings.Fields(key)
	if f[1] == "-" {
		return f[0], f[2]
	}
	return f[0], f[1] + "." + f[2]
}

func parseAllowed(text string) (map[string]int, error) {
	listed := map[string]int{}
	for i, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		bad := fmt.Errorf("internal/funclen/allowed.txt:%d: want \"<file> <receiver or -> <name> <lines>\", once per function: %q", i+1, line)
		if len(f) != 4 {
			return nil, bad
		}
		key := strings.Join(f[:3], " ")
		lines, err := strconv.Atoi(f[3])
		if _, dup := listed[key]; dup || err != nil {
			return nil, bad
		}
		listed[key] = lines
	}
	return listed, nil
}

// src is a function of the given number of lines.
func src(decl string, lines int) string {
	return decl + " {\n" + strings.Repeat("\t_ = 0\n", lines-2) + "}\n"
}

func tree(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, body := range files {
		fsys[name] = &fstest.MapFile{Data: []byte("package p\n\n" + body)}
	}
	return fsys
}

// F-0782 crit. 5
func TestMeasureCountsFromFuncToClosingBrace(t *testing.T) {
	got, err := measure(tree(map[string]string{
		"a/a.go": "// doc is not counted\nfunc commented() {\n\t// comment\n\n\t_ = 0\n}\n\n" +
			"func oneLine() {}\n\n" +
			src("func (s *Server[K, V]) handle()", 4) +
			src("func (l list) handle()", 3) +
			src("var literal = func()", 5) +
			"var table = map[string]func(){\n\t\"a\": " + strings.TrimSuffix(src("func()", 3), "\n") + ",\n}\n" +
			src("func init()", 7) + src("func init()", 6),
		"a/a_windows.go":       src("func onWindows()", 3),
		"a/a_test.go":          src("func TestBig(t *testing.T)", 200),
		"a/testdata/x.go":      src("func ignored()", 3),
		"_skip/x.go":           src("func ignored()", 3),
		".claude/w/a/x.go":     src("func ignored()", 3),
		"ui/node_modules/x.go": src("func ignored()", 3),
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"a/a.go - commented":         5,
		"a/a.go - oneLine":           1,
		"a/a.go Server handle":       4,
		"a/a.go list handle":         3,
		"a/a.go - literal":           5,
		"a/a.go - table":             3,
		"a/a.go - init":              7,
		"a/a_windows.go - onWindows": 3,
	}
	if !maps.Equal(got, want) {
		t.Errorf("sizes:\n got  %v\n want %v", got, want)
	}
}

const (
	newMsg = "a/a.go: fresh has 61 lines; the limit is 60 (N-0302). " +
		"Move the new logic to its own function; do not add it to the list."
	grewMsg = "a/a.go: T.run has 71 lines; the list allows 70 and the limit is 60 (N-0302). " +
		"Move the new logic to its own function; do not raise the number in the list."
)

func staleMsg(fn string) string {
	return "internal/funclen/allowed.txt: a/a.go " + fn + " no longer exists or fits the limit of 60 (N-0302). " +
		"Remove its line from the list."
}

const shrankMsg = "internal/funclen/allowed.txt: a/a.go T.run has 69 lines now; the list says 70 (N-0302). " +
	"Lower its number to 69."

func assertCheck(t *testing.T, code, allowed string, want ...string) {
	t.Helper()
	got, err := check(tree(map[string]string{"a/a.go": code}), allowed)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("failures:\n got  %q\n want %q", got, want)
	}
}

// F-0782 crit. 1
func TestNewFunctionOverTheLimit(t *testing.T) {
	assertCheck(t, src("func fresh()", 60), "")
	assertCheck(t, src("func fresh()", 61), "", newMsg)
}

// F-0782 crit. 2
func TestListedFunctionThatChangedSize(t *testing.T) {
	const allowed = "# a comment\n\na/a.go T run 70\n"
	assertCheck(t, src("func (t *T) run()", 69), allowed, shrankMsg)
	assertCheck(t, src("func (t *T) run()", 70), allowed)
	assertCheck(t, src("func (t *T) run()", 71), allowed, grewMsg)
	// The same name on another receiver is another function.
	assertCheck(t, src("func (u U) run()", 61)+src("func (t *T) run()", 70), allowed,
		strings.Replace(newMsg, "fresh", "U.run", 1))
}

// F-0782 crit. 3
func TestListedLineThatIsNoLongerNeeded(t *testing.T) {
	assertCheck(t, "", "a/a.go - gone 70\n", staleMsg("gone"))
	assertCheck(t, src("func (t T) run()", 60), "a/a.go T run 70\n", staleMsg("T.run"))
}

func TestUnreadableListLine(t *testing.T) {
	for _, allowed := range []string{"a/a.go run 70\n", "a/a.go - run many\n", "a/a.go - run 70\na/a.go - run 90\n"} {
		if _, err := check(tree(map[string]string{"a/a.go": src("func run()", 70)}), allowed); err == nil {
			t.Errorf("check accepted the list %q", allowed)
		}
	}
}

// TestMain checks the repository itself, after the tests, so that no -run or
// -skip (in GOFLAGS or 'go env -w', which leave no trace in a diff) turns the
// check off.
//
// F-0782 crit. 4, 7
// cerne:enforces N-0302
func TestMain(m *testing.M) {
	code := m.Run()
	failures, err := checkRepository(os.DirFS("../.."))
	if err != nil {
		failures = append(failures, err.Error())
	}
	for _, f := range failures {
		fmt.Println(f)
		code = 1
	}
	os.Exit(code)
}

func checkRepository(fsys fs.FS) ([]string, error) {
	// A wrong root or an empty walk would pass in silence.
	if _, err := fs.Stat(fsys, "cmd/cerne/main.go"); err != nil {
		return nil, fmt.Errorf("wrong repository root: %w", err)
	}
	allowed, err := fs.ReadFile(fsys, "internal/funclen/allowed.txt")
	if err != nil {
		return nil, err
	}
	return check(fsys, string(allowed))
}

func TestRepositoryCheckRefusesAWrongRoot(t *testing.T) {
	if _, err := checkRepository(fstest.MapFS{}); err == nil {
		t.Error("an empty tree passed")
	}
}

// TestMain runs outside what go's test cache watches. Reading the repository
// inside a test too is what makes a change in any file run the check again.
func TestRepositoryIsReadForTheCache(t *testing.T) {
	if _, err := checkRepository(os.DirFS("../..")); err != nil {
		t.Fatal(err)
	}
}
