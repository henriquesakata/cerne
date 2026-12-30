package app

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/henriquesakata/cerne/internal/stats"
)

// queueLogFile is an append-only ndjson at the cache root, beside the call log:
// one line for each request that left the queue's head for good, written or set
// aside. Numbers and fixed names only (F-0806).
const queueLogFile = "queuelog.ndjson"

type queueOutcome struct {
	TS     time.Time `json:"ts"`
	Kind   string    `json:"kind"`
	WaitMs int64     `json:"wait_ms"`
	Tries  int       `json:"tries"`
	Aside  bool      `json:"set_aside,omitempty"`
}

// logOutcome records what became of r at now. Best effort, as the call log.
func logOutcome(repoDir string, r queued, now time.Time) {
	line, err := json.Marshal(queueOutcome{TS: now.UTC(), Kind: r.Kind, WaitMs: max(now.Sub(r.At).Milliseconds(), 0),
		Tries: r.Tries + 1, Aside: r.Aside != ""})
	if err != nil {
		return
	}
	appendNDJSON(filepath.Join(filepath.Dir(repoDir), queueLogFile), append(line, '\n'))
}

// QueueTimes is what the write queue did over a period (F-0806): the requests
// written and how long they waited, those tried more than once and those the
// backend refused.
type QueueTimes struct {
	Written  int   `json:"written"`
	Median   int64 `json:"median_wait_ms"`
	P90      int64 `json:"p90_wait_ms"`
	Retried  int   `json:"retried"`
	SetAside int   `json:"set_aside"`
}

// queueTimes reads the queue's log from since on; nil with nothing in it.
func queueTimes(cacheDir string, since time.Time) *QueueTimes {
	raw, _ := os.ReadFile(filepath.Join(cacheDir, queueLogFile))
	var q QueueTimes
	var waits []float64
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var o queueOutcome
		if json.Unmarshal(l, &o) != nil || o.TS.IsZero() || o.TS.Before(since) {
			continue
		}
		if o.Tries > 1 {
			q.Retried++
		}
		if o.Aside {
			q.SetAside++
			continue
		}
		q.Written++
		waits = append(waits, float64(o.WaitMs))
	}
	if q.Written+q.SetAside == 0 {
		return nil
	}
	if len(waits) > 0 {
		q.Median, q.P90 = medianMs(waits), int64(math.Round(stats.Quantile(waits, 0.9)))
	}
	return &q
}
