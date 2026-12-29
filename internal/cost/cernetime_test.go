package cost

import (
	"reflect"
	"testing"
)

// F-0781 crit. 7: the stamp carries the time and bytes, and the same reader
// takes a stamp from before them.
func TestStampCarriesCerneTime(t *testing.T) {
	r := stampReport("F-0001", cc(1, 0, 0, 0), 1)
	r.Cerne = &CerneUse{Calls: 3, Source: CerneUseLocal, Unmeasured: 1, Total: &CerneSpent{Millis: 40, Bytes: 900},
		ByCommand: map[string]CerneCommand{"show": {Calls: 2, CerneSpent: &CerneSpent{Millis: 40, Bytes: 900}}, "lint": {Calls: 1}}}
	old := stampReport("F-0002", cc(1, 0, 0, 0), 1)
	old.Cerne = &CerneUse{Calls: 3, Source: CerneUseLocal}
	repo := t.TempDir()
	writeResult(t, repo, "F-0001", mustStamp(t, resultDoc("F-0001"), r))
	writeResult(t, repo, "F-0002", mustStamp(t, resultDoc("F-0002"), old))
	for _, want := range []Report{r, old} {
		if got, ok := StampedReport(repo, want.ID); !ok || !reflect.DeepEqual(got.Cerne, want.Cerne) {
			t.Errorf("%s reads %+v, want %+v", want.ID, got.Cerne, want.Cerne)
		}
	}
}
