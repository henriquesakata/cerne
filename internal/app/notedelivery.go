package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// The delivery channels: the four ways an active note reaches an agent (F-0572).
const (
	DeliveryEdit     = "edit"
	DeliveryBash     = "bash"
	DeliveryReminder = "prompt"
	DeliveryContext  = "context"
)

// deliveryFile is an append-only ndjson at the cache root, like costbind.ndjson.
const deliveryFile = "notedelivery.ndjson"

type noteDelivery struct {
	TS      time.Time `json:"ts"`
	Note    string    `json:"note"`
	Channel string    `json:"channel"`
	Target  string    `json:"target,omitempty"`
	Session string    `json:"session,omitempty"`
}

// DeliveryStat is what the log says of one note: how many times it reached an
// agent and when it last did.
type DeliveryStat struct {
	Count int       `json:"deliveries"`
	Last  time.Time `json:"last_delivery"`
}

// RecordNoteDeliveries appends one line per delivered note, in one write. It
// swallows every error: the log never blocks a delivery (N-0021, F-0572).
// ponytail: the file grows without bound; rotate if it ever matters.
func RecordNoteDeliveries(cacheDir string, now time.Time, channel, target, sess string, ids []string) {
	var buf bytes.Buffer
	for _, id := range ids {
		line, err := json.Marshal(noteDelivery{now.UTC(), id, channel, target, sess})
		if err != nil {
			return
		}
		buf.Write(append(line, '\n'))
	}
	if buf.Len() == 0 {
		return
	}
	f, err := os.OpenFile(filepath.Join(cacheDir, deliveryFile), os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return
	}
	_ = f.Chmod(0o600) // closes a file an older build created 0644
	out := buf.Bytes()
	// A torn last line must not swallow this write. The race with another
	// writer between the read and the write costs at worst a blank line.
	if fi, err := f.Stat(); err == nil && fi.Size() > 0 {
		var last [1]byte
		if _, err := f.ReadAt(last[:], fi.Size()-1); err == nil && last[0] != '\n' {
			out = append([]byte{'\n'}, out...)
		}
	}
	_, _ = f.Write(out)
	_ = f.Close()
}

// NoteDeliveriesSince is when the log starts on this machine: the time of the
// first valid line, or the zero time for a missing, empty or unreadable log.
func NoteDeliveriesSince(cacheDir string) time.Time {
	raw, err := os.ReadFile(filepath.Join(cacheDir, deliveryFile))
	if err != nil {
		return time.Time{}
	}
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var d noteDelivery
		if json.Unmarshal(l, &d) == nil && d.Note != "" {
			return d.TS
		}
	}
	return time.Time{}
}

// NoteDeliveries aggregates the log by note id; a torn line is skipped and a
// missing or unreadable log reads as empty. A superseded note keeps its own
// entry: nothing is folded into the successor.
func NoteDeliveries(cacheDir string) map[string]DeliveryStat {
	out := map[string]DeliveryStat{}
	raw, err := os.ReadFile(filepath.Join(cacheDir, deliveryFile))
	if err != nil {
		return out
	}
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var d noteDelivery
		if json.Unmarshal(l, &d) != nil || d.Note == "" {
			continue
		}
		s := out[d.Note]
		s.Count++
		if d.TS.After(s.Last) {
			s.Last = d.TS
		}
		out[d.Note] = s
	}
	return out
}
