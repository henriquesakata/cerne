package lint

import (
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// The entry a start event carries when [gates] plan let the card start with no
// plan (F-0797).
const (
	StartPlanKey    = "plan"
	StartPlanWaived = "waived"
)

// PlanWaived reports that card id owes no plan (F-0779, F-0797): it is light,
// or [gates] plan frees it. A card past its start follows what the last start
// recorded, never the key.
func PlanWaived(repoDir, id string, gates project.GatesConfig) bool {
	if LightCard(repoDir, id) {
		return true
	}
	f, err := store.LoadFeature(repoDir, id)
	if err == nil && f.State != domain.StateCandidate && f.State != domain.StateApproved {
		starts, err := startsWithoutPlan(repoDir)
		return err == nil && starts[id]
	}
	return PlanKeyWaives(repoDir, id, acceptedSpec(repoDir, id), gates)
}

// PlanKeyWaives reports that [gates] plan = "advanced" frees card id, whose
// spec is given, from a plan: a standard one that is no epic.
func PlanKeyWaives(repoDir, id string, spec []byte, gates project.GatesConfig) bool {
	if level, _ := doccheck.SpecLevel(spec); level != "padrão" || !gates.PlanOnlyAdvanced() || !domain.NeedsPlan(id, false) {
		return false
	}
	all, err := store.LoadAllFeatures(repoDir)
	return err == nil && !IsEpic(id, all)
}

// startsWithoutPlan lists the cards whose last recorded start waived the plan.
func startsWithoutPlan(repoDir string) (map[string]bool, error) {
	events, err := store.ReadEventsOfType(repoDir, "feature.started")
	if err != nil {
		return nil, err
	}
	last := map[string]domain.Event{}
	for _, ev := range events {
		if !ev.At.Before(last[ev.EntityID].At) {
			last[ev.EntityID] = ev
		}
	}
	waived := map[string]bool{}
	for id, ev := range last {
		waived[id] = ev.Payload[StartPlanKey] == StartPlanWaived
	}
	return waived, nil
}
