package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
)

// twoOfEach is a project with two features and two notes.
func twoOfEach(t *testing.T) (projDir string) {
	t.Helper()
	projDir, repoDir, _ := measuredProject(t)
	for i, title := range []string{"Feature A", "Feature B"} {
		id := newFeature(t, projDir, title, i+1)
		writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Problema de "+title+"."))
		writeDoc(t, repoDir, id, "plan.md", realDoc(id, "Plano de "+title+"."))
		commitBackend(t, repoDir) // the next write resets the clone
	}
	for _, title := range []string{"Nota A", "Nota B"} {
		mustCerne(t, "note", "new", title, "--file", noteFile(t))
	}
	return projDir
}

// alone is the output of each command line by itself, in order.
func alone(t *testing.T, lines ...[]string) string {
	t.Helper()
	var all strings.Builder
	for _, l := range lines {
		all.WriteString(mustCerne(t, l...))
	}
	return all.String()
}

// F-0805 crit. 9: several ids and several documents print, in the order asked,
// what each would print alone.
func TestShowTakesSeveral(t *testing.T) {
	twoOfEach(t)
	for _, c := range []struct {
		name  string
		many  []string
		alone [][]string
	}{
		{"ids", []string{"show", "n-0002", "F-0001"}, [][]string{{"show", "n-0002"}, {"show", "F-0001"}}},
		{"docs", []string{"show", "F-0001", "--doc", "plan,spec"}, [][]string{{"show", "F-0001", "--doc", "plan"}, {"show", "F-0001", "--doc", "spec"}}},
		{"ids and docs", []string{"show", "F-0002", "F-0001", "--doc", "spec,plan"}, [][]string{
			{"show", "F-0002", "--doc", "spec"}, {"show", "F-0002", "--doc", "plan"},
			{"show", "F-0001", "--doc", "spec"}, {"show", "F-0001", "--doc", "plan"}}},
		{"note show", []string{"note", "show", "N-0002", "N-0001"}, [][]string{{"note", "show", "N-0002"}, {"note", "show", "N-0001"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got, want := mustCerne(t, c.many...), alone(t, c.alone...); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// F-0805 crit. 9: one id that fails does not stop the others, and the command
// ends with an error naming it.
func TestShowOneFailureDoesNotStopTheOthers(t *testing.T) {
	twoOfEach(t)
	for _, c := range []struct {
		args        []string
		first, last []string
		bad         string
	}{
		{[]string{"show", "N-0001", "N-0099", "N-0002"}, []string{"show", "N-0001"}, []string{"show", "N-0002"}, "N-0099"},
		{[]string{"note", "show", "N-0001", "N-0099", "N-0002"}, []string{"note", "show", "N-0001"}, []string{"note", "show", "N-0002"}, "N-0099"},
		{[]string{"show", "F-0001", "--doc", "spec,result,plan"}, []string{"show", "F-0001", "--doc", "spec"}, []string{"show", "F-0001", "--doc", "plan"}, "F-0001 --doc result"},
	} {
		first, last := mustCerne(t, c.first...), mustCerne(t, c.last...)
		out, err := execCerne(t, c.args...)
		if err == nil || !strings.Contains(err.Error(), c.bad) {
			t.Errorf("%v: err = %v, want one naming %s", c.args, err, c.bad)
		} else if strings.Contains(err.Error(), c.bad+": "+c.bad+": ") {
			t.Errorf("%v: names it twice: %v", c.args, err)
		}
		if !strings.HasPrefix(out, first) || !strings.Contains(out, last) {
			t.Errorf("%v: the others did not come out:\n%s", c.args, out)
		}
	}
}

// F-0805 crit. 9: with several, --json is an array of the object each gives
// alone; with one it is that object, unchanged.
func TestShowSeveralAsJSON(t *testing.T) {
	twoOfEach(t)
	for _, cmd := range [][]string{{"show"}, {"note", "show"}} {
		one := mustCerne(t, append(cmd, "N-0001", "--json")...)
		if !strings.HasPrefix(one, "{") {
			t.Fatalf("%v: one id as JSON = %s", cmd, one)
		}
		two := mustCerne(t, append(cmd, "N-0001", "N-0002", "--json")...)
		var got []map[string]any
		if err := json.Unmarshal([]byte(two), &got); err != nil || len(got) != 2 {
			t.Fatalf("%v: two ids as JSON: %v\n%s", cmd, err, two)
		}
		var want map[string]any
		if err := json.Unmarshal([]byte(one), &want); err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(got[0])
		b, _ := json.Marshal(want)
		if string(a) != string(b) {
			t.Errorf("%v: first element = %s, want %s", cmd, a, b)
		}
		out, _, err := execRecorded(t, append(cmd, "N-0001", "N-0099", "--json")...)
		if err == nil || !strings.Contains(err.Error(), "N-0099") {
			t.Errorf("%v: the missing id is not named: %v", cmd, err)
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 {
			t.Errorf("%v: with a missing id: %v\n%s", cmd, err, out)
		}
	}
}

// F-0805 crit. 9: several cards cost no more git processes than the ceiling
// of one.
func TestShowSeveralStaysUnderTheCeiling(t *testing.T) {
	twoOfEach(t)
	gitback.ResetSyncMarks()
	if n := gitProcesses(t, func() { mustCerne(t, "show", "F-0001", "F-0002") }); n > 2 {
		t.Errorf("git processes = %d, want 2 at most", n)
	}
}
