package app

import (
	"encoding/json"
	"path/filepath"
	"time"
)

// callLogFile is an append-only ndjson at the cache root, like
// querylog.ndjson (F-0591): it stays on this machine, never in the backend.
const callLogFile = "calllog.ndjson"

// The classes of a failed call (F-0591): each is decided by errors.Is or by
// cobra's own error, never by the message text.
const (
	CallUnknownCommand = "unknown-command"
	CallUnknownFlag    = "unknown-flag"
	CallBadArgs        = "bad-args"
	CallHumanGate      = "human-gate"
	CallGateDocument   = "gate-document"
	CallOther          = "other"
)

// CallRecord is one cerne command as the call log keeps it: the path cerne
// recognized (feature new), never an argument or flag value. Word and
// Suggestion are set only for an unknown command or flag.
type CallRecord struct {
	TS         time.Time `json:"ts"`
	Command    string    `json:"cmd"`
	Channel    string    `json:"channel"`
	Actor      string    `json:"actor"`
	OK         bool      `json:"ok"`
	Class      string    `json:"class,omitempty"`
	Flags      []string  `json:"flags,omitempty"`
	Word       string    `json:"word,omitempty"`
	Suggestion string    `json:"suggestion,omitempty"`
}

// RecordCall appends one line for a command that ended. It swallows every
// error: the log never changes the command's output nor its exit code.
// ponytail: the file grows without bound, like querylog.ndjson; rotate if it ever matters.
func RecordCall(cacheDir string, rec CallRecord) {
	rec.TS = rec.TS.UTC()
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	appendNDJSON(filepath.Join(cacheDir, callLogFile), append(line, '\n'))
}
