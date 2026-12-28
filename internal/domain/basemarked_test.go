package domain

import (
	"strings"
	"testing"
)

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
		"«http»://x.example/N-«0001» stays": "«http»://x.example/N-«0001» stays",
		// A chain of names is part of the id: the mark moves out of all of it.
		"follow ops:«N-0002» first": "follow «plat:ops:N-0002» first",
		"«ops»:N-0002":              "«plat:ops:N-0002»",
		// Not an id to name: the mark stays where it was.
		"docs/«N-0003» and docs/N-«0003»": "docs/«N-0003» and docs/N-«0003»",
		"plan-«2024» ahead":               "plan-«2024» ahead",
	} {
		if got := QualifyMarkedIDs("plat", in); got != want {
			t.Errorf("QualifyMarkedIDs(%q) = %q, want %q", in, got, want)
		}
	}
}

// F-0764 crit. 3: the marks change nothing of which ids are named: whatever is
// marked, the snippet without its marks is QualifyIDs of the text without them.
func TestQualifyMarkedIDsMatchesQualifyIDs(t *testing.T) {
	unmark := strings.NewReplacer("«", "", "»", "")
	for _, text := range []string{
		"follow ops:N-0002 first", "see a:b:RB-0003 and N-0001.", "docs/N-0003 or F-0007/F-0008/N-0001",
		"plan-2024 utf-8 sha-2024 xN-0001 N-0001x", "_N-0002_ (D-0001) \"H-0002\"", "http://x.example/N-0001 then n-0001", `{"a":"\nN-0001"}`,
	} {
		want := QualifyIDs("plat", text)
		// Every word, and every run of words, as one highlight.
		var starts, ends []int
		for i := range len(text) {
			if isWordRune(rune(text[i])) && (i == 0 || !isWordRune(rune(text[i-1]))) {
				starts = append(starts, i)
			}
			if isWordRune(rune(text[i])) && (i+1 == len(text) || !isWordRune(rune(text[i+1]))) {
				ends = append(ends, i+1)
			}
		}
		for _, s := range starts {
			for _, e := range ends {
				if e <= s {
					continue
				}
				marked := text[:s] + "«" + text[s:e] + "»" + text[e:]
				got := QualifyMarkedIDs("plat", marked)
				if unmark.Replace(got) != want || strings.Count(got, "«") != 1 || strings.Count(got, "»") != 1 {
					t.Errorf("QualifyMarkedIDs(%q) = %q, unmarked wants %q with one mark", marked, got, want)
				}
			}
		}
	}
}
