package app

import (
	"testing"
	"time"
)

// F-0603 crit. 4: a search with no result followed, in the same session and
// within 10 minutes, by a search with a result whose ids the session opened
// makes a pair of the words only the first had and those only the second
// had, accents and case folded; another session, past 10 minutes, no read, a
// read of an id the search did not return, no session, out of the period, or
// an empty side makes none.
func TestUsageSynonymPairs(t *testing.T) {
	repoDir, cache := usageRepo(t), t.TempDir()
	now := qlT0.Add(time.Hour)
	at := func(m int) time.Time { return qlT0.Add(time.Duration(m) * time.Minute) }
	search := func(m int, sess, q string, top ...string) {
		RecordSessionQuery(cache, at(m), sess, "search", "mcp", "agent", q, len(top), top)
	}
	read := func(m int, sess, id string) { RecordRead(cache, at(m), id, "mcp", "agent", sess) }

	search(0, "s1", "timezone relatório")
	search(2, "s1", "fuso horário relatório", "N-4")
	read(3, "s1", "N-4")
	search(0, "s2", "Timezone")
	search(1, "s2", "Fuso Horario", "N-1", "N-4")
	read(1, "s2", "N-1")
	search(0, "s3", "delimiter")
	search(11, "s3", "delimitador", "N-5")
	read(12, "s3", "N-5")
	search(0, "s4", "exchange rate")
	search(1, "s4", "câmbio", "N-6")
	search(0, "s5", "exchange rate")
	search(1, "s6", "câmbio", "N-6")
	read(2, "s6", "N-6")
	search(0, "s7", "separator")
	search(1, "s7", "separador", "N-7")
	read(2, "s7", "N-8")
	search(0, "", "no session")
	search(1, "", "with session", "N-9")
	read(2, "", "N-9")
	RecordSessionQuery(cache, now.Add(-8*24*time.Hour), "s8", "search", "mcp", "agent", "outside", 0, nil)
	RecordSessionQuery(cache, now.Add(-8*24*time.Hour+time.Minute), "s8", "search", "mcp", "agent", "inside", 1, []string{"N-1"})
	RecordRead(cache, now.Add(-8*24*time.Hour+time.Minute), "N-1", "mcp", "agent", "s8")
	search(0, "s9", "tz")
	search(1, "s9", "fuso horário", "N-1")
	read(1, "s9", "N-1")
	search(0, "s10", "relatório mensal")
	search(1, "s10", "relatório", "N-4")
	read(1, "s10", "N-4")

	got, err := Usage(repoDir, cache, now, 7)
	if err != nil {
		t.Fatal(err)
	}
	p := got.Queries.SynonymPairs
	if len(p) != 2 {
		t.Fatalf("pairs = %+v, want 2", p)
	}
	if p[0].Missed != "timezone" || p[0].Found != "fuso horário" || p[0].Count != 2 || p[0].Read != "N-4" || !p[0].Last.Equal(at(2)) {
		t.Errorf("first pair = %+v, want timezone → fuso horário twice, last read N-4", p[0])
	}
	if p[1].Missed != "tz" || p[1].Found != "fuso horário" || p[1].Count != 1 {
		t.Errorf("second pair = %+v, want tz → fuso horário once", p[1])
	}
}
