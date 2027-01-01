package app

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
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
	// DeliveryUse is not a delivery: the session read the note (F-0692).
	DeliveryUse = "use"
)

// deliveryFile is an append-only ndjson at the cache root, like costbind.ndjson.
const deliveryFile = "notedelivery.ndjson"

// NoteRow is the row of the table that delivered a note and, for row 9, its
// score (F-0819).
type NoteRow struct {
	Line  int     `json:"line,omitempty"`
	Score float64 `json:"score,omitempty"`
}

// written is the row as a log keeps it, the score to two places. Scores are
// compared before this, never after.
func (r NoteRow) written() NoteRow {
	r.Score = math.Round(r.Score*100) / 100
	return r
}

type noteDelivery struct {
	TS      time.Time `json:"ts"`
	Note    string    `json:"note"`
	Channel string    `json:"channel"`
	Target  string    `json:"target,omitempty"`
	Session string    `json:"session,omitempty"`
	// Agent is the subagent a hook showed the note to (F-0823); empty on the
	// main thread, on the other channels and on old lines.
	Agent string `json:"agent,omitempty"`
	// Context is why the note reached the agent: link, path:<file>,
	// component:<name>, prompt[:<component>] (F-0700). Old lines have none.
	Context string `json:"context,omitempty"`
	// Pack marks a line of the task package (cerne context): it says why the
	// note was listed, and is no measure of use (F-0717).
	Pack bool `json:"pack,omitempty"`
	// NoteRow is empty for a hook delivery and on old lines.
	NoteRow
}

// DeliveryStat is what the log says of one note: how many times it reached an
// agent and when it last did.
type DeliveryStat struct {
	Count int       `json:"deliveries"`
	Last  time.Time `json:"last_delivery"`
	// ByChannel is the count split by delivery channel (F-0577).
	ByChannel map[string]int `json:"by_channel,omitempty"`
	// Used counts the deliveries the session read afterwards, UsedByChannel
	// splits it by the channel of the delivery, and Spontaneous counts the
	// reads that follow no delivery of the same session (F-0692).
	Used          int            `json:"used,omitempty"`
	UsedByChannel map[string]int `json:"used_by_channel,omitempty"`
	Spontaneous   int            `json:"spontaneous_reads,omitempty"`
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
		if json.Unmarshal(l, &d) == nil && d.Note == id && d.Channel != DeliveryUse {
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
	RecordContextDeliveries(cacheDir, now, channel, target, sess, ids, nil)
}

// RecordContextDeliveries is RecordNoteDeliveries with the context of each id
// (F-0700); an id missing from contexts is recorded without one.
func RecordContextDeliveries(cacheDir string, now time.Time, channel, target, sess string, ids []string, contexts map[string]string) {
	recordDeliveries(cacheDir, now, channel, target, sess, ids, contexts, nil, false)
}

// RecordRowDeliveries is RecordContextDeliveries with the table row of each
// id, and pack for the task package's lines (F-0819).
func RecordRowDeliveries(cacheDir string, now time.Time, channel, target, sess string, ids []string, contexts map[string]string, rows map[string]NoteRow, pack bool) {
	recordDeliveries(cacheDir, now, channel, target, sess, ids, contexts, rows, pack)
}

func recordDeliveries(cacheDir string, now time.Time, channel, target, sess string, ids []string, contexts map[string]string, rows map[string]NoteRow, pack bool) {
	recordNoteLines(filepath.Join(cacheDir, deliveryFile), now, channel, target, sess, "", ids, contexts, rows, pack)
}

// RecordHookDeliveries records what a hook showed agent ("" for the main
// thread) of session sess (F-0823).
func RecordHookDeliveries(cacheDir string, now time.Time, channel, target, sess, agent string, ids []string, contexts map[string]string) {
	recordNoteLines(filepath.Join(cacheDir, deliveryFile), now, channel, target, sess, agent, ids, contexts, nil, false)
}

// recordNoteLines appends one noteDelivery per id to the log at path.
func recordNoteLines(path string, now time.Time, channel, target, sess, agent string, ids []string, contexts map[string]string, rows map[string]NoteRow, pack bool) {
	var buf bytes.Buffer
	for _, id := range ids {
		line, err := json.Marshal(noteDelivery{now.UTC(), id, channel, target, sess, agent, contexts[id], pack, rows[id].written()})
		if err != nil {
			return
		}
		buf.Write(append(line, '\n'))
	}
	if buf.Len() == 0 {
		return
	}
	appendNDJSON(path, buf.Bytes())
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
// first valid delivery line (a use line is no delivery, F-0692), or the zero
// time for a missing, empty or unreadable log.
func NoteDeliveriesSince(cacheDir string) time.Time {
	raw, err := os.ReadFile(filepath.Join(cacheDir, deliveryFile))
	if err != nil {
		return time.Time{}
	}
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var d noteDelivery
		if json.Unmarshal(l, &d) == nil && d.Note != "" && d.Channel != DeliveryUse {
			return d.TS
		}
	}
	return time.Time{}
}

// RecordNoteUse appends the line that says session sess read note: the id,
// the session, the channel and the instant, never the prompt or the output
// (N-0191, F-0692). It swallows every error (N-0021).
func RecordNoteUse(cacheDir, note, sess string, ts time.Time) {
	RecordNoteDeliveries(cacheDir, ts, DeliveryUse, "", sess, []string{note})
}

// NoteUseSince is when the use measure starts on this machine: the instant of
// the first use line, or the zero time when the log has none (F-0692).
func NoteUseSince(cacheDir string) time.Time {
	uses, _ := loadNoteLog(cacheDir, DeliveryUse)
	for _, d := range uses {
		if d.Channel == DeliveryUse {
			return d.TS
		}
	}
	return time.Time{}
}

// readNoteLog is the valid lines of the log in time order; a torn line is
// skipped and a missing log reads as empty.
func readNoteLog(cacheDir string) []noteDelivery {
	all, _ := loadNoteLog(cacheDir)
	return all
}

// loadNoteLog is readNoteLog for a caller that tells a missing log from one it
// cannot read (F-0717), or that wants the lines of some channels only: the
// others are not even decoded (F-0800).
func loadNoteLog(cacheDir string, channels ...string) ([]noteDelivery, error) {
	var of [][]byte
	for _, c := range channels {
		of = append(of, []byte(`"channel":"`+c+`"`)) // as recordDeliveries writes it
	}
	return noteLogLines(cacheDir, func(l []byte) bool {
		return len(of) == 0 || slices.ContainsFunc(of, func(c []byte) bool { return bytes.Contains(l, c) })
	})
}

// sessionNoteLog is readNoteLog without the lines of any session but these.
func sessionNoteLog(cacheDir string, sessions []string) []noteDelivery {
	others := ofOthers(sessions)
	all, _ := noteLogLines(cacheDir, func(l []byte) bool { return !others(l) })
	return all
}

func noteLogLines(cacheDir string, wanted func(line []byte) bool) ([]noteDelivery, error) {
	raw, err := os.ReadFile(filepath.Join(cacheDir, deliveryFile))
	if err != nil {
		return nil, err
	}
	var all []noteDelivery
	for l := range bytes.SplitSeq(raw, []byte("\n")) {
		if !wanted(l) {
			continue
		}
		var d noteDelivery
		if json.Unmarshal(l, &d) == nil && d.Note != "" {
			all = append(all, d)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].TS.Before(all[j].TS) })
	return all, nil
}

// noteUse is one delivery with the first read of the same session after it
// (F-0692): a delivery counts as used once, however often the note is read.
type noteUse struct {
	noteDelivery
	Used  bool
	UseTS time.Time
}

// attributeUses pairs every use line with the latest earlier delivery of the
// same note in the same session. It returns the deliveries, with the pairing,
// and the uses that follow none (the spontaneous reads). log is in time order.
func attributeUses(log []noteDelivery) (deliveries []*noteUse, spontaneous []noteDelivery) {
	latest := map[[2]string]*noteUse{} // note, session
	for _, d := range log {
		key := [2]string{d.Note, d.Session}
		if d.Channel != DeliveryUse {
			nu := &noteUse{noteDelivery: d}
			deliveries = append(deliveries, nu)
			latest[key] = nu
			continue
		}
		nu := latest[key]
		switch {
		case d.Session == "" || nu == nil:
			spontaneous = append(spontaneous, d)
		case !nu.Used:
			nu.Used, nu.UseTS = true, d.TS
		}
	}
	return deliveries, spontaneous
}

// NoteDeliveries aggregates the log by note id; a torn line is skipped and a
// missing or unreadable log reads as empty. A superseded note keeps its own
// entry: nothing is folded into the successor. A use line is not a delivery:
// it marks the delivery it follows as used, or counts as a spontaneous read.
func NoteDeliveries(cacheDir string) map[string]DeliveryStat {
	out := map[string]DeliveryStat{}
	deliveries, spontaneous := attributeUses(readNoteLog(cacheDir))
	for _, d := range deliveries {
		s := out[d.Note]
		s.Count++
		if s.ByChannel == nil {
			s.ByChannel = map[string]int{}
		}
		s.ByChannel[d.Channel]++
		if d.TS.After(s.Last) {
			s.Last = d.TS
		}
		if d.Used {
			s.Used++
			if s.UsedByChannel == nil {
				s.UsedByChannel = map[string]int{}
			}
			s.UsedByChannel[d.Channel]++
		}
		out[d.Note] = s
	}
	for _, u := range spontaneous {
		s := out[u.Note]
		s.Spontaneous++
		out[u.Note] = s
	}
	return out
}

// MinMeasuredDeliveries is how many deliveries a note × context pair needs
// before its use rate may move the note up (F-0700).
const MinMeasuredDeliveries = 3

// NoteContext is the pair the use is measured on.
type NoteContext struct{ Note, Context string }

// ContextUse is what the log says of one pair: deliveries and the ones the
// session read afterwards.
type ContextUse struct{ Used, Delivered int }

// NoteUseByContext counts, per note × context, the deliveries and the used
// ones. A delivery without a context (an old line) is not measured (F-0700).
func NoteUseByContext(cacheDir string) map[NoteContext]ContextUse {
	out := map[NoteContext]ContextUse{}
	deliveries, _ := attributeUses(readNoteLog(cacheDir))
	for _, d := range deliveries {
		if d.Context == "" || d.Pack {
			continue
		}
		k := NoteContext{d.Note, d.Context}
		u := out[k]
		u.Delivered++
		if d.Used {
			u.Used++
		}
		out[k] = u
	}
	return out
}

// OrderByUse puts first the items whose pair has a use rate above zero over at
// least MinMeasuredDeliveries deliveries, the highest rate first; the rest
// keep their order. No item is dropped (F-0700).
func OrderByUse[T any](items []T, key func(T) NoteContext, use map[NoteContext]ContextUse) []T {
	measured := func(it T) (ContextUse, bool) {
		u := use[key(it)]
		return u, u.Delivered >= MinMeasuredDeliveries && u.Used > 0
	}
	out := slices.Clone(items)
	slices.SortStableFunc(out, func(a, b T) int {
		ua, oka := measured(a)
		ub, okb := measured(b)
		switch {
		case oka && okb:
			return ub.Used*ua.Delivered - ua.Used*ub.Delivered // rate b vs rate a, no division
		case oka:
			return -1
		case okb:
			return 1
		}
		return 0
	})
	return out
}
