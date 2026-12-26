package index

import (
	"slices"
	"testing"
)

// F-0750 crit. 5: the punctuation of a plain sentence changes no search; a
// colon is syntax only after a column of the index.
func TestPlainPunctuationIsNotSyntax(t *testing.T) {
	db := seedNotes(t,
		"o gauntlet das sessões que o pedido do body precisa ter",
		"gauntlet sessões: o pedido do body precisa de um gabarito",
		"moeda do boleto")
	for _, c := range []struct{ marked, plain string }{
		{"gauntlet sessões: o pedido precisa", "gauntlet sessões o pedido precisa"},
		{"gauntlet (sessões) pedido?", "gauntlet sessões pedido"},
		{"gauntlet, sessões; pedido!", "gauntlet sessões pedido"},
		{"gauntlet + sessões ^ pedido", "gauntlet sessões pedido"},
		{"gauntlet — pedido *", "gauntlet pedido"},
		{`gauntlet pedido"`, "gauntlet pedido"},
		// A mark no FTS5 word takes: the query could never run as written.
		{"Body: gauntlet pedido?", "body gauntlet pedido"},
		{`o "gauntlet" do pedido?`, "o gauntlet do pedido"},
	} {
		if UsesFTSSyntax(c.marked) {
			t.Errorf("UsesFTSSyntax(%q) = true", c.marked)
		}
		got, _, err := SearchEntities(db, c.marked, 5)
		want, _, err2 := SearchEntities(db, c.plain, 5)
		if err != nil || err2 != nil || len(want) != 2 || !slices.Equal(entityIDs(got), entityIDs(want)) || got[0].Partial != want[0].Partial {
			t.Errorf("SearchEntities(%q) = %v, %v; without the marks %v", c.marked, entityIDs(got), err, entityIDs(want))
		}
		if got, want := current(t, db, c.marked), current(t, db, c.plain); !slices.Equal(got, want) {
			t.Errorf("SearchCurrent(%q) = %v; without the marks %v", c.marked, got, want)
		}
		docs, _, err := SearchBroad(db, c.marked, 5)
		if err != nil || len(docs) != 2 {
			t.Errorf("SearchBroad(%q) = %d documents, %v", c.marked, len(docs), err)
		}
	}
	// A word with a mark inside stays together, and no longer ties the whole
	// sentence into one phrase.
	if got, _, err := SearchEntities(db, "pedido web/dist gauntlet", 5); err != nil || len(got) != 2 {
		t.Errorf("a word with a slash = %v, %v", entityIDs(got), err)
	}
	// Nothing but marks is no match, and no error.
	if got, _, err := SearchEntities(db, "?! ()", 5); err != nil || len(got) != 0 {
		t.Errorf("only marks = %v, %v", entityIDs(got), err)
	}
}

// F-0750 crit. 6: a real technical query runs as written.
func TestFTSSyntaxStillRuns(t *testing.T) {
	db := seedNotes(t, "o gauntlet das sessões", "sessões do gauntlet", "boleto e moeda")
	for q, want := range map[string]int{
		`"gauntlet das sessões"`: 1,
		"boleto OR gauntlet":     3,
		"boleto AND moeda":       1,
		"sessões NOT das":        1,
		"gaunt*":                 2,
		"body:boleto":            1,
		"Body:boleto":            1,
		`"web/dist?" OR boleto`:  1,
		"body: (boleto OR nada)": 1,
		"{title body} : boleto":  1,
	} {
		if !UsesFTSSyntax(q) {
			t.Errorf("UsesFTSSyntax(%q) = false", q)
		}
		if got, _, err := SearchEntities(db, q, 5); err != nil || len(got) != want {
			t.Errorf("SearchEntities(%q) = %v, %v; want %d", q, entityIDs(got), err, want)
		}
	}
}
