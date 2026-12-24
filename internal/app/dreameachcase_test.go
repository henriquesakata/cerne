package app

import (
	"encoding/json"
	"strings"
	"testing"
)

const eachCondition = "The release train or a hotfix, as N-0001 says."

// eachSide is side with its own text for the answer "each in its case".
func eachSide(id, quote, other, own string) map[string]any {
	s := side(id, quote, other)
	s["own"] = map[string]any{"text": own, "gist": "Deploy day by case.", "removed": []string{"the absolute rule"}}
	return s
}

func eachRaw(t *testing.T, condition string, sides ...map[string]any) string {
	t.Helper()
	var list []map[string]any
	if err := json.Unmarshal([]byte(conflictRaw(t, sides...)), &list); err != nil {
		t.Fatal(err)
	}
	list[0]["condition"] = condition
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// F-0740 crit. 2, 3, 4: the field is optional and all or nothing, and what goes
// into a note passes the rules of the text that replaces a losing one.
func TestFilterDreamNotes_ConflictEachInItsCase(t *testing.T) {
	repo, proj, _, pass := conflictFixture(t)
	n1 := eachSide("N-0001", conflictN1, "Say Tuesdays there.", "Trains go out on Tuesdays.")
	n2 := eachSide("N-0002", conflictN2, "Say any day there.", "A hotfix goes out any day.")
	dec := eachSide("D-0001", conflictD, "Say Mondays there.", "Mondays are frozen for trains.")

	kept, dropped := triggerFilter(t, repo, proj, pass, nil, eachRaw(t, eachCondition, n1, n2))
	if len(kept) != 1 {
		t.Fatalf("%v", dropped)
	}
	p := kept[0]
	if p.When != eachCondition || p.Sides[0].Own == nil || p.Sides[1].Own == nil || p.Sides[0].Own.Text != "Trains go out on Tuesdays." ||
		p.Sides[1].Own.Gist != "Deploy day by case." || len(p.Sides[1].Own.Removed) != 1 || p.Sides[0].Other != "Say Tuesdays there." {
		t.Errorf("kept %+v", p)
	}
	kept, _ = triggerFilter(t, repo, proj, pass, nil, eachRaw(t, eachCondition, n1, dec))
	if len(kept) != 1 || kept[0].When == "" || kept[0].Sides[1].Own == nil || kept[0].Sides[1].Own.Text != "Mondays are frozen for trains." {
		t.Errorf("note and decision: %+v", kept)
	}

	own := func(s map[string]any, k string, v any) map[string]any {
		out, inner := map[string]any{}, map[string]any{}
		for key, val := range s {
			out[key] = val
		}
		for key, val := range s["own"].(map[string]any) {
			inner[key] = val
		}
		inner[k] = v
		out["own"] = inner
		return out
	}
	without := side("N-0002", conflictN2, "Say any day there.")
	for _, c := range []struct {
		name, condition string
		sides           []map[string]any
	}{
		{"no field at all", "", []map[string]any{side("N-0001", conflictN1, "Say Tuesdays there."), without}},
		{"no condition", " ", []map[string]any{n1, n2}},
		{"one side without its text", eachCondition, []map[string]any{n1, without}},
		{"empty text", eachCondition, []map[string]any{n1, own(n2, "text", " ")}},
		{"no gist", eachCondition, []map[string]any{n1, own(n2, "gist", "")}},
		{"no removed list", eachCondition, []map[string]any{own(n1, "removed", nil), n2}},
		{"secret condition", "password = hunter2hunter2", []map[string]any{n1, n2}},
		{"secret text", eachCondition, []map[string]any{n1, own(n2, "text", "password = hunter2hunter2")}},
		{"secret gist", eachCondition, []map[string]any{own(n1, "gist", "token = hunter2hunter2"), n2}},
		{"secret line of a decision", eachCondition, []map[string]any{n1, own(dec, "text", "password = hunter2hunter2")}},
	} {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, eachRaw(t, c.condition, c.sides...))
		if len(kept) != 1 {
			t.Errorf("%s: the contradiction was dropped: %v", c.name, dropped)
			continue
		}
		p := kept[0]
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if p.When != "" || p.Sides[0].Own != nil || p.Sides[1].Own != nil || p.Sides[0].Other == "" || p.Sides[1].Other == "" ||
			strings.Contains(string(data), "hunter2") || strings.Contains(string(data), `"own"`) {
			t.Errorf("%s: %s", c.name, data)
		}
	}
}
