//go:build !windows

package telemetry

import (
	"syscall"
	"time"
)

// cpuTime is the CPU this process used, its children not included.
func cpuTime() (time.Duration, bool) {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0, false
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano()), true
}
