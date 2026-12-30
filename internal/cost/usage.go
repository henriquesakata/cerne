package cost

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ErrNoUsage refuses a transcript with no readable usage: it never counts as zero.
var ErrNoUsage = errors.New("no readable token usage")

type usageCounters struct {
	Input         int64 `json:"input_tokens"`
	CacheCreation int64 `json:"cache_creation_input_tokens"`
	CacheRead     int64 `json:"cache_read_input_tokens"`
	Output        int64 `json:"output_tokens"`
	// CacheWrite splits CacheCreation by how long it was written for; absent
	// from transcripts that do not say (F-0776).
	CacheWrite struct {
		OneHour int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

func (u usageCounters) counters() Counters {
	return Counters{Input: u.Input, CacheCreation: u.CacheCreation, CacheRead: u.CacheRead, Output: u.Output, CacheCreation1h: u.CacheWrite.OneHour}
}

// Usage is a transcript's counters and their split by the model that spent
// them; what no split names stays out of ByModel.
type Usage struct {
	Counters
	ByModel map[string]Counters
}

// ReadUsage returns the token counters of path: a `claude -p` output
// (stream-json or json: the usage of its result line), a Claude Code session
// JSONL (messages counted once, as the cost report does), or a folder, whose
// *.jsonl files, subagents included, are summed.
// A message seen in two files of a folder (a resume copy) counts once; a
// result line and session messages of the same key in one folder are not
// reconciled (a limit, not a case: a folder holds one form).
func ReadUsage(path string) (Usage, error) {
	files, err := usageFiles(path)
	if err != nil {
		return Usage{}, fmt.Errorf("%s: %w: %v", path, ErrNoUsage, err)
	}
	total := Usage{ByModel: map[string]Counters{}}
	found := false
	byKey := map[string]usageMsg{}
	for _, f := range files {
		result, msgs, err := readUsageFile(f, byKey)
		if err != nil {
			return Usage{}, fmt.Errorf("%s: %w: %v", f, ErrNoUsage, err)
		}
		if result != nil { // the result line is the whole session: its messages are not added again
			total.add(result.Usage.counters(), result.split(msgs, byKey))
			found = true
			for _, k := range msgs {
				delete(byKey, k)
			}
		}
	}
	for _, m := range byKey {
		total.add(m.c, map[string]Counters{m.model: m.c})
		found = true
	}
	if !found {
		return Usage{}, fmt.Errorf("%s: %w", path, ErrNoUsage)
	}
	return total, nil
}

func (u *Usage) add(c Counters, byModel map[string]Counters) {
	u.Counters = u.Counters.add(c)
	for m, v := range byModel {
		u.ByModel[m] = u.ByModel[m].add(v)
	}
}

// usageFiles is path, or the *.jsonl files under it when it is a folder.
func usageFiles(path string) ([]string, error) {
	files := []string{path}
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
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
	})
	return files, err
}

type usageMsg struct {
	model string
	c     Counters
}

// readUsageFile folds f's messages into byKey and returns their keys, and the
// result line that sums the file up, when it has one.
func readUsageFile(f string, byKey map[string]usageMsg) (result *runResult, msgs []string, err error) {
	err = eachLine(f, func(line []byte) {
		if !bytes.Contains(line, usageKey) {
			return
		}
		var top runResult
		if json.Unmarshal(line, &top) == nil && top.isResult() {
			result = &top
			return
		}
		var l rawLine
		if json.Unmarshal(line, &l) != nil || l.Type != "assistant" || l.Message.Usage == nil || l.Message.Model == "<synthetic>" {
			return
		}
		key := l.Message.ID + "\x00" + l.RequestID
		if l.Message.ID == "" || l.RequestID == "" {
			key = fmt.Sprintf("%s\x00%d", f, len(msgs)) // no id to dedupe by: each line stands alone
		}
		m, ok := byKey[key]
		if !ok {
			msgs = append(msgs, key)
			m.model = l.Message.Model
		}
		m.c = m.c.max(l.Message.Usage.counters())
		byKey[key] = m
	})
	if err == nil && result == nil && len(msgs) == 0 {
		result = wholeFileResult(f)
	}
	return result, msgs, err
}

// runResult is the line, or the file, a `claude -p` run sums itself up with.
type runResult struct {
	Type       string                `json:"type"`
	Usage      *usageCounters        `json:"usage"`
	ModelUsage map[string]modelUsage `json:"modelUsage"`
}

type modelUsage struct {
	Input         int64 `json:"inputTokens"`
	CacheCreation int64 `json:"cacheCreationInputTokens"`
	CacheRead     int64 `json:"cacheReadInputTokens"`
	Output        int64 `json:"outputTokens"`
}

func (r runResult) isResult() bool { return r.Type == "result" && r.Usage != nil }

// split is the result's usage by model: the one model of the file's messages,
// or of modelUsage, or the one whose modelUsage is the usage itself; else what
// the messages of several models add up to, when that fits the usage. nil
// when nothing names the model.
func (r runResult) split(msgs []string, byKey map[string]usageMsg) map[string]Counters {
	c := r.Usage.counters()
	byModel := map[string]Counters{}
	var sum Counters
	for _, k := range msgs {
		m := byKey[k]
		byModel[m.model] = byModel[m.model].add(m.c)
		sum = sum.add(m.c)
	}
	if len(byModel) == 1 {
		for m := range byModel {
			return map[string]Counters{m: c}
		}
	}
	for m, u := range r.ModelUsage {
		same := Counters{Input: u.Input, CacheCreation: u.CacheCreation, CacheRead: u.CacheRead, Output: u.Output}
		if len(r.ModelUsage) == 1 || same == c.like(same) {
			return map[string]Counters{m: c}
		}
	}
	if named := r.named(c); named != nil {
		return named
	}
	if sum.max(c) != c {
		return nil
	}
	return byModel
}

// named is modelUsage as the split of c, when what its models add up to fits
// c; what they leave over has no model. nil when there is none or it does not
// fit. modelUsage does not say the one-hour cache write, so c's is shared by
// each model's cache write.
func (r runResult) named(c Counters) map[string]Counters {
	out := map[string]Counters{}
	var sum Counters
	var written, long int64 // cache write so far, and the one-hour part given out
	for _, m := range slices.Sorted(maps.Keys(r.ModelUsage)) {
		u := r.ModelUsage[m]
		v := Counters{Input: u.Input, CacheCreation: u.CacheCreation, CacheRead: u.CacheRead, Output: u.Output}
		if written += u.CacheCreation; c.CacheCreation > 0 {
			v.CacheCreation1h = c.CacheCreation1h*min(written, c.CacheCreation)/c.CacheCreation - long
			long += v.CacheCreation1h
		}
		out[m], sum = v, sum.add(v)
	}
	if len(out) == 0 || sum.max(c) != c {
		return nil
	}
	return out
}

// wholeFileResult reads f as one JSON value, the form of `claude -p
// --output-format json` pretty-printed or, with --verbose, an array of events:
// the object when it is a result, or the last result of the array.
func wholeFileResult(f string) *runResult {
	b, err := os.ReadFile(f)
	if err != nil {
		return nil
	}
	var one runResult
	if json.Unmarshal(b, &one) == nil && one.isResult() {
		return &one
	}
	var all []runResult
	if json.Unmarshal(b, &all) != nil {
		return nil
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].isResult() {
			return &all[i]
		}
	}
	return nil
}
