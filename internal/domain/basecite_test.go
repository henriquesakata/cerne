package domain_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// citeTexts is the shared list: what is a base id and what stays this
// project's, for the reader, CitesBase and QualifyIDs alike.
var citeTexts = []struct {
	text  string
	bases []string // "base ID" of each base citation, in order
	local string   // the ids left to this project, space separated
}{
	{"see plat:N-0136", []string{"plat N-0136"}, ""},
	{"see [[plat:N-0136]] and N-0136", []string{"plat N-0136"}, "N-0136"},
	{"plat:n-0136, _plat:D-0002_", []string{"plat N-0136", "plat D-0002"}, ""},
	{"plat:ops:N-0001", []string{"plat ops:N-0001"}, ""},
	{"Ver:plat:N-0001", []string{"plat N-0001"}, ""},
	{"(plat:F-0001), http:N-0001", []string{"plat F-0001", "http N-0001"}, ""},
	{"a-b2:RB-0007", []string{"a-b2 RB-0007"}, ""},
	{"Ver:N-0136", nil, "N-0136"},
	{"regra: N-0136", nil, "N-0136"},
	{"(N-0136)", nil, "N-0136"},
	{"https://host/N-0136", nil, "N-0136"},
	{"docs/N-0136.md", nil, "N-0136"},
	{"wiki:N-0136 cerne:N-0137", nil, "N-0136 N-0137"},
	{"nada aqui", nil, ""},
}

// F-0766 crit. 1
func TestBaseCitationsAndLocalIDs(t *testing.T) {
	ids := regexp.MustCompile(`(?i)\b(?:RB|[FDN])-[0-9]{4}`)
	for _, c := range citeTexts {
		var got []string
		for _, b := range domain.BaseCitations(c.text) {
			got = append(got, b.Base+" "+b.ID)
			if !strings.Contains(c.text[b.Start:b.End], ":") {
				t.Errorf("%q: span %q", c.text, c.text[b.Start:b.End])
			}
		}
		if !slices.Equal(got, c.bases) {
			t.Errorf("BaseCitations(%q) = %v, want %v", c.text, got, c.bases)
		}
		masked := domain.WithoutBaseIDs(c.text)
		if len(masked) != len(c.text) {
			t.Errorf("WithoutBaseIDs(%q) changed the length: %q", c.text, masked)
		}
		if got := strings.Join(ids.FindAllString(masked, -1), " "); got != c.local {
			t.Errorf("local ids of %q = %q, want %q", c.text, got, c.local)
		}
	}
}

// F-0766 crit. 1
func TestBaseCitationsAgreeWithCitesBaseAndQualifyIDs(t *testing.T) {
	for _, c := range citeTexts {
		cited := map[string]bool{}
		for _, b := range domain.BaseCitations(c.text) {
			cited[b.Base] = true
		}
		for _, name := range []string{"plat", "ops", "http", "a-b2", "wiki", "cerne", "er"} {
			if got := domain.CitesBase(name, c.text); got != cited[name] {
				t.Errorf("CitesBase(%q, %q) = %v, reader says %v", name, c.text, got, cited[name])
			}
		}
	}
	// Every id QualifyIDs names is a base id to the reader.
	out := domain.QualifyIDs("plat", "N-0001, (D-0002) and F-0001/F-0002; [[RB-0003]] _N-0004_")
	if got := len(domain.BaseCitations(out)); got != 6 {
		t.Errorf("reader sees %d base ids in %q, want 6", got, out)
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
