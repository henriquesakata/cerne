package domain

import "testing"

// F-0764 crit. 3: the highlight of a snippet splits an id in places; the marks
// move outside the whole id, which then takes the base's name.
func TestQualifyMarkedIDs(t *testing.T) {
	for in, want := range map[string]string{
		"«read» N-«0002» before":            "«read» «plat:N-0002» before",
		"see «N»-0002.":                     "see «plat:N-0002».",
		"see «N-0002».":                     "see «plat:N-0002».",
		"«N»-«0002»":                        "«plat:N-0002»",
		"_N-0002_ and N-«0001».":            "_plat:N-0002_ and «plat:N-0001».",
		"«read N»-0002 now":                 "«read plat:N-0002» now",
		"N-«0002 before» it":                "«plat:N-0002 before» it",
		"«read» «N»-0002 «now»":             "«read» «plat:N-0002» «now»",
		"RB-«0003», F-«0007»/F-0008":        "«plat:RB-0003», «plat:F-0007»/plat:F-0008",
		"a « quoted » word and sha-«2024»":  "a « quoted » word and sha-«2024»",
		"«http»://x.example/N-«0001» stays": "«http»://x.example/«N-0001» stays",
	} {
		if got := QualifyMarkedIDs("plat", in); got != want {
			t.Errorf("QualifyMarkedIDs(%q) = %q, want %q", in, got, want)
		}
	}
}
