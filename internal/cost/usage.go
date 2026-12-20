package cost

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrNoUsage refuses a transcript with no readable usage: it never counts as zero.
var ErrNoUsage = errors.New("no readable token usage")

type usageCounters struct {
	Input         int64 `json:"input_tokens"`
	CacheCreation int64 `json:"cache_creation_input_tokens"`
	CacheRead     int64 `json:"cache_read_input_tokens"`
	Output        int64 `json:"output_tokens"`
}

func (u usageCounters) counters() Counters {
	return Counters{Input: u.Input, CacheCreation: u.CacheCreation, CacheRead: u.CacheRead, Output: u.Output}
}

// ReadUsage returns the token counters of path: a `claude -p` output
// (stream-json or json: the usage of its result line), a Claude Code session
// JSONL (messages counted once, as the cost report does), or a folder, whose
// *.jsonl files, subagents included, are summed.
// A message seen in two files of a folder (a resume copy) counts once; a
// result line and session messages of the same key in one folder are not
// reconciled (a limit, not a case: a folder holds one form).
func ReadUsage(path string) (Counters, error) {
	files := []string{path}
	if err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p == path {
			files = nil
		}
		if !d.IsDir() && p != path && strings.HasSuffix(p, ".jsonl") {
			files = append(files, p)
		}
		return nil
	}); err != nil {
		return Counters{}, fmt.Errorf("%s: %w: %v", path, ErrNoUsage, err)
	}
	var total Counters
	found := false
	byKey := map[string]Counters{}
	for _, f := range files {
		var result *Counters
		var msgs []string
		if err := eachLine(f, func(line []byte) {
			if !bytes.Contains(line, usageKey) {
				return
			}
			var top struct {
				Type  string         `json:"type"`
				Usage *usageCounters `json:"usage"`
			}
			if json.Unmarshal(line, &top) == nil && top.Type == "result" && top.Usage != nil {
				c := top.Usage.counters()
				result = &c
				return
			}
			var l rawLine
			if json.Unmarshal(line, &l) != nil || l.Type != "assistant" || l.Message.Usage == nil || l.Message.Model == "<synthetic>" {
				return
			}
			u := l.Message.Usage
			c := Counters{Input: u.Input, CacheCreation: u.CacheCreation, CacheRead: u.CacheRead, Output: u.Output}
			key := l.Message.ID + "\x00" + l.RequestID
			if l.Message.ID == "" || l.RequestID == "" {
				key = fmt.Sprintf("%s\x00%d", f, len(msgs)) // no id to dedupe by: each line stands alone
			}
			if _, ok := byKey[key]; !ok {
				msgs = append(msgs, key)
			}
			byKey[key] = byKey[key].max(c)
		}); err != nil {
			return Counters{}, fmt.Errorf("%s: %w: %v", f, ErrNoUsage, err)
		}
		if result == nil && len(msgs) == 0 {
			result = wholeFileResult(f)
		}
		if result != nil { // the result line is the whole session: its messages are not added again
			total, found = total.add(*result), true
			for _, k := range msgs {
				delete(byKey, k)
			}
		}
	}
	for _, c := range byKey {
		total, found = total.add(c), true
	}
	if !found {
		return Counters{}, fmt.Errorf("%s: %w", path, ErrNoUsage)
	}
	return total, nil
}

// wholeFileResult reads f as one JSON value, the form of `claude -p
// --output-format json` pretty-printed or, with --verbose, an array of events:
// the object's usage when it is a result, or the last result of the array.
func wholeFileResult(f string) *Counters {
	b, err := os.ReadFile(f)
	if err != nil {
		return nil
	}
	type event struct {
		Type  string         `json:"type"`
		Usage *usageCounters `json:"usage"`
	}
	var one event
	if json.Unmarshal(b, &one) == nil && one.Type == "result" && one.Usage != nil {
		c := one.Usage.counters()
		return &c
	}
	var all []event
	if json.Unmarshal(b, &all) != nil {
		return nil
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Type == "result" && all[i].Usage != nil {
			c := all[i].Usage.counters()
			return &c
		}
	}
	return nil
}
