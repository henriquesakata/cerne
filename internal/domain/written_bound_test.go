package domain

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// allocated is the bytes f asks for: what tells a linear reader from a
// quadratic one on any machine.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// Four times the input asks for about four times the memory, not sixteen.
//
// F-0823 crit. 10
func TestWrittenPathsIsLinear(t *testing.T) {
	for name, input := range map[string]func(n int) string{
		"cd chain":  func(n int) string { return strings.Repeat("cd x; ", n) + "echo > f" },
		"subshells": func(n int) string { return strings.Repeat("( ", n) + "echo > f" },
		"cd and subshells": func(n int) string {
			return strings.Repeat("cd x; ( ", n) + "echo > f"
		},
		// No spaces: every level is (( … )), which undoes its redirections.
		"nested arithmetic": func(n int) string {
			return strings.Repeat("((", n) + strings.Repeat("a;", n) + strings.Repeat("))", n)
		},
	} {
		read := func(n int) uint64 {
			command := input(n)
			return allocated(func() { WrittenPaths(context.Background(), command, "/p", "/home/u", writtenTree) })
		}
		if small, big := read(2000), read(8000); big > 8*small {
			t.Errorf("%s: %d bytes for 2000, %d for 8000", name, small, big)
		}
	}
}

// Past maxWritten candidates the reader gives up: no path at all.
//
// F-0823 crit. 10
func TestWrittenPathsGivesUp(t *testing.T) {
	files := func(n int) []string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("/p/f%d.txt", i))
		}
		return out
	}
	for n, gives := range map[int]bool{maxWritten: true, maxWritten + 1: false} {
		for command, want := range map[string]int{
			"echo | tee " + strings.Join(files(n), " "): n,
			// 'w' is no path: it does not count.
			"python3 -c 'open(\"/p/f0.txt\",\"w\"); x = [\"" + strings.Join(files(n), "\", \"") + "\"]'": n,
		} {
			if !gives {
				want = 0
			}
			if got := WrittenPaths(context.Background(), command, "/p", "/home/u", writtenTree); len(got) != want {
				t.Errorf("%.20s… naming %d: %d paths, want %d", command, n, len(got), want)
			}
		}
	}
	if got := WrittenPaths(context.Background(), strings.Repeat("echo > f; ", 10*maxWritten), "/p", "", writtenTree); !slices.Equal(got, []string{"/p/f"}) {
		t.Errorf("the same file over and over: %q", got)
	}
}

// expiring is a context whose deadline passes after allowed looks at it, so a
// test needs no clock.
type expiring struct {
	context.Context
	allowed, asked int
}

func (e *expiring) Err() error {
	if e.asked++; e.asked > e.allowed {
		return context.DeadlineExceeded
	}
	return nil
}

// A deadline that passes partway stops the reading there: no path, and the disk
// is not asked about the rest.
//
// F-0823 crit. 10
func TestWrittenPathsStopsAtTheDeadline(t *testing.T) {
	var quoted []string
	for i := range 400 {
		quoted = append(quoted, fmt.Sprintf("'data/f%d.txt'", i))
	}
	for name, command := range map[string]string{
		"script":   "python3 - <<EOF\nopen('a','w'); x = [" + strings.Join(quoted, ", ") + "]\nEOF",
		"commands": strings.Repeat("echo > data/f.txt; echo > data/g.txt; ", 200),
		"operands": "echo | tee " + strings.ReplaceAll(strings.Join(quoted, " "), "'", ""),
	} {
		stats := 0
		ctx := &expiring{Context: context.Background(), allowed: 20}
		got := WrittenPaths(ctx, command, "/p", "/home/u", func(string) (bool, bool) { stats++; return false, false })
		if got != nil || stats > 20 {
			t.Errorf("%s: %d paths after %d looks at the disk", name, len(got), stats)
		}
		if ctx.asked > 450 {
			t.Errorf("%s: went on for %d checks past the deadline", name, ctx.asked-20)
		}
	}
}

// Nested (( … )) undo each redirection once, not once per level.
//
// F-0823 crit. 10
func TestArithmeticUndoesOnce(t *testing.T) {
	const n = 2000
	for _, command := range []string{
		strings.Repeat("((", n) + strings.Repeat("a;", n) + strings.Repeat("))", n),
		strings.Repeat("((", n) + strings.Repeat("a>b;", n) + strings.Repeat("))", n),
		strings.Repeat("((a>b;", n) + strings.Repeat("c>d))", n),
	} {
		var l lexer
		l.run(command, 0, 0)
		if l.undone > len(l.cmds) {
			t.Errorf("%.12s…: %d visits for %d commands", command, l.undone, len(l.cmds))
		}
		for _, c := range l.cmds {
			if len(c.outs) > 0 {
				t.Errorf("%.12s…: %v writes %v inside arithmetic", command, c.words, c.outs)
				break
			}
		}
	}
}

// A quoted word that is no file is not a path the script names: it does not
// count toward maxWritten, and the disk is asked about it once.
//
// F-0823 crit. 2, 10
func TestWrittenPathsBareWordsDoNotCount(t *testing.T) {
	var words []string
	for i := range 2 * maxWritten {
		words = append(words, fmt.Sprintf("'name%d'", i))
	}
	list := strings.Join(words, ", ")
	command := "python3 - <<EOF\nxs = [" + list + "]\nys = [" + list + "]\nopen('src/a.go','w')\nEOF"
	stats := map[string]int{}
	got := WrittenPaths(context.Background(), command, "/p", "/home/u", func(p string) (bool, bool) { stats[p]++; return false, false })
	if !slices.Equal(got, []string{"/p/src/a.go"}) {
		t.Errorf("%d words that are no file: %q", len(words), got)
	}
	for p, n := range stats {
		if n > 1 {
			t.Fatalf("%s asked %d times", p, n)
		}
	}
}
