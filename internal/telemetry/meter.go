package telemetry

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Measures is what one command's meter read (F-0805): where its wait was. A
// number is a measured one, zero included; what was not measured is absent.
// Phases names come from a fixed vocabulary: no id, argument or text.
type Measures struct {
	CPUMs *int64 `json:"cpu_ms,omitempty"` // this process only, not its children
	// WaitMs is the time with at least one other program running; GitMs and
	// NetMs are its git and network parts.
	WaitMs   int64            `json:"wait_ms"`
	GitMs    int64            `json:"git_ms"`
	NetMs    int64            `json:"net_ms"`
	Trips    int              `json:"net_trips"`
	LockMs   int64            `json:"lock_ms"` // waiting for the backend lock: cerne's own time
	Index    *IndexMeasure    `json:"index,omitempty"`
	Phases   map[string]int64 `json:"phases,omitempty"`
	NoEffect *bool            `json:"no_effect,omitempty"`
}

// IndexMeasure is the search index work of a command: its time and how many
// times it was built whole (0: only updated).
type IndexMeasure struct {
	Ms    int64 `json:"ms"`
	Whole int   `json:"whole"`
}

// phaseNames are the Op phases a measure keeps; anything else is dropped. A
// name is cut at "=", which carries an outcome (pin-push=ok).
var phaseNames = []string{"commit", "compile", "fetch", "fetch_confirm", "fetch_skip", "index", "lint", "lint_cache",
	"lint_stale", "lock_wait", "materialize", "merge", "mutate", "pin-push", "push", "reset", "snapshot"}

var meterNow = time.Now

// span is the union of the intervals of one kind: its time runs while at least
// one is open, so it takes no memory per interval.
type span struct {
	open  int
	since time.Time
	total time.Duration
}

func (s *span) begin(at time.Time) {
	if s.open == 0 {
		s.since = at
	}
	s.open++
}

func (s *span) end(at time.Time) {
	if s.open--; s.open == 0 {
		s.total += at.Sub(s.since)
	}
}

// Meter collects the waits of the command running in this process. With none
// started, every recording func is a no-op.
type Meter struct {
	start time.Time
	cpu   time.Duration
	cpuOK bool

	mu                          sync.Mutex
	wait, git, net, lock, index span
	trips, whole                int
	indexed                     bool
	noEffect                    *bool
}

var meter atomic.Pointer[Meter]

// StartMeter makes a new meter the one the recording funcs report to.
func StartMeter() *Meter {
	m := &Meter{start: time.Now()}
	m.cpu, m.cpuOK = cpuTime()
	meter.Store(m)
	return m
}

// Stop detaches m and returns what it read, with the phases of the operations
// (F-0149) started since it did.
func (m *Meter) Stop() Measures {
	meter.CompareAndSwap(m, nil)
	return m.read()
}

// Read is what the running command's meter has read so far, the meter left
// running; nil with none.
func Read() *Measures {
	m := meter.Load()
	if m == nil {
		return nil
	}
	r := m.read()
	return &r
}

func (m *Meter) read() Measures {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := Measures{WaitMs: m.wait.total.Milliseconds(), GitMs: m.git.total.Milliseconds(), NetMs: m.net.total.Milliseconds(),
		Trips: m.trips, LockMs: m.lock.total.Milliseconds(), NoEffect: m.noEffect, Phases: phasesSince(m.start)}
	if m.indexed {
		r.Index = &IndexMeasure{Ms: m.index.total.Milliseconds(), Whole: m.whole}
	}
	if now, ok := cpuTime(); ok && m.cpuOK {
		ms := (now - m.cpu).Milliseconds()
		r.CPUMs = &ms
	}
	return r
}

// phasesSince sums by name the phases of the operations started since t; nil
// with none. The ring is shared (the ui's requests land there too), so older
// records are left out.
func phasesSince(t time.Time) map[string]int64 {
	sum := map[string]time.Duration{}
	for _, rec := range Snapshot() {
		if rec.Start.Before(t) {
			continue
		}
		for _, p := range rec.Phases {
			if name, _, _ := strings.Cut(p.Name, "="); slices.Contains(phaseNames, name) {
				sum[name] += p.Dur
			}
		}
	}
	if len(sum) == 0 {
		return nil
	}
	out := make(map[string]int64, len(sum))
	for name, d := range sum {
		out[name] = d.Milliseconds()
	}
	return out
}

// record opens an interval on the spans pick names and returns what closes it.
func record(pick func(m *Meter) []*span) func() {
	m := meter.Load()
	if m == nil {
		return func() {}
	}
	spans := pick(m)
	m.mu.Lock()
	defer m.mu.Unlock()
	at := meterNow()
	for _, s := range spans {
		s.begin(at)
	}
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		at := meterNow()
		for _, s := range spans {
			s.end(at)
		}
	}
}

// Git marks a git process running until the returned func is called. A network
// one is Network's, never both.
func Git() func() {
	return record(func(m *Meter) []*span { return []*span{&m.wait, &m.git} })
}

// Network marks one network trip (fetch, push, ls-remote, forge, LLM) until the
// returned func is called.
func Network() func() {
	return record(func(m *Meter) []*span {
		m.mu.Lock()
		m.trips++
		m.mu.Unlock()
		return []*span{&m.wait, &m.net}
	})
}

// LockWait marks the wait for the backend lock.
func LockWait() func() {
	return record(func(m *Meter) []*span { return []*span{&m.lock} })
}

// IndexWork marks work on the search index; whole for a whole build.
func IndexWork(whole bool) func() {
	return record(func(m *Meter) []*span {
		m.mu.Lock()
		m.indexed = true
		if whole {
			m.whole++
		}
		m.mu.Unlock()
		return []*span{&m.index}
	})
}

// NoEffect says whether a step of the command changed nothing; one step that
// did makes the command one with effect.
func NoEffect(v bool) {
	m := meter.Load()
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.noEffect != nil {
		v = v && *m.noEffect
	}
	m.noEffect = &v
}
