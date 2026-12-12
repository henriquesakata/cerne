package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// readLogFile is an append-only ndjson at the cache root, like
// querylog.ndjson (F-0602): it stays on this machine, never in the backend.
const readLogFile = "readlog.ndjson"

// readRecord is one entity opened by show or context, as the log keeps it.
type readRecord struct {
	TS      time.Time `json:"ts"`
	ID      string    `json:"id"`
	Channel string    `json:"channel"`
	Actor   string    `json:"actor"`
	Session string    `json:"session,omitempty"`
}

// RecordRead appends one line for an entity show or context opened: channel
// cli or mcp, actor agent or human, session "" for none. It swallows every
// error: the log never changes the output nor the exit code.
// ponytail: the file grows without bound, like querylog.ndjson; rotate if it ever matters.
func RecordRead(cacheDir string, now time.Time, id, channel, actor, session string) {
	line, err := json.Marshal(readRecord{now.UTC(), id, channel, actor, session})
	if err != nil {
		return
	}
	appendNDJSON(filepath.Join(cacheDir, readLogFile), append(line, '\n'))
}

// readReads is every valid line of the log, in file order; a torn line is
// skipped and a missing or unreadable log reads as empty.
func readReads(cacheDir string) []readRecord {
	raw, err := os.ReadFile(filepath.Join(cacheDir, readLogFile))
	if err != nil {
		return nil
	}
	var out []readRecord
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var r readRecord
		if json.Unmarshal(l, &r) == nil && r.ID != "" {
			out = append(out, r)
		}
	}
	return out
}
