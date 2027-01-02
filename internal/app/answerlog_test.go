package app

import (
	"reflect"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/llm"
)

// F-0828 crit. 5: the report sums the period's answers by model, most input
// first; unmeasured ones are counted apart and add no token.
func TestUsageSumsTheAnswersByModel(t *testing.T) {
	cache := t.TempDir()
	now := time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC)
	RecordAnswer(cache, now.AddDate(0, 0, -30), "cli", llm.Usage{Model: "old", InputTokens: 999, OutputTokens: 1})
	RecordAnswer(cache, now, "cli", llm.Usage{Model: "small", InputTokens: 10, OutputTokens: 5})
	RecordAnswer(cache, now, "cli", llm.Usage{Model: "big", InputTokens: 100, OutputTokens: 20})
	RecordAnswer(cache, now, "ui", llm.Usage{Model: "big", InputTokens: 50, OutputTokens: 2})
	RecordAnswer(cache, now, "ui", llm.Usage{Model: "big"})
	RecordAnswer(cache, now, "cli", llm.Usage{})
	want := []ModelAnswers{
		{Model: "big", Measured: 2, Unmeasured: 1, InputTokens: 150, OutputTokens: 22},
		{Model: "small", Measured: 1, InputTokens: 10, OutputTokens: 5},
		{Model: "", Unmeasured: 1},
	}
	if got := answerUsage(cache, now.AddDate(0, 0, -6)); !reflect.DeepEqual(got, want) {
		t.Errorf("answers = %+v, want %+v", got, want)
	}
	if got := answerUsage(t.TempDir(), now); got == nil || len(got) != 0 {
		t.Errorf("no log = %#v, want an empty list", got)
	}
}
