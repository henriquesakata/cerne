package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/index"
)

// seedContextFiles is seedContextScale with what the files block (F-0672)
// reads: every delivered result cites five files under "O que mudou", the
// files exist in the project tree, and the index holds the table.
func seedContextFiles(tb testing.TB, n int) string {
	tb.Helper()
	repo := seedContextScale(tb, n)
	results, err := filepath.Glob(filepath.Join(repo, "content", "features", "F-*", "result.md"))
	if err != nil || len(results) == 0 {
		tb.Fatalf("no result to cite files in: %v", err)
	}
	for i, r := range results {
		changed := ""
		for k := 0; k < 5; k++ {
			changed += fmt.Sprintf("- `internal/pkg%d/file%d.go`\n", (i+k)%30, k)
		}
		if err := os.WriteFile(r, []byte("# Result\n\n## O que mudou\n\n"+changed), 0o644); err != nil {
			tb.Fatal(err)
		}
	}
	for p := 0; p < 30; p++ {
		dir := filepath.Join(contextTree(repo), "internal", fmt.Sprintf("pkg%d", p))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			tb.Fatal(err)
		}
		for k := 0; k < 5; k++ {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file%d.go", k)), []byte("package p\n"), 0o644); err != nil {
				tb.Fatal(err)
			}
		}
	}
	if err := index.Rebuild(repo, filepath.Join(filepath.Dir(repo), "index.db"), time.Time{}); err != nil {
		tb.Fatal(err)
	}
	return repo
}

// BenchmarkTaskContextFiles1000 times the package with the files block on and
// off over the same backend, table and tree: the cost of the block alone. Run
// each mode in its own process, alternating them, never /on against /off in one
// run: the first sub-benchmark absorbs the garbage of the seed and the index
// rebuild, which skews the pair (an in-process on/off read 1.74, one process
// per mode 1.03):
//
//	go test ./internal/app/ -run XXX -bench 'TaskContextFiles1000/off$' -count=1
//	go test ./internal/app/ -run XXX -bench 'TaskContextFiles1000/on$' -count=1
//
// F-0672 crit. 8 is proven by comparing, interleaved and with a quiet machine
// (1-minute load under 4), the unchanged benchmarks of context_bench_test.go on
// main and on the branch: in each checkout,
//
//	go test ./internal/app/ -run XXX -bench 'TaskContext(1000)(NoContent)?$' -count=10
//
// and, for the block itself, this benchmark's /on against its /off.
func BenchmarkTaskContextFiles1000(b *testing.B) {
	repo := seedContextFiles(b, 1000)
	runtime.GC() // the seed and the rebuild leave garbage the first sub-benchmark would pay for
	for _, mode := range []struct{ name, root string }{{"on", contextTree(repo)}, {"off", ""}} {
		b.Run(mode.name, func(b *testing.B) {
			for b.Loop() {
				p, err := taskContext(repo, mode.root, "F-0001", DefaultContextBudget, true)
				if err != nil || len(p.Items) == 0 {
					b.Fatalf("package: %v, %d items", err, len(p.Items))
				}
				if got := len(p.Files); (mode.root != "") != (got > 0) {
					b.Fatalf("%s: %d files", mode.name, got)
				}
			}
		})
	}
}
