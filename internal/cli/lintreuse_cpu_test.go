//go:build unix

package cli

import (
	"syscall"
	"testing"
	"time"
)

// cpuTime is the CPU this process and the children it waited for have spent.
// CPU, not the wall clock: a loaded machine does not move it much.
func cpuTime(t *testing.T) time.Duration {
	t.Helper()
	var total time.Duration
	for _, who := range []int{syscall.RUSAGE_SELF, syscall.RUSAGE_CHILDREN} {
		var u syscall.Rusage
		if err := syscall.Getrusage(who, &u); err != nil {
			t.Fatal(err)
		}
		total += time.Duration(u.Utime.Nano() + u.Stime.Nano())
	}
	return total
}

// F-0777 crit. 1: the second run over an unchanged backend and copy returns the
// same output for at most a third of the CPU of the first. The fixture carries
// what a real project pays for on every call: many documents, a test file per
// delivered card, and a local edit, which push --dry-run lints over a staged tree.
func TestLintReuseSecondRunCostsAThird(t *testing.T) {
	projDir, _ := reusedProject(t, 600, 25)
	editSpec(t, projDir) // push --dry-run needs something to send
	measure := func(args []string) (string, time.Duration) {
		before := cpuTime(t)
		out := run(t, projDir, args...)
		return out, cpuTime(t) - before
	}
	for _, args := range [][]string{{"lint"}, {"next"}, {"push", "--dry-run"}} {
		forgetReuse()
		first, cold := measure(args)
		second, warm := measure(args)
		t.Logf("%v: first %v, second %v", args, cold, warm)
		if second != first {
			t.Errorf("%v: the outputs differ:\n%s\nfirst:\n%s", args, second, first)
		}
		if warm*3 > cold {
			t.Errorf("%v: second run spent %v of CPU, more than a third of the first (%v)", args, warm, cold)
		}
	}
}
