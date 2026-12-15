package lint

import (
	"strings"
	"testing"
	"time"
)

func ccDay(d int) time.Time { return time.Date(2027, 1, d, 12, 0, 0, 0, time.UTC) }

func ccNote(id string, created, errata, reviewed time.Time, paths ...string) CitedEntity {
	return CitedEntity{Kind: "note", ID: id, Paths: paths, Created: created, Errata: errata, Reviewed: reviewed}
}

func TestCitedCodeFindings(t *testing.T) {
	since := ccDay(1)
	changed := CodeChange{SHA: "abc1234def", At: ccDay(20), Exists: true}
	removed := CodeChange{SHA: "fed4321cba", At: ccDay(20), Exists: false}
	tests := []struct {
		name    string
		ent     CitedEntity
		changes map[string]CodeChange
		want    int
		in      []string
	}{
		// F-0619 crit. 2
		{"changed after creation", ccNote("N-1", ccDay(10), time.Time{}, time.Time{}, "a/b.go"), map[string]CodeChange{"a/b.go": changed}, 1,
			[]string{"N-1", "a/b.go", "2027-01-10", "2027-01-20", "abc1234", "cerne note errata N-1", "cerne note keep N-1", "cerne note supersede N-1"}},
		{"decision commands", CitedEntity{Kind: "decision", ID: "D-1", Paths: []string{"a/b.go"}, Created: ccDay(10)}, map[string]CodeChange{"a/b.go": changed}, 1,
			[]string{"cerne decision errata D-1", "cerne decision keep D-1", "cerne decision supersede D-1"}},
		// F-0619 crit. 3
		{"file removed", ccNote("N-1", ccDay(10), time.Time{}, time.Time{}, "a/b.go"), map[string]CodeChange{"a/b.go": removed}, 1, []string{"removed"}},
		{"no history: another project", ccNote("N-1", ccDay(10), time.Time{}, time.Time{}, "a/b.go"), map[string]CodeChange{}, 0, nil},
		{"untouched since the note", ccNote("N-1", ccDay(25), time.Time{}, time.Time{}, "a/b.go"), map[string]CodeChange{"a/b.go": changed}, 0, nil},
		// F-0619 crit. 4
		{"kept after the change", ccNote("N-1", ccDay(10), time.Time{}, ccDay(21), "a/b.go"), map[string]CodeChange{"a/b.go": changed}, 0, nil},
		{"errata after the change", ccNote("N-1", ccDay(10), ccDay(21), time.Time{}, "a/b.go"), map[string]CodeChange{"a/b.go": changed}, 0, nil},
		// F-0619 crit. 5
		{"change before the rule entered", ccNote("N-1", ccDay(-30), time.Time{}, time.Time{}, "a/b.go"), map[string]CodeChange{"a/b.go": {SHA: "abc1234def", At: ccDay(1).Add(-time.Hour), Exists: true}}, 0, nil},
		{"change after the rule entered", ccNote("N-1", ccDay(-30), time.Time{}, time.Time{}, "a/b.go"), map[string]CodeChange{"a/b.go": changed}, 1, []string{"2027-01-01"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CitedCodeFindings([]CitedEntity{tc.ent}, tc.changes, since)
			if len(got) != tc.want {
				t.Fatalf("findings = %+v, want %d", got, tc.want)
			}
			for _, s := range tc.in {
				if !strings.Contains(got[0].Detail, s) {
					t.Errorf("detail %q lacks %q", got[0].Detail, s)
				}
			}
			// F-0619 crit. 6
			for _, f := range got {
				if f.Rule != RuleCitedCodeChanged || Blocking(f) {
					t.Errorf("%+v must be advisory", f)
				}
			}
		})
	}
}
