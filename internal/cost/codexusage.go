package cost

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Codex token usage (F-0669): each model response of a Codex rollout is one
// token_usage_record line. It counts as one message of the same attribution
// as a Claude Code one. Tokens only: Codex reports no price and cerne infers
// none. Only the counters and ids named below are decoded, never the
// conversation (messages, instructions, compacted history).

// codexFixtureVersions are the Codex CLI versions with a fixture under
// testdata/codex: a rollout of another version is read the same way and named
// as unverified.
var codexFixtureVersions = []string{"0.169.0", "0.169.0-alpha.11.1"}

// codexCheck is what a rollout's own cumulative total says about the
// per-response reading.
type codexCheck struct {
	version  string // session_meta's cli_version; "unknown" when absent
	mismatch bool   // the last cumulative total disagrees with the responses read
	skipped  int    // lines and records left out: malformed or incomplete
	// skippedIn names the rollouts those came from, with their counts.
	skippedIn []codexSkip
}

type codexSkip struct {
	rel string
	n   int
}

// codexMarkers pre-filter the lines worth decoding: the conversation's own
// lines (messages, instructions, compacted history) are never parsed.
var codexMarkers = [][]byte{[]byte(`"token_usage_record"`), []byte(`"turn_context"`), []byte(`"task_started"`), []byte(`"session_meta"`)}

// codexTokens are the six counters of a usage object. A pointer is a counter
// the line did not carry: unknown, never zero.
type codexTokens struct {
	Input      *int64 `json:"input_tokens"`
	Cached     *int64 `json:"cached_input_tokens"`
	CacheWrite *int64 `json:"cache_write_input_tokens"`
	Output     *int64 `json:"output_tokens"`
}

// codexLine is the part of a rollout line the cost reader decodes. A field of
// the wrong type fails the whole line, which is then counted as skipped.
type codexLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Payload   struct {
		Type        string       `json:"type"` // event_msg's kind
		ID          string       `json:"id"`
		SessionID   string       `json:"session_id"`
		CLIVersion  string       `json:"cli_version"`
		TurnID      string       `json:"turn_id"`
		Model       string       `json:"model"`
		Effort      string       `json:"effort"`
		ResponseID  string       `json:"response_id"`
		Usage       *codexTokens `json:"usage"`
		ThreadUsage *codexTokens `json:"thread_token_usage"`
	} `json:"payload"`
}

// readCodexSession reads the model responses of one Codex session's rollouts.
// msgs are deduplicated by response_id, one per token_usage_record; the
// token_count events and the compacted lines are never summed (they repeat
// snapshots and leave the compaction call out). ticks are the turn starts, for
// the Turn pull-back only. check compares the last cumulative thread total
// with the responses read.
func readCodexSession(sess string, files []tfile) ([]msg, []tick, codexCheck, error) {
	var msgs []msg
	var ticks []tick
	check := codexCheck{version: "unknown"}
	for _, f := range files {
		first, skipped0 := len(msgs), check.skipped
		var turns []string // the turn of each msg since first
		model, effort := map[string]string{}, map[string]string{}
		seen := map[string]bool{}
		var agent string
		var last codexTokens
		var sumIn, sumCached, sumOut int64
		haveLast := false
		err := eachLine(f.abs, func(line []byte) {
			if !hasAny(line, codexMarkers) {
				return
			}
			var l codexLine
			if json.Unmarshal(line, &l) != nil {
				if bytes.Contains(line, []byte(`"token_usage_record"`)) {
					check.skipped++
				}
				return
			}
			p := l.Payload
			switch l.Type {
			case "session_meta":
				if p.CLIVersion != "" && check.version == "unknown" {
					check.version = p.CLIVersion
				}
				if p.SessionID != "" && p.ID != p.SessionID {
					agent = p.ID
				}
			case "turn_context":
				model[p.TurnID], effort[p.TurnID] = p.Model, p.Effort
			case "event_msg":
				if ts, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil && p.Type == "task_started" && agent == "" {
					ticks = append(ticks, tick{m: msg{ts: ts, session: sess, file: f.rel}, typ: tickPrompt, human: true})
				}
			case "token_usage_record":
				if t := p.ThreadUsage; t != nil && t.Input != nil && t.Cached != nil && t.Output != nil {
					last, haveLast = *t, true
				}
				u := p.Usage
				if p.ResponseID == "" || u == nil || u.Input == nil || u.Cached == nil || u.Output == nil || *u.Cached > *u.Input {
					check.skipped++
					return
				}
				key := "codex:" + p.ResponseID
				if seen[key] {
					return
				}
				var cw int64
				if u.CacheWrite != nil { // absent: the schema's default, 0
					cw = *u.CacheWrite
				}
				// ponytail: cache_write stays out of the input subtraction: it is 0
				// in every sampled record; subtract it when a provider reports it.
				m := msg{key: key, session: sess, agent: agent, file: f.rel, sidechain: agent != ""}
				var terr error
				if m.ts, terr = time.Parse(time.RFC3339Nano, l.Timestamp); terr != nil {
					check.skipped++ // no instant to attribute it by
					return
				}
				seen[key] = true
				m.c = Counters{Input: *u.Input - *u.Cached, CacheCreation: cw, CacheRead: *u.Cached, Output: *u.Output}
				sumIn, sumCached, sumOut = sumIn+*u.Input, sumCached+*u.Cached, sumOut+*u.Output
				msgs = append(msgs, m)
				turns = append(turns, p.TurnID)
			}
		})
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, check, fmt.Errorf("%w: %v", ErrTranscriptsUnreadable, err)
		}
		for i := first; i < len(msgs); i++ {
			msgs[i].model, msgs[i].effort = "unknown", ""
			if m := model[turns[i-first]]; m != "" {
				msgs[i].model, msgs[i].effort = m, effort[turns[i-first]]
			}
		}
		if check.skipped > skipped0 {
			check.skippedIn = append(check.skippedIn, codexSkip{f.rel, check.skipped - skipped0})
		}
		if haveLast && (sumIn != *last.Input || sumCached != *last.Cached || sumOut != *last.Output) {
			check.mismatch = true
		}
	}
	return msgs, ticks, check, nil
}

// CodexRoots returns the Codex home dirs whose sessions/ hold the rollouts:
// $CODEX_HOME when set, else ~/.codex.
func CodexRoots() []string {
	if dir := strings.TrimSpace(os.Getenv("CODEX_HOME")); dir != "" {
		return []string{filepath.Clean(dir)}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return []string{filepath.Join(home, ".codex")}
	}
	return nil
}

// codexSessionFiles indexes the rollouts of sessions under roots. A session's
// own rollout is found by the -<id>.jsonl suffix of its name, and an id is
// never turned into a path: only names the directory walk listed are used. A
// subagent's rollout carries its parent's id only inside its first line, read
// only for rollouts as new as the oldest main one (ponytail: a rollout cannot
// predate its parent; the walk is linear in the number of rollouts). A missing
// sessions/ is empty, an unreadable one is ErrTranscriptsUnreadable; the first
// root wins.
func codexSessionFiles(roots, sessions []string) (map[string][]tfile, error) {
	files := map[string][]tfile{}
	for _, root := range roots {
		base := filepath.Join(root, "sessions")
		type rollout struct{ rel, abs, name string }
		var all []rollout
		err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if p == base && errors.Is(err, fs.ErrNotExist) {
					return fs.SkipAll
				}
				return err
			}
			if n := d.Name(); !d.IsDir() && d.Type().IsRegular() && strings.HasPrefix(n, "rollout-") && strings.HasSuffix(n, ".jsonl") {
				rel, _ := filepath.Rel(base, p)
				all = append(all, rollout{"codex/" + filepath.ToSlash(rel), p, n})
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrTranscriptsUnreadable, err)
		}
		found := map[string][]tfile{}
		main := map[string]bool{} // rel of a session's own rollout
		oldest := ""
		for _, r := range all {
			for _, sess := range sessions {
				if sess != "" && files[sess] == nil && strings.HasSuffix(r.name, "-"+sess+".jsonl") {
					found[sess] = append(found[sess], tfile{rel: r.rel, abs: r.abs})
					main[r.rel] = true
					if oldest == "" || r.name < oldest {
						oldest = r.name
					}
				}
			}
		}
		for _, r := range all {
			if main[r.rel] || oldest == "" || r.name < oldest {
				continue
			}
			var h struct {
				Type    string `json:"type"`
				Payload struct {
					ID        string `json:"id"`
					SessionID string `json:"session_id"`
				} `json:"payload"`
			}
			if firstLine(r.abs, &h) && h.Type == "session_meta" && h.Payload.ID != h.Payload.SessionID && found[h.Payload.SessionID] != nil {
				found[h.Payload.SessionID] = append(found[h.Payload.SessionID], tfile{rel: r.rel, abs: r.abs})
			}
		}
		for sess, tf := range found {
			files[sess] = tf
		}
	}
	return files, nil
}

// firstLine decodes the first line of the file at p into v.
func firstLine(p string, v any) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	line, _ := bufio.NewReader(f).ReadBytes('\n')
	return json.Unmarshal(line, v) == nil
}
