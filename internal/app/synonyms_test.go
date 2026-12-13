package app

import (
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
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
	// F-0603 crit. 5, 6: the report carries each pair's command (none here
	// for the short word).
	if p[0].Command != `cerne note new 'fuso horário' --component glossary --gist '<…>' --forbid 'timezone'` || p[1].Command != "" {
		t.Errorf("commands = %q, %q", p[0].Command, p[1].Command)
	}
}

// F-0603 crit. 5, 6: the pair's command, quoted for the shell in single quotes
// (nothing expands in them when pasted into bash or zsh), adds the word to the forbid list of
// the glossary note the session read, or of the active glossary note whose
// term is the word found; with neither, it creates that glossary note; a
// missed word under 4 letters gets no command.
func TestSynonymPairCommand(t *testing.T) {
	notes := []store.Note{
		{ID: "N-0001", Title: "Fuso horário", State: domain.NoteActive, Components: []string{"glossary"}, Forbid: []string{"time zone", "it's $HOME!"}},
		{ID: "N-0002", Title: "Relatórios", State: domain.NoteActive},
		{ID: "N-0003", Title: "Câmbio", State: domain.NoteSuperseded, Components: []string{"glossary"}},
	}
	cases := []struct {
		name string
		p    SynonymPair
		want string
	}{
		{"read a glossary note", SynonymPair{Missed: "timezone", Found: "relatórios", Read: "N-0001"},
			`cerne note forbid N-0001 'time zone' 'it'\''s $HOME!' timezone`},
		{"found the term of one", SynonymPair{Missed: "timezone", Found: "fuso horario", Read: "N-0002"},
			`cerne note forbid N-0001 'time zone' 'it'\''s $HOME!' timezone`},
		{"no glossary note", SynonymPair{Missed: "exchange rate", Found: "câmbio", Read: "N-0002"},
			`cerne note new 'câmbio' --component glossary --gist '<…>' --forbid 'exchange rate'`},
		{"short word", SynonymPair{Missed: "tz", Found: "fuso horário", Read: "N-0001"}, ""},
	}
	for _, c := range cases {
		if got := pairCommand(c.p, notes); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
