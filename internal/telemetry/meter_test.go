package telemetry

import (
	"testing"
	"time"
)

func fakeClock(t *testing.T) (advance func(ms int)) {
	t.Helper()
	at := time.Unix(1000, 0)
	old := meterNow
	meterNow = func() time.Time { return at }
	t.Cleanup(func() { meterNow = old })
	return func(ms int) { at = at.Add(time.Duration(ms) * time.Millisecond) }
}

// F-0805 crit. 2: the time in another program is the union of the intervals,
// with its git and network parts; the lock and the index are apart.
func TestMeterUnionOfIntervals(t *testing.T) {
	advance := fakeClock(t)
	m := StartMeter()
	g1 := Git()
	advance(10)
	n := Network() // runs beside git
	advance(10)
	g1()
	advance(5)
	n()
	advance(100) // own time
	lock := LockWait()
	advance(7)
	lock()
	idx := IndexWork(false)
	advance(3)
	idx()
	whole := IndexWork(true)
	advance(4)
	whole()
	r := m.Stop()
	if r.WaitMs != 25 || r.GitMs != 20 || r.NetMs != 15 || r.Trips != 1 || r.LockMs != 7 {
		t.Errorf("wait %d git %d net %d trips %d lock %d, want 25 20 15 1 7", r.WaitMs, r.GitMs, r.NetMs, r.Trips, r.LockMs)
	}
	if r.Index == nil || r.Index.Ms != 7 || r.Index.Whole != 1 {
		t.Errorf("index %+v, want 7 ms and 1 whole build", r.Index)
	}
	if r.NoEffect != nil || r.Phases != nil {
		t.Errorf("unmeasured fields present: %+v", r)
	}
}

// F-0805 crit. 2: no index work leaves the index absent; an effect anywhere in
// the command is an effect; only this meter's operations give phases, and only
// names of the fixed vocabulary.
func TestMeterPhasesAndEffect(t *testing.T) {
	old := StartOp("backend")
	old.Phase("merge")()
	old.End("ok")
	m := StartMeter()
	op := StartOp("backend")
	op.Phase("fetch")()
	op.Phase("fetch")()
	op.Phase("pin-push=ok")()
	op.Phase("F-0001 secret")()
	op.End("ok")
	NoEffect(true)
	NoEffect(false)
	NoEffect(true)
	r := m.Stop()
	if len(r.Phases) != 2 {
		t.Errorf("phases = %v, want fetch and pin-push", r.Phases)
	}
	for _, name := range []string{"fetch", "pin-push"} {
		if _, ok := r.Phases[name]; !ok {
			t.Errorf("phases = %v, lack %s", r.Phases, name)
		}
	}
	if r.Index != nil {
		t.Errorf("index %+v without index work", r.Index)
	}
	if r.NoEffect == nil || *r.NoEffect {
		t.Errorf("no effect = %v, want measured false", r.NoEffect)
	}
	Git()() // after Stop: nothing to record on, no panic
}

// F-0805 crit. 4: a hook's line is written before the process ends: Read says
// what the meter has so far and leaves it running.
func TestMeterRead(t *testing.T) {
	if Read() != nil {
		t.Error("read something with no meter")
	}
	advance := fakeClock(t)
	m := StartMeter()
	g := Git()
	advance(10)
	g()
	if r := Read(); r == nil || r.GitMs != 10 {
		t.Errorf("read = %+v, want 10 ms of git", r)
	}
	g = Git()
	advance(5)
	g()
	if r := m.Stop(); r.GitMs != 15 {
		t.Errorf("git = %d after Read, want 15", r.GitMs)
	}
}
