package domain_test

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

type citeText struct {
	Text  string   `json:"text"`
	Cites []string `json:"cites"` // "base ID" of each base citation, in order
	Local string   `json:"local"` // the ids left to this project, space separated
}

// citeTable is testdata/basecites.json, which ui/src/baseIds.test.tsx reads
// too: what is a base id and what stays this project's.
func citeTable(t *testing.T) (table struct {
	Reserved []string   `json:"reserved"`
	Texts    []citeText `json:"texts"`
}) {
	t.Helper()
	data, err := os.ReadFile("testdata/basecites.json")
	if err == nil {
		err = json.Unmarshal(data, &table)
	}
	if err != nil {
		t.Fatal(err)
	}
	return table
}

// F-0766 crit. 1
func TestBaseCitationsAndLocalIDs(t *testing.T) {
	ids := regexp.MustCompile(`(?i)\b(?:RB|[FDN])-[0-9]{4}`)
	for _, c := range citeTable(t).Texts {
		var got []string
		for _, b := range domain.BaseCitations(c.Text) {
			got = append(got, b.Base+" "+b.ID)
			if !strings.Contains(c.Text[b.Start:b.End], ":") {
				t.Errorf("%q: span %q", c.Text, c.Text[b.Start:b.End])
			}
		}
		if !slices.Equal(got, c.Cites) {
			t.Errorf("BaseCitations(%q) = %v, want %v", c.Text, got, c.Cites)
		}
		masked := domain.WithoutBaseIDs(c.Text)
		if len(masked) != len(c.Text) {
			t.Errorf("WithoutBaseIDs(%q) changed the length: %q", c.Text, masked)
		}
		if got := strings.Join(ids.FindAllString(masked, -1), " "); got != c.Local {
			t.Errorf("local ids of %q = %q, want %q", c.Text, got, c.Local)
		}
	}
}

// F-0766 crit. 1
func TestBaseCitationsAgreeWithCitesBaseAndQualifyIDs(t *testing.T) {
	for _, c := range citeTable(t).Texts {
		cited := map[string]bool{}
		for _, b := range domain.BaseCitations(c.Text) {
			cited[b.Base] = true
		}
		for _, name := range []string{"plat", "ops", "http", "a-b2", "wiki", "cerne", "er", "o", "s", "id"} {
			if got := domain.CitesBase(name, c.Text); got != cited[name] {
				t.Errorf("CitesBase(%q, %q) = %v, reader says %v", name, c.Text, got, cited[name])
			}
		}
	}
	// Every id QualifyIDs names is a base id to the reader.
	out := domain.QualifyIDs("plat", "N-0001, (D-0002) and F-0001/F-0002; [[RB-0003]] _N-0004_")
	if got := len(domain.BaseCitations(out)); got != 6 {
		t.Errorf("reader sees %d base ids in %q, want 6", got, out)
	}
}

// F-0766 crit. 1: an accented word or an escape is never split by the name a
// base document's id gets.
func TestQualifyIDsKeepsWordsAndEscapesWhole(t *testing.T) {
	for in, want := range map[string]string{
		"Decisão:D-0004":  "Decisão:D-0004",
		"N-0001é éN-0002": "N-0001é éN-0002",
		`x\nops:N-0001`:   `x\nbase:ops:N-0001`,
		`x\nN-0001`:       `x\nbase:N-0001`,
	} {
		if got := domain.QualifyIDs("base", in); got != want {
			t.Errorf("QualifyIDs(%q) = %q, want %q", in, got, want)
		}
	}
}

// F-0766 crit. 1: the reserved names are the table's, no more and no less, and
// the UI compares its list with the same.
func TestReservedBaseNames(t *testing.T) {
	want := citeTable(t).Reserved
	if got := domain.ReservedBaseNames; !slices.Equal(got, want) {
		t.Errorf("reserved names = %v, want %v", got, want)
	}
}

// F-0766 crit. 1
func TestReplaceLocalIDs(t *testing.T) {
	rx := regexp.MustCompile(`\bN-[0-9]+\b`)
	got := domain.ReplaceLocalIDs(rx, "N-0001 plat:N-0001 Ver:N-0001", func(string) string { return "N-0002" })
	if want := "N-0002 plat:N-0001 Ver:N-0002"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
