package app

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/forge"
	"github.com/henriquesakata/cerne/internal/store"
)

// mergedAt is a PR merged into the default branch at the given time.
func mergedAt(at string) forge.PullRequest {
	p := mergedPR
	p.MergedAt = at
	return p
}

// F-0554 crit. 8: with more than one PR recorded, the merge accepts the card
// only once every PR merged into the default branch; the accept records the PR
// whose merge closed the list. In doubt, never.
func TestAcceptMergedEveryPR(t *testing.T) {
	open := forge.PullRequest{Base: "main", DefaultBranch: "main"}
	stacked := forge.PullRequest{Merged: true, Closed: true, Base: "feat/a", DefaultBranch: "main"}
	closed := forge.PullRequest{Closed: true, Base: "main", DefaultBranch: "main"}
	early, late := mergedAt("2026-12-01T10:00:00Z"), mergedAt("2026-12-02T10:00:00Z")
	cases := []struct {
		name     string
		prs      map[int]forge.PullRequest
		accepted bool
		waiting  bool
		want     string // in the line
	}{
		{name: "one open", prs: map[int]forge.PullRequest{11: open, 13: late}, waiting: true, want: prURL("11") + " is still open"},
		{name: "every one merged", prs: map[int]forge.PullRequest{11: late, 13: early}, accepted: true, want: "(accepted on merge of " + prURL("11") + ")"},
		// B-0114: a PR merged elsewhere does not bar one that reached main.
		{name: "one merged elsewhere", prs: map[int]forge.PullRequest{11: stacked, 13: late}, accepted: true, want: "(accepted on merge of " + prURL("13") + ")"},
		{name: "one closed unmerged", prs: map[int]forge.PullRequest{11: closed, 13: open}, want: prURL("11") + " was closed without merge"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repoDir, projDir, _ := newFeatureBackend(t)
			seedCards(t, repoDir, store.Feature{ID: "F-0001", State: domain.StateImplemented, DeliveryMRURLs: []string{prURL("11"), prURL("13")}})
			useFakeForge(t, &fakeForge{prs: tc.prs})
			checks, err := AcceptMerged(repoDir, projDir, mergeCfg(), []string{"F-0001"})
			if err != nil {
				t.Fatalf("AcceptMerged: %v", err)
			}
			c := checkFor(t, checks, "F-0001")
			if c.Accepted != tc.accepted || c.Waiting != tc.waiting || !strings.Contains(c.Line, tc.want) {
				t.Fatalf("check = %+v, want accepted=%v waiting=%v and %q", c, tc.accepted, tc.waiting, tc.want)
			}
			want := domain.StateImplemented
			if tc.accepted {
				want = domain.StateDone
				if ev := lastEventOf(t, repoDir, "F-0001"); !strings.Contains(c.Line, ev.Payload["pr"]) || ev.Payload["merged_at"] != late.MergedAt {
					t.Fatalf("accept event = %v, want the last PR to merge", ev.Payload)
				}
			}
			if got := reload(t, repoDir, "F-0001").State; got != want {
				t.Fatalf("state = %s, want %s", got, want)
			}
		})
	}
}

// F-0554 crit. 8: an acceptance on a merge the human reverted is not taken
// again from that merge; a PR delivered after it, added to the list, is
// accepted on its own merge.
func TestAcceptMergedRevertedThenSecondPR(t *testing.T) {
	asActor(t, "") // a person's revert: the human gate is read from the environment (F-0612)
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCards(t, repoDir, store.Feature{ID: "F-0001", State: domain.StateImplemented, DeliveryMRURL: prURL("1")})
	useFakeForge(t, &fakeForge{prs: map[int]forge.PullRequest{1: mergedAt("2026-12-01T10:00:00Z"), 2: mergedAt("2026-12-02T10:00:00Z")}})
	if _, err := AcceptMerged(repoDir, projDir, mergeCfg(), []string{"F-0001"}); err != nil {
		t.Fatal(err)
	}
	if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionRevert, "", "faltou uma parte", nil); err != nil {
		t.Fatalf("revert: %v", err)
	}
	if err := SetFeatureDelivery(repoDir, projDir, "F-0001", Delivery{MRURL: prURL("2")}, false); err != nil {
		t.Fatal(err)
	}
	checks, err := AcceptMerged(repoDir, projDir, mergeCfg(), []string{"F-0001"})
	if err != nil {
		t.Fatal(err)
	}
	if c := checkFor(t, checks, "F-0001"); !c.Accepted || !strings.Contains(c.Line, prURL("2")) {
		t.Fatalf("check = %+v, want accepted on the merge of the second PR", c)
	}
}
