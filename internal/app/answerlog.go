package app

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"slices"
	"time"

	"github.com/henriquesakata/cerne/internal/llm"
)

// answerLogFile is an append-only ndjson at the cache root, like
// querylog.ndjson (F-0828): one line per answer a model gave to an ask. It
// stays on this machine and holds neither the question nor the answer.
const answerLogFile = "answerlog.ndjson"

// answerRecord is one answer as the log keeps it; Measured false means the
// provider reported no tokens, so the zeros are no measure.
type answerRecord struct {
	TS           time.Time `json:"ts"`
	Channel      string    `json:"channel"`
	Model        string    `json:"model,omitempty"`
	InputTokens  int       `json:"input_tokens"`
	OutputTokens int       `json:"output_tokens"`
	Measured     bool      `json:"measured"`
}

// RecordAnswer appends one line for an ask a model answered, channel cli or ui.
// It swallows every error: the log never changes the answer nor the exit code.
func RecordAnswer(cacheDir string, now time.Time, channel string, u llm.Usage) {
	line, err := json.Marshal(answerRecord{now.UTC(), channel, u.Model, u.InputTokens, u.OutputTokens, u.InputTokens+u.OutputTokens > 0})
	if err != nil {
		return
	}
	appendNDJSON(filepath.Join(cacheDir, answerLogFile), append(line, '\n'))
}

// ModelAnswers is what one model answered in the period: the measured answers
// with their tokens, and the unmeasured ones, only counted. Model "" is
// unknown.
type ModelAnswers struct {
	Model        string `json:"model"`
	Measured     int    `json:"measured"`
	Unmeasured   int    `json:"unmeasured"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
}

// answerUsage sums the answers from since on by model, most input first; never
// nil.
func answerUsage(cacheDir string, since time.Time) []ModelAnswers {
	recs, _ := decodeLines(filepath.Join(cacheDir, answerLogFile), since, func(r answerRecord) bool { return r.Channel != "" })
	by := map[string]*ModelAnswers{}
	for _, r := range recs {
		m := by[r.Model]
		if m == nil {
			m = &ModelAnswers{Model: r.Model}
			by[r.Model] = m
		}
		if !r.Measured {
			m.Unmeasured++
			continue
		}
		m.Measured++
		m.InputTokens += r.InputTokens
		m.OutputTokens += r.OutputTokens
	}
	out := make([]ModelAnswers, 0, len(by))
	for _, m := range by {
		out = append(out, *m)
	}
	slices.SortFunc(out, func(a, b ModelAnswers) int {
		// A named model comes before the unknown one on a tie.
		return cmp.Or(cmp.Compare(b.InputTokens, a.InputTokens), cmp.Compare(b.Model, a.Model))
	})
	return out
}
