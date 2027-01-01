package lint

import (
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const criticOnlySpec = "# s\n\n## Verificação\n\nBarra: só o crítico (regra de gate)\n"

// criticPass is a readable recorded pass of id.
func criticPass(id string) domain.Event {
	return domain.NewEvent(id, domain.EventCriticPass, map[string]string{"pass": "1", "majors": "0", "fixed": "[]", "refuted": "[]", "limits": "[]"}, "test")
}

type specced struct {
	f    store.Feature
	spec string
}

// criticOnlyBackend saves the features with their specs, the passes in the
// event log and result as every feature's result.md.
func criticOnlyBackend(t *testing.T, result string, cards []specced, events ...domain.Event) (string, []store.Feature) {
	t.Helper()
	dir := t.TempDir()
	var features []store.Feature
	for _, c := range cards {
		f, spec := c.f, c.spec
		if err := store.SaveFeature(dir, f); err != nil {
			t.Fatal(err)
		}
		writeDoc(t, dir, "content/features/"+f.ID+"/spec.md", spec)
		writeDoc(t, dir, "content/features/"+f.ID+"/result.md", result)
		features = append(features, f)
	}
	for _, ev := range events {
		if err := store.AppendEvent(dir, ev); err != nil {
			t.Fatal(err)
		}
	}
	return dir, features
}

// F-0772 crit. 2, 3
func TestCriticOnlyBarIsProvedByARecordedPass(t *testing.T) {
	const noSection = "## Resultado\n\nfeito\n"
	const handWritten = noSection + "\n## Gauntlet\n\nAchados do crítico: 0 majors em 1 passada\n"
	const barCopied = noSection + "\n## Gauntlet\n\nBarra: só o crítico (regra de gate)\n"
	const wonRound = noSection + "\n## Gauntlet\n\nBarra: x\nRodada 1 — vitória: \"o nosso\"\n"
	unreadable := criticPass("F-0001")
	unreadable.Payload = map[string]string{"pass": "1", "majors": "x"}
	for _, tc := range []struct {
		name, result string
		events       []domain.Event
		refused      bool
	}{
		{"pass, no section", noSection, []domain.Event{criticPass("F-0001")}, false},
		{"pass, readable beside an unreadable one", noSection, []domain.Event{unreadable, criticPass("F-0001")}, false},
		{"no pass", noSection, nil, true},
		{"critic line written by hand", handWritten, nil, true},
		{"bar line copied into the result", barCopied, nil, true},
		{"a won round", wonRound, nil, true},
		{"unreadable event", noSection, []domain.Event{unreadable}, true},
		{"another card's pass", noSection, []domain.Event{criticPass("F-0002")}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := store.Feature{ID: "F-0001", Title: "t", State: domain.StateImplemented}
			dir, features := criticOnlyBackend(t, tc.result, []specced{{f, criticOnlySpec}}, tc.events...)
			done := []domain.Event{{EntityID: f.ID, Type: "feature.completed", At: resultGauntletSince.Add(time.Hour)}}
			lintFound := resultGauntletFindings(nil, dir, features, append(done, tc.events...))
			gate := cardGauntletFinding(nil, dir, f, features, tc.events, false)
			checked := CheckResult(dir, f)
			for name, got := range map[string][]Finding{"lint": lintFound, "complete": gate, "CheckResult": checked} {
				if !tc.refused {
					if len(got) != 0 {
						t.Errorf("%s = %+v, want none", name, got)
					}
					continue
				}
				if len(got) != 1 || got[0].Rule != RuleResultMissingGauntlet ||
					!strings.Contains(got[0].Detail, "cerne gauntlet critic F-0001 --pass 1 --majors <n> --minors <n>") {
					t.Errorf("%s = %+v, want one finding naming the command", name, got)
				}
			}
		})
	}
}

// A task inheriting from a critic-only parent owes nothing of its own; the
// parent is charged its pass. A task with its own critic-only bar is charged
// its own.
// F-0772 crit. 4
func TestCriticOnlyBarAndTasks(t *testing.T) {
	parent := store.Feature{ID: "E-0001", Title: "p", State: domain.StateImplemented}
	task := store.Feature{ID: "T-0001", Title: "t", Parent: "E-0001", State: domain.StateImplemented}
	const inherited = "# s\n\nBarra: herdada de E-0001\n"
	const named = "# s\n\nBarra: referência nomeada — docs/x.md\n"
	for _, tc := range []struct {
		name, parentSpec, taskSpec string
		events                     []domain.Event
		parentRefused, taskRefused bool
	}{
		{"inherited, parent with the pass", criticOnlySpec, inherited, []domain.Event{criticPass("E-0001")}, false, false},
		{"inherited, parent without the pass", criticOnlySpec, inherited, []domain.Event{criticPass("T-0001")}, true, false},
		{"own bar, with the pass", named, criticOnlySpec, []domain.Event{criticPass("T-0001")}, true, false},
		{"own bar, without the pass", named, criticOnlySpec, []domain.Event{criticPass("E-0001")}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, features := criticOnlyBackend(t, "## Resultado\n\nfeito\n", []specced{{parent, tc.parentSpec}, {task, tc.taskSpec}}, tc.events...)
			if got := cardGauntletFinding(nil, dir, parent, features, tc.events, false); (len(got) == 1) != tc.parentRefused {
				t.Errorf("parent = %+v, refused want %v", got, tc.parentRefused)
			}
			if got := cardGauntletFinding(nil, dir, task, features, tc.events, false); (len(got) == 1) != tc.taskRefused {
				t.Errorf("task = %+v, refused want %v", got, tc.taskRefused)
			}
		})
	}
}
