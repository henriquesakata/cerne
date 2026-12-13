package app

import (
	"errors"
	"reflect"
	"strings"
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

// F-0603 crit. 5: the suggested command runs as shown. When the found term
// trips note new's duplicate guard (the term is the title of the note the
// session read), the command carries --force; otherwise it does not.
func TestSynonymPairCommandPassesTheDuplicateGuard(t *testing.T) {
	repo := usageRepo(t)
	now := time.Now().UTC()
	if err := store.SaveNote(repo, store.Note{ID: "N-0001", Title: "Fuso horário dos relatórios", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	notes, err := store.LoadAllNotes(repo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guardNote(repo, "fuso horário", nil, tagSet{}, false); !errors.Is(err, ErrSimilarExists) {
		t.Fatalf("the guard must refuse the term without --force: %v", err)
	}
	got := pairCommand(SynonymPair{Missed: "timezone", Found: "fuso horário", Read: "N-0001"}, notes)
	if want := `cerne note new 'fuso horário' --component glossary --gist '<…>' --forbid 'timezone' --force`; got != want {
		t.Errorf("command = %s, want %s", got, want)
	}
	got = pairCommand(SynonymPair{Missed: "exchange rate", Found: "câmbio", Read: "N-0001"}, notes)
	if strings.Contains(got, "--force") {
		t.Errorf("no similar note, no --force: %s", got)
	}
}

// pairSessions records, for each session, a search with no result for missed
// and, a minute later, one for found that the session reads.
func pairSessions(cache string, missed, found string, sessions ...string) {
	for _, s := range sessions {
		RecordSessionQuery(cache, qlT0, s, "search", "mcp", "agent", missed, 0, nil)
		RecordSessionQuery(cache, qlT0.Add(time.Minute), s, "search", "mcp", "agent", found, 1, []string{"N-0099"})
		RecordRead(cache, qlT0.Add(2*time.Minute), "N-0099", "mcp", "agent", s)
	}
}

// F-0603 crit. 4, 5: once an active glossary note forbids the missed word,
// the swap covers it: the pair leaves the report instead of asking for the
// word again.
func TestUsageSynonymPairsDropsAForbiddenWord(t *testing.T) {
	repo, cache := usageRepo(t), t.TempDir()
	now := time.Now().UTC()
	if err := store.SaveNote(repo, store.Note{ID: "N-0016", Title: "Câmbio", State: domain.NoteActive, Components: []string{"glossary"}, Forbid: []string{"exchange rate"}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	pairSessions(cache, "exchange rate ptax", "câmbio ptax", "a1", "a2")
	pairSessions(cache, "timezone", "fuso horário", "b1", "b2")
	got, err := Usage(repo, cache, qlT0.Add(time.Hour), 7)
	if err != nil {
		t.Fatal(err)
	}
	if p := got.Queries.SynonymPairs; len(p) != 1 || p[0].Missed != "timezone" {
		t.Fatalf("pairs = %+v, want only timezone → fuso horário", p)
	}
}

// F-0603 crit. 5; F-0590 crit. 6: each pair names the searches with no
// result it came from, as the no-result list shows them, so the screen drops
// their gap advice (write a note) for the synonym's.
func TestUsageSynonymPairsNameTheirMissedQueries(t *testing.T) {
	repo, cache := usageRepo(t), t.TempDir()
	pairSessions(cache, "Timezone  relatório", "fuso horário relatório", "a1")
	pairSessions(cache, "timezone relatório", "fuso horário relatório", "a2")
	pairSessions(cache, "timezone", "fuso horário", "a3")
	got, err := Usage(repo, cache, qlT0.Add(time.Hour), 7)
	if err != nil {
		t.Fatal(err)
	}
	p := got.Queries.SynonymPairs
	if len(p) != 1 || p[0].Count != 3 || !reflect.DeepEqual(p[0].Queries, []string{"timezone relatório", "timezone"}) {
		t.Fatalf("pairs = %+v, want one of 3 from \"timezone relatório\" and \"timezone\"", p)
	}
}
