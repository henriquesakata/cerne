package domain

import (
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
	} {
		read := func(n int) uint64 {
			command := input(n)
			return allocated(func() { WrittenPaths(command, "/p", "/home/u", writtenTree) })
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
			// 'w' is a candidate too, and no path.
			"python3 -c 'open(\"/p/f0.txt\",\"w\"); x = [\"" + strings.Join(files(n-1), "\", \"") + "\"]'": n - 1,
		} {
			if !gives {
				want = 0
			}
			if got := WrittenPaths(command, "/p", "/home/u", writtenTree); len(got) != want {
				t.Errorf("%.20s… naming %d: %d paths, want %d", command, n, len(got), want)
			}
		}
	}
	if got := WrittenPaths(strings.Repeat("echo > f; ", 10*maxWritten), "/p", "", writtenTree); !slices.Equal(got, []string{"/p/f"}) {
		t.Errorf("the same file over and over: %q", got)
	}
}
