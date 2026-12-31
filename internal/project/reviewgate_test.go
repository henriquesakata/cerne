package project

import (
	"os"
	"path/filepath"
	"testing"
)

// F-0810 crit. 1: absent or empty is review; only a literal keeps another
// value, anything else is human.
func TestApproveGateDefaultsToReview(t *testing.T) {
	for in, want := range map[string]string{
		"": GateReview, "review": GateReview, "human": GateHuman, "auto": GateAuto, "tracker": GateTracker,
		"Review": GateHuman, "reviews": GateHuman, "off": GateHuman,
	} {
		if got := (GatesConfig{Approve: in}).ApproveGate(); got != want {
			t.Errorf("approve %q = %q, want %q", in, got, want)
		}
	}
	if got := (GatesConfig{Accept: "review"}).AcceptGate(); got != GateHuman {
		t.Errorf("accept = review resolves to %q", got)
	}
}

// F-0810 crit. 1: the screen shows what is read: human under an unknown value
// or an unreadable .cernerc, review when the key is absent or empty.
func TestSettingsViewOfGatesApprove(t *testing.T) {
	for body, want := range map[string]string{
		"":                               GateReview,
		"[gates]\napprove = \"\"\n":      GateReview,
		"[gates]\napprove = \"nope\"\n":  GateHuman,
		"[gates]\napprove = 1\n":         GateHuman,
		"[gates\n":                       GateHuman,
		"[gates]\napprove = \"human\"\n": GateHuman,
	} {
		t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte("name = \"x\"\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, s := range ResolveSettings(dir).Settings {
			if s.ID == "gates.approve" && s.Value != want {
				t.Errorf("%q shows %v, want %s", body, s.Value, want)
			}
		}
	}
}
