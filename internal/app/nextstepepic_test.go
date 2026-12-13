package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// An implemented epic (an E- id, or a feature with children) owes no
// delivery PR, and under the merge or risk gate it waits on the human accept;
// a feature and a task owe the link as before.
// F-0598 crit. 7, 8
func TestNextStepEpicOwesNoPR(t *testing.T) {
	cases := []struct {
		gate, id string
		actor    string
		command  string
		stepHas  string
	}{
		{"", "E-0001", ActorHuman, "", "a human runs 'cerne feature accept E-0001'"},
		{"merge", "E-0001", ActorHuman, "", "a human runs 'cerne feature accept E-0001'"},
		{"risk", "E-0001", ActorHuman, "", "a human runs 'cerne feature accept E-0001'"},
		{"merge", "F-0005", ActorHuman, "", "a human runs 'cerne feature accept F-0005'"}, // a feature with children
		{"", "F-0003", ActorAgent, "cerne feature deliver F-0003 --mr <url>", "finish the delivery"},
		{"", "T-0004", ActorAgent, "cerne feature deliver T-0004 --mr <url>", "finish the delivery"},
		{"merge", "F-0003", ActorAgent, "cerne feature deliver F-0003 --mr <url>", "finish the delivery"},
	}
	for _, tc := range cases {
		t.Run(tc.gate+" "+tc.id, func(t *testing.T) {
			proj, repo := nextStepRepo(t)
			if tc.gate != "" {
				if err := os.WriteFile(filepath.Join(proj, ".cernerc"), []byte("project_id = \"demo\"\nbackend = \"b\"\n\n[gates]\naccept = \""+tc.gate+"\"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for _, f := range []store.Feature{
				{ID: "E-0001", State: domain.StateImplemented},
				{ID: "F-0002", Parent: "E-0001", State: domain.StateDone},
				{ID: "F-0003", State: domain.StateImplemented},
				{ID: "T-0004", Parent: "E-0001", State: domain.StateImplemented},
				{ID: "F-0005", State: domain.StateImplemented},
				{ID: "F-0006", Parent: "F-0005", State: domain.StateDone},
			} {
				f.Title = "t"
				if err := store.SaveFeature(repo, f); err != nil {
					t.Fatal(err)
				}
			}
			got, err := NextStep(repo, proj, tc.id)
			if err != nil {
				t.Fatal(err)
			}
			if got.Actor != tc.actor || got.Command != tc.command || !strings.Contains(got.Step, tc.stepHas) {
				t.Errorf("NextStep = %+v; want actor %q command %q step with %q", got, tc.actor, tc.command, tc.stepHas)
			}
			if strings.Contains(strings.Join(got.Commands, ";"), "deliver") != strings.Contains(tc.command, "deliver") {
				t.Errorf("commands = %v", got.Commands)
			}
		})
	}
	if owed := DeliveryOwed(store.Feature{ID: "E-0001"}, true); owed != "" {
		t.Errorf("DeliveryOwed(epic) = %q, want nothing", owed)
	}
	if owed := DeliveryOwed(store.Feature{ID: "F-0003"}, false); owed != "cerne feature deliver F-0003 --mr <url>" {
		t.Errorf("DeliveryOwed(feature) = %q", owed)
	}
}
