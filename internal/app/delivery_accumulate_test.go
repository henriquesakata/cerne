package app

import (
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	accPR1     = "https://github.com/o/r/pull/11"
	accPR2     = "https://github.com/o/r/pull/13"
	accCommit1 = "https://github.com/o/r/commit/aaaaaaa"
	accCommit2 = "https://github.com/o/r/commit/bbbbbbb"
)

// deliverAll records each delivery in turn on id and returns the feature.
func deliverAll(t *testing.T, repoDir, projDir, id string, replace bool, ds ...Delivery) store.Feature {
	t.Helper()
	for _, d := range ds {
		if err := SetFeatureDelivery(repoDir, projDir, id, d, replace); err != nil {
			t.Fatalf("SetFeatureDelivery %+v: %v", d, err)
		}
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		t.Fatalf("LoadFeature: %v", err)
	}
	return f
}

func wantDeliveries(t *testing.T, f store.Feature, commits, mrs []string) {
	t.Helper()
	if !slices.Equal(f.DeliveryCommits(), commits) || !slices.Equal(f.DeliveryMRs(), mrs) {
		t.Fatalf("deliveries = %q / %q, want %q / %q", f.DeliveryCommits(), f.DeliveryMRs(), commits, mrs)
	}
}

// F-0554 crit. 1: a PR or commit the feature does not have yet is added after
// the ones recorded, in recording order — a feature recorded before the lists
// keeps its single PR as the first.
func TestDeliverAppendsInRecordingOrder(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateImplemented)
	legacy, _ := store.LoadFeature(repoDir, "F-0001")
	legacy.DeliveryMRURL = accPR1 // written by a binary before the lists
	if err := store.SaveFeature(repoDir, legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "legacy delivery"); err != nil {
		t.Fatal(err)
	}

	f := deliverAll(t, repoDir, projDir, "F-0001", false,
		Delivery{MRURL: accPR2, CommitURL: accCommit1},
		Delivery{CommitURL: accCommit2})
	wantDeliveries(t, f, []string{accCommit1, accCommit2}, []string{accPR1, accPR2})
	if f.DeliveryMRURL != accPR2 || f.DeliveryCommitURL != accCommit2 {
		t.Fatalf("single fields = %q / %q, want the last items", f.DeliveryCommitURL, f.DeliveryMRURL)
	}
}

// F-0554 crit. 2: a PR or commit the feature already has is not repeated.
func TestDeliverDoesNotDuplicate(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateImplemented)
	f := deliverAll(t, repoDir, projDir, "F-0001", false,
		Delivery{MRURL: accPR1, CommitURL: accCommit1},
		Delivery{MRURL: accPR2},
		Delivery{MRURL: accPR1, CommitURL: accCommit1})
	wantDeliveries(t, f, []string{accCommit1}, []string{accPR1, accPR2})
}

// F-0554 crit. 7: --replace swaps the list of each kind the command carries
// for what it carries; a kind it does not carry stays as it is.
func TestDeliverReplaceSwapsTheGivenList(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateImplemented)
	deliverAll(t, repoDir, projDir, "F-0001", false,
		Delivery{MRURL: accPR1, CommitURL: accCommit1}, Delivery{MRURL: accPR2})

	f := deliverAll(t, repoDir, projDir, "F-0001", true, Delivery{MRURL: "https://github.com/o/r/pull/14"})
	wantDeliveries(t, f, []string{accCommit1}, []string{"https://github.com/o/r/pull/14"})

	f = deliverAll(t, repoDir, projDir, "F-0001", true, Delivery{CommitURL: accCommit2})
	wantDeliveries(t, f, []string{accCommit2}, []string{"https://github.com/o/r/pull/14"})
}
