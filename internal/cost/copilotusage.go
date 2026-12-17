package cost

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Copilot token cost (F-0629): each model call of a Copilot CLI session is one
// session.usage_record line of its events.jsonl. It counts as one message of
// the same attribution as a Claude Code one. The premium-request multiplier of
// a call the user started rides apart (msg.premium): it is a request count,
// never tokens and never money. Only the fields named below are decoded, never
// the conversation's content, a total in nano-AIU or any monetary value.

// copilotFixtureVersions are the Copilot CLI versions with a fixture under
// testdata/copilot: a session of another version is read the same way and
// named as unverified.
var copilotFixtureVersions = []string{"1.0.112", "1.0.126-4", "1.0.128"}

// copilotVersionVerified reports whether v has a fixture.
func copilotVersionVerified(v string) bool { return slices.Contains(copilotFixtureVersions, v) }

// copilotCheck is what a session's own totals say about the per-call reading.
type copilotCheck struct {
	version  string // session.start's copilotVersion; "unknown" when absent
	mismatch bool   // the last total disagrees with the calls read
	unread   bool   // metrics but no usage record: nothing was counted
}

// copilotSessionFiles indexes the events.jsonl of sessions under roots, as
// sessionFiles does for Claude Code: a folder name only becomes a path when
// the directory listing showed it. A missing session-state is empty, an
// unreadable one is ErrTranscriptsUnreadable; the first root wins.
func copilotSessionFiles(roots, sessions []string) (map[string][]tfile, error) {
	files := map[string][]tfile{}
	for _, root := range roots {
		dir := filepath.Join(root, "session-state")
		entries, err := readDir(dir)
		if err != nil {
			return nil, err
		}
		dirs := map[string]bool{}
		for _, e := range entries {
			if e.IsDir() {
				dirs[e.Name()] = true
			}
		}
		for _, sess := range sessions {
			if !dirs[sess] || len(files[sess]) > 0 {
				continue
			}
			p := filepath.Join(dir, sess, "events.jsonl")
			if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
				files[sess] = []tfile{{rel: "copilot/" + sess + "/events.jsonl", abs: p}}
			}
		}
	}
	return files, nil
}

// usageLine is the part of an events.jsonl line the cost reader decodes. A
// field of the wrong type fails the whole line, which is then skipped.
type usageLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	AgentID   string `json:"agentId"`
	Data      struct {
		CopilotVersion       string          `json:"copilotVersion"`
		ReasoningEffort      string          `json:"reasoningEffort"`
		AgentName            string          `json:"agentName"`
		AgentType            string          `json:"agentType"`
		ToolName             string          `json:"toolName"`
		Arguments            json.RawMessage `json:"arguments"`
		TotalPremiumRequests *float64        `json:"totalPremiumRequests"`
		ModelMetrics         map[string]struct {
			Usage struct {
				Input      float64 `json:"inputTokens"`
				Output     float64 `json:"outputTokens"`
				CacheRead  float64 `json:"cacheReadTokens"`
				CacheWrite float64 `json:"cacheWriteTokens"`
				Reasoning  float64 `json:"reasoningTokens"`
			} `json:"usage"`
		} `json:"modelMetrics"`
		Usage *struct {
			Model      string   `json:"model"`
			Initiator  string   `json:"initiator"`
			Cost       *float64 `json:"cost"`
			Input      *float64 `json:"inputTokens"`
			Output     *float64 `json:"outputTokens"`
			CacheRead  *float64 `json:"cacheReadTokens"`
			CacheWrite *float64 `json:"cacheWriteTokens"`
			Accounting struct {
				UsageID string `json:"usageId"`
			} `json:"accounting"`
		} `json:"usage"`
	} `json:"data"`
}

// cpRaw are the four raw counters a session.shutdown reports per model.
type cpRaw struct{ in, out, cr, cw float64 }

// copilotMarkers pre-filter the lines worth decoding: the conversation's own
// lines (assistant text, tool results) are never parsed.
var copilotMarkers = [][]byte{[]byte(`"session.`), []byte(`"subagent.started"`), []byte(`"tool.execution_start"`), []byte(`"user.message"`)}

// readCopilotSession reads the model calls of one Copilot session. msgs are
// deduplicated by usageId; ticks are the human prompts, for the Turn
// pull-back only (never the active-time clock); check compares the session's
// last total with the calls read.
func readCopilotSession(sess string, files []tfile) ([]msg, []tick, copilotCheck, error) {
	var msgs []msg
	var ticks []tick
	check := copilotCheck{version: "unknown"}
	for _, f := range files {
		first := len(msgs)
		seen := map[string]bool{}
		effort := ""
		kinds := map[string]string{} // agentId → type
		commits := map[string]bool{} // agentId → ran git commit
		var userPremium float64
		sums := map[string]cpRaw{}
		metrics, calls := false, false
		err := eachLine(f.abs, func(line []byte) {
			if !hasAny(line, copilotMarkers) {
				return
			}
			var l usageLine
			if json.Unmarshal(line, &l) != nil {
				return
			}
			d := l.Data
			switch l.Type {
			case "session.start", "session.model_change":
				effort = d.ReasoningEffort
				if l.Type == "session.start" && d.CopilotVersion != "" && check.version == "unknown" {
					check.version = d.CopilotVersion
				}
			case "user.message":
				if ts, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil && l.AgentID == "" {
					ticks = append(ticks, tick{m: msg{ts: ts, session: sess, file: f.rel}, typ: tickPrompt, human: true})
				}
			case "subagent.started":
				if l.AgentID != "" {
					kinds[l.AgentID] = d.AgentName
					if d.AgentName == "" {
						kinds[l.AgentID] = d.AgentType
					}
				}
			case "tool.execution_start":
				if l.AgentID != "" && d.ToolName == "bash" {
					var a struct {
						Command string `json:"command"`
					}
					if json.Unmarshal(d.Arguments, &a) == nil && commitCmdRe.MatchString(a.Command) {
						commits[l.AgentID] = true
					}
				}
			case "session.usage_record":
				u := d.Usage
				if u == nil || u.Model == "" || u.Input == nil || u.Output == nil || u.CacheRead == nil || u.CacheWrite == nil {
					return
				}
				calls = true
				m := msg{session: sess, agent: l.AgentID, model: u.Model, file: f.rel, sidechain: l.AgentID != ""}
				if l.AgentID == "" {
					m.effort = effort
				}
				if u.Accounting.UsageID != "" {
					m.key = "copilot:" + u.Accounting.UsageID
					if seen[m.key] {
						return
					}
					seen[m.key] = true
				}
				m.ts, _ = time.Parse(time.RFC3339Nano, l.Timestamp)
				// inputTokens counts the cache reads and writes; the new input is
				// what is left. reasoningTokens are already inside outputTokens.
				m.c = Counters{
					Input:         max(0, int64(*u.Input)-int64(*u.CacheRead)-int64(*u.CacheWrite)),
					CacheCreation: int64(*u.CacheWrite),
					CacheRead:     int64(*u.CacheRead),
					Output:        int64(*u.Output),
				}
				if u.Initiator == "user" && u.Cost != nil {
					m.premium = *u.Cost
					userPremium += m.premium
				}
				s := sums[u.Model]
				sums[u.Model] = cpRaw{s.in + *u.Input, s.out + *u.Output, s.cr + *u.CacheRead, s.cw + *u.CacheWrite}
				msgs = append(msgs, m)
			case "session.usage_checkpoint", "session.shutdown":
				if d.TotalPremiumRequests == nil {
					return
				}
				check.mismatch = math.Abs(*d.TotalPremiumRequests-userPremium) > 1e-6
				if l.Type == "session.shutdown" && len(d.ModelMetrics) > 0 {
					metrics = true
					for model, mm := range d.ModelMetrics {
						u, s := mm.Usage, sums[model]
						if u.Input != s.in || u.Output != s.out || u.CacheRead != s.cr || u.CacheWrite != s.cw {
							check.mismatch = true
						}
					}
					for model := range sums {
						if _, ok := d.ModelMetrics[model]; !ok {
							check.mismatch = true
						}
					}
				}
			}
		})
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, check, fmt.Errorf("%w: %v", ErrTranscriptsUnreadable, err)
		}
		for i := first; i < len(msgs); i++ {
			if a := msgs[i].agent; a != "" {
				msgs[i].kind, msgs[i].committed = kinds[a], commits[a]
			}
		}
		if metrics && !calls {
			check.unread, check.mismatch = true, false
		}
	}
	return msgs, ticks, check, nil
}

// hasAny reports whether line contains one of the markers.
func hasAny(line []byte, markers [][]byte) bool {
	for _, m := range markers {
		if bytes.Contains(line, m) {
			return true
		}
	}
	return false
}
