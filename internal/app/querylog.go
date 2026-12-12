package app

import (
	"encoding/json"
	"path/filepath"
	"time"
)

// queryLogFile is an append-only ndjson at the cache root, like
// notedelivery.ndjson (F-0590): it stays on this machine, never in the backend.
const queryLogFile = "querylog.ndjson"

// QueryRecord is one search or ask as the log keeps it.
type QueryRecord struct {
	TS      time.Time `json:"ts"`
	Command string    `json:"cmd"`
	Channel string    `json:"channel"`
	Actor   string    `json:"actor"`
	Query   string    `json:"query"`
	Results int       `json:"results"`
	Top     []string  `json:"top,omitempty"`
}

// RecordQuery appends one line for a search or ask that answered: cmd is
// search or ask, channel cli, mcp or ui, actor agent or human, n the number of
// results and top their first ids (three kept). It swallows every error: the
// log never changes the answer nor the exit code.
// ponytail: the file grows without bound, like notedelivery.ndjson; rotate if it ever matters.
func RecordQuery(cacheDir string, now time.Time, cmd, channel, actor, text string, n int, top []string) {
	if len(top) > 3 {
		top = top[:3]
	}
	line, err := json.Marshal(QueryRecord{now.UTC(), cmd, channel, actor, text, n, top})
	if err != nil {
		return
	}
	appendNDJSON(filepath.Join(cacheDir, queryLogFile), append(line, '\n'))
}
