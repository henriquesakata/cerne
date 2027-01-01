package app

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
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
	out, _ := decodeLines(filepath.Join(cacheDir, readLogFile), time.Time{}, loggedRead)
	return out
}

// loggedRead tells a line of the read log from any other JSON.
func loggedRead(r readRecord) bool { return r.ID != "" }

// decodeLines is logLines decoded: the lines that read as a T and pass valid.
// A line stamped before since is skipped without being decoded: the logs never
// rotate, and decoding is what reading them costs (F-0721). The stamp is the
// first field of every line cerne writes.
func decodeLines[T any](path string, since time.Time, valid func(T) bool) ([]T, error) {
	lines, err := logLines(path)
	var out []T
	for _, l := range lines {
		if stampedBefore(l, since) {
			continue
		}
		var v T
		if json.Unmarshal(l, &v) == nil && valid(v) {
			out = append(out, v)
		}
	}
	return out, err
}

// stampedBefore is whether line opens with a ts before since; false for a line
// that opens with anything else.
func stampedBefore(line []byte, since time.Time) bool {
	rest, ok := bytes.CutPrefix(line, []byte(`{"ts":"`))
	if !ok || since.IsZero() {
		return false
	}
	stamp, _, ok := bytes.Cut(rest, []byte(`"`))
	at, err := time.Parse(time.RFC3339Nano, string(stamp))
	return ok && err == nil && at.Before(since)
}

// sessionLines is logLines without the lines of any session but these.
func sessionLines(path string, sessions []string) ([][]byte, error) {
	lines, err := logLines(path)
	return slices.DeleteFunc(lines, ofOthers(sessions)), err
}

// ofOthers tells the log lines of a session that is none of sessions, so what
// reads a card's own lines skips them without decoding (F-0826). A line whose
// bytes do not say which session it is of is not one.
func ofOthers(sessions []string) func(line []byte) bool {
	mine := map[string]bool{}
	for _, s := range sessions {
		mine[s] = true
	}
	return func(line []byte) bool {
		_, rest, named := bytes.Cut(line, []byte(`"session":"`))
		id, _, closed := bytes.Cut(rest, []byte(`"`))
		return named && closed && !mine[string(id)] && !bytes.Contains(id, []byte(`\`))
	}
}

// UnreadCount is one search text that found something and led to no read in
// the usage report: the times in the period, the last, and the ids it
// returned that last time.
type UnreadCount struct {
	QueryCount
	Top []string `json:"top"`
}

// readWindow is how long after a search a read of one of its ids counts as
// following it (F-0602).
const readWindow = 10 * time.Minute

// unreadSearches is what each search from since on led to, and the most
// repeated of the unread: those that returned something and whose session
// opened none of the ids they returned within readWindow. NoSession is the
// ones with results and no session to follow; a search with no read whose
// window is still open at now is Pending. Only search counts: an ask already
// hands the text over. top is never nil.
// Read is a read of an id of the group in force or of the list, or the same
// search repeated with --details (F-0720).
// A line written before F-0721 has no Shown: there, only the first three ids
// of the list count.
func unreadSearches(cacheDir string, since, now time.Time) (out SearchOutcomes, top []UnreadCount) {
	reads := map[string][]readRecord{}
	for _, r := range readReads(cacheDir) {
		reads[r.Session] = append(reads[r.Session], r)
	}
	counts, last := map[string]*queryGroup{}, map[string][]string{}
	queries := answeredQueries(cacheDir)
	detailed := map[string][]QueryRecord{}
	for _, q := range queries {
		if q.Command == "search" && q.Details {
			detailed[q.Session] = append(detailed[q.Session], q)
		}
	}
	for _, q := range queries {
		if q.Command != "search" || q.TS.Before(since) {
			continue
		}
		out.Total++
		switch {
		case q.Results == 0:
			out.NoResult++
		case q.Session == "":
			out.NoSession++
		case followed(q, reads[q.Session]) || askedDetails(q, detailed[q.Session]):
			out.Read++
		case now.Sub(q.TS) < readWindow:
			out.Pending++
		default:
			out.Unread++
			key := normalizeQuery(q.Query)
			if c := counts[key]; c == nil || !q.TS.Before(c.Last) {
				ids := slices.Clone(q.Current)
				for _, id := range q.Top { // --details and --json list the group's too
					if !slices.Contains(ids, id) {
						ids = append(ids, id)
					}
				}
				last[key] = ids
			}
			countQuery(counts, q.Query, q.TS)
		}
	}
	top = []UnreadCount{}
	for _, c := range rankQueries(counts) {
		top = append(top, UnreadCount{c, append([]string{}, last[normalizeQuery(c.Query)]...)})
	}
	return out, top
}

// followed is whether one of reads opened an id q returned within readWindow
// after it.
func followed(q QueryRecord, reads []readRecord) bool {
	return readOf(q, reads) != ""
}

// askedDetails is whether one of the session's --details searches repeats the
// summary q within readWindow after it.
func askedDetails(q QueryRecord, detailed []QueryRecord) bool {
	return !q.Details && slices.ContainsFunc(detailed, func(d QueryRecord) bool {
		since := d.TS.Sub(q.TS)
		return since >= 0 && since <= readWindow && normalizeQuery(d.Query) == normalizeQuery(q.Query)
	})
}

// readOf is the first id q returned that one of reads opened within
// readWindow after it; "" for none.
func readOf(q QueryRecord, reads []readRecord) string {
	for _, r := range reads {
		if d := r.TS.Sub(q.TS); d >= 0 && d <= readWindow && (slices.Contains(q.Shown, r.ID) || slices.Contains(q.Top, r.ID) || slices.Contains(q.Current, r.ID)) {
			return r.ID
		}
	}
	return ""
}
