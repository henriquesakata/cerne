package lint

import (
	"slices"
	"strings"
	"testing"
)

// baseFacts is a base "plat" with a copy, a base "far" without one.
func baseFacts(base, id string) BaseRef {
	switch {
	case base == "far":
		return BaseRef{Linked: true, Why: "this machine has no copy of it yet"}
	case base != "plat":
		return BaseRef{}
	}
	ref := BaseRef{Linked: true, Found: true, CopiedAt: "2026-12-28 10:00 UTC"}
	switch id {
	case "N-9001":
		ref.InForce, ref.Title, ref.State = true, "holds", "active"
	case "N-9002":
		ref.Title, ref.State, ref.Successor, ref.SuccessorTitle = "first try", "superseded", "plat:N-9001", "holds"
	case "N-9003":
		ref.Title, ref.State = "gone", "retired"
	case "F-9001":
		ref = BaseRef{Linked: true, Skipped: true}
	default:
		ref.Found = false
	}
	return ref
}

func baseRefs(t *testing.T, spec string) []Finding {
	t.Helper()
	all, err := RunBases(sameIDs(t, spec), 0, 0, 0, baseFacts, nil)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(f Finding) bool { return !strings.HasPrefix(f.Rule, "base-") })
}

func details(findings []Finding) (out []string) {
	for _, f := range findings {
		out = append(out, f.Rule+" "+f.Detail)
	}
	slices.Sort(out)
	return out
}

// F-0766 crit. 3
func TestBaseRefNotInForce(t *testing.T) {
	got := details(baseRefs(t, "plat:N-9001, [[plat:N-9002]] and plat:N-9002 again, plat:N-9003\n"))
	want := []string{
		`base-ref-not-in-force cites plat:N-9002 ("first try"), which is superseded in base plat — use plat:N-9001 ("holds")`,
		`base-ref-not-in-force cites plat:N-9003 ("gone"), which is retired in base plat — nothing in force replaces it`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
	for _, f := range baseRefs(t, "x\nplat:N-9002\n") {
		if f.Line != 2 || f.Entity != "F-0001" || f.File != "content/features/F-0001/spec.md" {
			t.Errorf("position: %+v", f)
		}
	}
}

// F-0766 crit. 4
func TestBaseRefNotFoundAndNotLinked(t *testing.T) {
	got := details(baseRefs(t, "plat:N-9999, other:N-9001, other:N-9002, plat:F-9001\n"))
	want := []string{
		"base-ref-not-found cites other:N-9001, other:N-9002: base other is not linked to this project ('cerne backend list' shows the linked ones; if other is no base, put a space after the colon)",
		"base-ref-not-found cites plat:N-9999: the id does not exist in base plat (copy from 2026-12-28 10:00 UTC)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
}

// F-0766 crit. 5
func TestBaseRefWithoutCopy(t *testing.T) {
	got := details(baseRefs(t, "far:N-9001, far:N-9999\n[[far:D-9001]]\n"))
	want := []string{"base-not-checked base far was not checked: this machine has no copy of it yet; nothing is said about the ids cited from it"}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
	if got := baseRefs(t, "no base cited, N-0001\n"); len(got) != 0 {
		t.Errorf("findings without a citation: %v", got)
	}
}

// F-0766 crit. 3, 4: today's markers clear them, with the full id; a fenced
// block is a transcript, not a citation.
func TestBaseRefMarkersAndFences(t *testing.T) {
	spec := "plat:N-9002 was the rule <!-- lint:ok-superseded plat:N-9002 -->\n" +
		"plat:N-9999 is an example <!-- lint:ok-broken-link plat:N-9999 -->\n" +
		"```\nplat:N-9003\n```\n"
	if got := baseRefs(t, spec); len(got) != 0 {
		t.Errorf("got %v", details(got))
	}
}

// F-0766 crit. 3: warnings never fail.
func TestBaseRefRulesAreAdvisory(t *testing.T) {
	for _, r := range []string{RuleBaseRefNotInForce, RuleBaseRefNotFound, RuleBaseNotChecked} {
		if !Advisory(r) || !slices.Contains(RuleOrder, r) || ownerRules[r] == "" {
			t.Errorf("%s: advisory, ordered and owned", r)
		}
	}
}
