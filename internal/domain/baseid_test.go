package domain

import "testing"

// F-0763 crit. 6, 15: the id of a linked base splits in the base's name and
// the id, upper-cased; anything else does not split.
func TestSplitQualifiedID(t *testing.T) {
	for in, want := range map[string][2]string{
		"plat:N-0136":       {"plat", "N-0136"},
		"Plat:n-0136":       {"plat", "N-0136"},
		" b-2:RB-0001 ":     {"b-2", "RB-0001"},
		"plat:outra:N-0001": {"plat", "outra:N-0001"},
	} {
		base, id, ok := SplitQualifiedID(in)
		if !ok || base != want[0] || id != want[1] {
			t.Errorf("SplitQualifiedID(%q) = %q, %q, %v; want %q", in, base, id, ok, want)
		}
	}
	for _, in := range []string{"N-0136", "wiki:lessons/ui", "plat:AUTH-1234", "plat:N-12", "1p:N-0001", "plat: N-0001", "see plat:N-0001", "plat:N-0001, and more"} {
		if _, _, ok := SplitQualifiedID(in); ok {
			t.Errorf("SplitQualifiedID(%q) = ok, want not an id of a base", in)
		}
	}
}

// F-0763 crit. 8: every id that leaves a base carries its name, so a copied id
// opens the right document.
func TestQualifyIDs(t *testing.T) {
	for in, want := range map[string]string{
		"N-0001  note  [active]":                              "plat:N-0001  note  [active]",
		"superseded by: N-0002":                               "superseded by: plat:N-0002",
		"see [[N-0001|the text]] and (RB-0002).":              "see [[plat:N-0001|the text]] and (plat:RB-0002).",
		"```\ncerne show D-0003 --rev 1\n```":                 "```\ncerne show plat:D-0003 --rev 1\n```",
		"F-0001/F-0002/F-0003":                                "plat:F-0001/plat:F-0002/plat:F-0003",
		"https://h/x/N-0001 and N-0002":                       "https://h/x/N-0001 and plat:N-0002",
		"https://h/x?id=N-0001":                               "https://h/x?id=N-0001",
		"content/notes/N-0001.md":                             "content/notes/N-0001.md",
		"lower n-0001 too":                                    "lower plat:n-0001 too",
		"_N-0001_ and __RB-0002__.":                           "_plat:N-0001_ and __plat:RB-0002__.",
		"foo_N-0001 N-0001_foo a__N-0002":                     "foo_N-0001 N-0001_foo a__N-0002",
		"outra:N-0001 and plat:N-0002":                        "plat:outra:N-0001 and plat:plat:N-0002",
		"AUTH-1234, XF-0001, F-0001x, N-12":                   "AUTH-1234, XF-0001, F-0001x, N-12",
		"HO-0001 CV-0002 Q-0003 H-0004":                       "plat:HO-0001 plat:CV-0002 plat:Q-0003 plat:H-0004",
		`{"id":"N-0001","body":"a\nN-0002\tN-0003 > N-0004"}`: `{"id":"plat:N-0001","body":"a\nplat:N-0002\tplat:N-0003 > plat:N-0004"}`,
		`"see https://h/p\nN-0001"`:                           `"see https://h/p\nplat:N-0001"`,
	} {
		if got := QualifyIDs("plat", in); got != want {
			t.Errorf("QualifyIDs(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// F-0763 crit. 15: a value that is an id of a base, alone or in a list of ids,
// is told apart from text that only cites one.
func TestBaseIDArgument(t *testing.T) {
	for _, v := range []string{"plat:N-0001", "N-0002,plat:N-0001", "F-0001, plat:N-0001", "plat:N-0001:complements"} {
		if base, id, ok := BaseIDArgument(v); !ok || base != "plat" || id != "N-0001" {
			t.Errorf("BaseIDArgument(%q) = %q, %q, %v", v, base, id, ok)
		}
	}
	for _, v := range []string{"N-0001", "N-0001,N-0002", "plat:N-0001 also applies", "plat:N-0001, and more", "Q-0001:complements", "wiki:lessons/ui", ""} {
		if _, _, ok := BaseIDArgument(v); ok {
			t.Errorf("BaseIDArgument(%q) = ok", v)
		}
	}
}

// F-0763 crit. 3: a document cites a base when it names one of its ids.
func TestCitesBase(t *testing.T) {
	for _, text := range []string{"see plat:N-0001.", "_plat:N-0001_", "[[plat:RB-0001|x]]"} {
		if !CitesBase("plat", text) {
			t.Errorf("CitesBase(%q) = false", text)
		}
	}
	for _, text := range []string{"see N-0001", "foo_plat:N-0001", "splat:N-0001", "outra:plat:N-0001", "plat: N-0001"} {
		if CitesBase("plat", text) {
			t.Errorf("CitesBase(%q) = true", text)
		}
	}
}
