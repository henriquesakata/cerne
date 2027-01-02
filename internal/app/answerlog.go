package app

import (
	"encoding/json"
	"path/filepath"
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
