package app

import (
	"testing"
	"time"
)

// F-0764 crit. 1: a base that only touches the question counts no result, but
// a search whose line of a base the session then read did answer.
func TestLinkedReadCountsAsAResult(t *testing.T) {
	cache := t.TempDir()
	RecordSearch(cache, qlT0, "s1", "cli", "agent", "read one", 0, []string{"plat:N-0001"}, nil, false)
	RecordSearch(cache, qlT0, "s2", "cli", "agent", "read none", 0, []string{"plat:N-0002"}, nil, false)
	RecordRead(cache, qlT0.Add(time.Minute), "plat:N-0001", "cli", "agent", "s1")
	since, now := qlT0.Add(-time.Hour), qlT0.Add(time.Hour)
	if got := QueryUsage(cache, since); got.NoResult != 1 || len(got.TopNoResult) != 1 || got.TopNoResult[0].Query != "read none" {
		t.Errorf("queries: %d %+v", got.NoResult, got.TopNoResult)
	}
	got, _ := unreadSearches(cache, since, now)
	if got.NoResult != 1 || got.Read != 1 {
		t.Errorf("searches: %+v", got)
	}
	card := &CardUsage{}
	addSearches(card, readQueries(cache), map[string][]readRecord{"s1": readReads(cache)}, nil, func(string, string, time.Time) bool { return true }, now)
	if card.Searches.Total != 2 || card.Searches.NoResult != 1 {
		t.Errorf("card: %+v", card.Searches)
	}
	// The gaps stay: only a base that covers the question answers it.
	if gaps := Gaps(cache, now, 7); len(gaps.Gaps) != 2 {
		t.Errorf("gaps: %+v", gaps.Gaps)
	}
}
