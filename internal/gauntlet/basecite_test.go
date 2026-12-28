package gauntlet

import "testing"

// F-0766 crit. 1: a commit that names a base's card is not a commit of this one.
func TestCommitSubjectIgnoresBaseIDs(t *testing.T) {
	if citesID("fix: as plat:F-0001 asks", "F-0001") {
		t.Error("cites")
	}
	if got := otherFeatureID("feat(F-0002): as plat:F-0001 asks", "F-0002"); got != "" {
		t.Errorf("otherFeatureID = %q", got)
	}
}
