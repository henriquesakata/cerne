package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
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
	// ByChannel is the count split by delivery channel (F-0577).
	ByChannel map[string]int `json:"by_channel,omitempty"`
}

// RecentDelivery is one delivery of a note as the owner reads it (F-0577).
type RecentDelivery struct {
	TS      time.Time `json:"ts"`
	Channel string    `json:"channel"`
	Target  string    `json:"target"`
}

// recentDeliveries is how many deliveries a note shows.
const recentDeliveries = 5

// RecentNoteDeliveries is the newest deliveries of one note, newest first. A
// bash delivery never shows the recorded command line (it may carry a token):
// its target is the longest of the note's own bash: triggers that matches the
// line, without the prefix, or empty. Other channels show the recorded target.
func RecentNoteDeliveries(cacheDir, id string, triggers []string) []RecentDelivery {
	raw, err := os.ReadFile(filepath.Join(cacheDir, deliveryFile))
	if err != nil {
		return nil
	}
	var all []noteDelivery
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var d noteDelivery
		if json.Unmarshal(l, &d) == nil && d.Note == id {
			all = append(all, d)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].TS.After(all[j].TS) })
	if len(all) > recentDeliveries {
		all = all[:recentDeliveries]
	}
	var out []RecentDelivery
	for _, d := range all {
		target := d.Target
		switch d.Channel {
		case DeliveryBash:
			target = commandTarget(triggers, d.Target)
		case DeliveryReminder:
			target = ""
		}
		out = append(out, RecentDelivery{d.TS, d.Channel, target})
	}
	return out
}

// commandTarget is the longest bash: trigger matching line, prefix dropped.
func commandTarget(triggers []string, line string) string {
	best, bestN := "", 0
	for _, t := range triggers {
		if n := domain.CommandTriggerWords(t, line); n > bestN {
			best, bestN = strings.TrimPrefix(t, "bash:"), n
		}
	}
	return best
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
	appendNDJSON(filepath.Join(cacheDir, deliveryFile), buf.Bytes())
}

// appendNDJSON appends whole lines to a private log at path. Callers drop the
// error: a log never blocks what it records (N-0021); the tool log reads it to
// keep its cursor (F-0684).
func appendNDJSON(path string, out []byte) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_ = f.Chmod(0o600) // closes a file an older build created 0644
	// A torn last line must not swallow this write. The race with another
	// writer between the read and the write costs at worst a blank line.
	if fi, err := f.Stat(); err == nil && fi.Size() > 0 {
		var last [1]byte
		if _, err := f.ReadAt(last[:], fi.Size()-1); err == nil && last[0] != '\n' {
			out = append([]byte{'\n'}, out...)
		}
	}
	_, werr := f.Write(out)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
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
		if s.ByChannel == nil {
			s.ByChannel = map[string]int{}
		}
		s.ByChannel[d.Channel]++
		if d.TS.After(s.Last) {
			s.Last = d.TS
		}
		out[d.Note] = s
	}
	return out
}
