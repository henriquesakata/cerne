package app

import (
	"context"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/forge"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0506 crit. 4: --merged with the id of a done card says it was already
// done, as a success, and never asks the forge.
func TestAcceptMergedByIDAlreadyDone(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCards(t, repoDir, store.Feature{ID: "F-0001", State: domain.StateDone, DeliveryMRURL: prURL("1")})
	f := &fakeForge{pr: mergedPR}
	useFakeForge(t, f)

	checks, err := AcceptMerged(repoDir, projDir, mergeCfg(), []string{"F-0001"})
	if err != nil {
		t.Fatalf("AcceptMerged: %v", err)
	}
	if len(checks) != 1 || !checks[0].Accepted || checks[0].Line != "F-0001 was already done; nothing changed" {
		t.Fatalf("checks = %+v, want one success with the already-done line", checks)
	}
	if f.prN != 0 {
		t.Fatalf("the forge was asked about PR %d", f.prN)
	}
}

// racingForge answers a PR only after another process acted on the card.
type racingForge struct {
	*fakeForge
	meanwhile func()
}

func (f racingForge) PullRequest(ctx context.Context, n int) (forge.PullRequest, error) {
	f.meanwhile()
	return f.fakeForge.PullRequest(ctx, n)
}

// B-0149: another process records the acceptance while this one waits for the
// forge. The card is done, not reverted, by id and in the sweep.
func TestAcceptMergedRecordedMeanwhileIsNotARevert(t *testing.T) {
	for name, ids := range map[string][]string{"by id": {"F-0001"}, "sweep": nil} {
		t.Run(name, func(t *testing.T) {
			repoDir, projDir, _ := newFeatureBackend(t)
			seedCards(t, repoDir, store.Feature{ID: "F-0001", State: domain.StateImplemented, DeliveryMRURL: prURL("1")})
			plain := &fakeForge{pr: mergedPR}
			useFakeForge(t, racingForge{plain, func() {
				useFakeForge(t, plain)
				if _, err := AcceptMerged(repoDir, projDir, mergeCfg(), []string{"F-0001"}); err != nil {
					t.Fatal(err)
				}
			}})

			checks, err := AcceptMerged(repoDir, projDir, mergeCfg(), ids)
			if err != nil {
				t.Fatalf("AcceptMerged: %v", err)
			}
			if len(checks) != 1 || !checks[0].Accepted || !checks[0].Outcome.AlreadyDone || checks[0].Line != "F-0001 was already done; nothing changed" {
				t.Fatalf("checks = %+v, want one success with the already-done line", checks)
			}
		})
	}
}
