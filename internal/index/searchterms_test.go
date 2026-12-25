package index

import (
	"slices"
	"testing"
)

// F-0742 crit. 1: auxiliary verbs, pronouns and negation are not terms of a
// search, in Portuguese and English.
func TestSearchDropsFunctionWords(t *testing.T) {
	db := seedBroad(t, "they can not", "two agents change the screen", "eles não podem mais")
	for _, q := range []string{"can two agents change the UI", "eles não podem two agents change"} {
		rs, _, err := SearchEntities(db, q, 10)
		if err != nil {
			t.Fatal(err)
		}
		if got := entityIDs(rs); !slices.Equal(got, []string{"F-0002"}) {
			t.Errorf("SearchEntities(%q) = %v, want [F-0002]", q, got)
		}
	}
	// One term left after the cut: the list still broadens on it.
	rs, _, err := SearchEntities(db, "can agents", 10)
	if err != nil || !slices.Equal(entityIDs(rs), []string{"F-0002"}) {
		t.Errorf(`"can agents" = %v, %v; want [F-0002]`, entityIDs(rs), err)
	}
}

// F-0742 crit. 1: a query made only of those words keeps its terms.
func TestSearchOnlyFunctionWords(t *testing.T) {
	db := seedBroad(t, "they can", "two agents")
	rs, _, err := SearchEntities(db, "does they can", 10)
	if err != nil || !slices.Equal(entityIDs(rs), []string{"F-0001"}) {
		t.Fatalf("= %v, %v; want [F-0001]", entityIDs(rs), err)
	}
}

// F-0742 crit. 1: cerne guide, cerne ask and the context ring read the old
// list.
func TestSearchStopwordsStayOutOfGuideAskAndContext(t *testing.T) {
	var words []string
	for _, term := range Terms("can we not change") {
		words = append(words, term.Word)
	}
	if !slices.Equal(words, []string{"can", "not", "change"}) || IsStopword("can") {
		t.Errorf("Terms = %v, IsStopword(can) = %v", words, IsStopword("can"))
	}
	if got := Keywords("can we change"); got != `"can" OR "change"` {
		t.Errorf("Keywords = %s", got)
	}
	db := seedBroad(t, "they can not", "two agents change the screen")
	rs, err := RankEntities(db, "can two agents change", 10)
	if err != nil || !slices.Equal(entityIDs(rs), []string{"F-0002", "F-0001"}) {
		t.Errorf("RankEntities = %v, %v; want [F-0002 F-0001]", entityIDs(rs), err)
	}
}
