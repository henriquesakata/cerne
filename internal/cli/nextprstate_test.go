package cli

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/forge"
	"github.com/henriquesakata/cerne/internal/store"
)

// prStateProject has an in-development card and, under the merge gate, a
// delivered one waiting for the merge, each with its PR.
func prStateProject(t *testing.T, f *cliFakeForge) string {
	t.Helper()
	projDir, _ := mergeGateProject(t, f,
		store.Feature{ID: "F-0001", State: domain.StateInDevelopment, DeliveryMRURL: "https://github.com/o/r/pull/12"},
		store.Feature{ID: "F-0002", State: domain.StateImplemented, DeliveryMRURL: "https://github.com/o/r/pull/13"})
	return projDir
}

// An open PR's state goes under its card; under WAITING FOR THE MERGE it
// takes the place of the URL-only line. A PR the forge reports merged or
// closed gets no state line, and the URL line comes back.
// F-0599 crit. 1, 2
func TestNextPRStateLines(t *testing.T) {
	no, behind := false, 2
	f := &cliFakeForge{state: forge.PRState{Open: true, Base: "main", CI: "failing", Failing: []string{"build"}, Mergeable: &no, Behind: &behind}}
	projDir := prStateProject(t, f)
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	inProgress := nextBlock(out, "IN PROGRESS (1)")
	if !strings.Contains(inProgress, "F-0001") || !strings.Contains(inProgress+"\n", "\n    https://github.com/o/r/pull/12: CI failing (build) · conflicts · 2 behind main\n") {
		t.Fatalf("IN PROGRESS lacks F-0001's PR state line:\n%s", out)
	}
	merge := nextBlock(out, "WAITING FOR THE MERGE (1)")
	if !strings.Contains(merge, "    https://github.com/o/r/pull/13: CI failing (build) · conflicts · 2 behind main") {
		t.Fatalf("WAITING FOR THE MERGE lacks F-0002's PR state line:\n%s", out)
	}
	if strings.Contains(merge+"\n", "    https://github.com/o/r/pull/13\n") {
		t.Fatalf("the state line must take the place of the URL-only line:\n%s", merge)
	}
	if n := f.stateCalls.Load(); n != 2 || f.calls != 1 { // F-0650: the one list of merged PRs, for the card in development
		t.Fatalf("PRState asked %d times, other forge calls %d; want 2 and 1 (the merged-PR list)", n, f.calls)
	}

	f.state = forge.PRState{} // merged or closed
	out, err = execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	if strings.Contains(out, " · ") {
		t.Fatalf("a PR that is not open gets no state line:\n%s", out)
	}
	if merge := nextBlock(out, "WAITING FOR THE MERGE (1)"); !strings.Contains(merge+"\n", "    https://github.com/o/r/pull/13\n") {
		t.Fatalf("without a state line the URL line stays:\n%s", merge)
	}
}

// A failed read is one stderr line for the run; stdout keeps its lines and
// the command exits 0.
// F-0599 crit. 8
func TestNextPRStateFailure(t *testing.T) {
	f := &cliFakeForge{stateErr: errors.New("gh: HTTP 502: Bad Gateway")}
	projDir := prStateProject(t, f)
	stdout, stderr, err := execCerneSplit(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next must exit 0: %v\n%s%s", err, stdout, stderr)
	}
	if n := strings.Count(stderr, "PR state not read"); n != 1 || !strings.Contains(stderr, "cerne: PR state not read for 2 PR(s): gh: HTTP 502: Bad Gateway\n") {
		t.Fatalf("stderr has %d failure lines, want the one line:\n%s", n, stderr)
	}
	if strings.Contains(stdout, "PR state not read") || !strings.Contains(stdout, "    https://github.com/o/r/pull/13\n") {
		t.Fatalf("stdout must keep the URL line and not carry the failure:\n%s", stdout)
	}
}

// --json: each card with an open PR carries prs, with null for what the forge
// did not give; the failure line comes as pr_state_note.
// F-0599 crit. 9
func TestNextPRStateJSON(t *testing.T) {
	f := &cliFakeForge{state: forge.PRState{Open: true, Base: "main", CI: "pending"}}
	projDir := prStateProject(t, f)
	type card struct {
		ID  string           `json:"id"`
		PRs []map[string]any `json:"prs"`
	}
	var q struct {
		Groups []struct {
			Features []json.RawMessage `json:"features"`
		} `json:"groups"`
		PRStateNote *string `json:"pr_state_note"`
	}
	read := func() map[string]card {
		t.Helper()
		stdout, _, err := execCerneSplit(t, "next", "--json", "--dir", projDir)
		if err != nil {
			t.Fatalf("next --json: %v\n%s", err, stdout)
		}
		q.PRStateNote = nil
		if err := json.Unmarshal([]byte(stdout), &q); err != nil {
			t.Fatalf("decode: %v\n%s", err, stdout)
		}
		cards := map[string]card{}
		for _, g := range q.Groups {
			for _, raw := range g.Features {
				var c card
				if err := json.Unmarshal(raw, &c); err != nil {
					t.Fatal(err)
				}
				cards[c.ID] = c
			}
		}
		return cards
	}
	cards := read()
	prs := cards["F-0001"].PRs
	if len(prs) != 1 || q.PRStateNote != nil {
		t.Fatalf("F-0001 prs = %v, note %v; want one PR and no note", prs, q.PRStateNote)
	}
	pr := prs[0]
	if pr["url"] != "https://github.com/o/r/pull/12" || pr["base"] != "main" || pr["ci"] != "pending" {
		t.Fatalf("pr = %v", pr)
	}
	for _, k := range []string{"failing", "mergeable", "behind"} {
		if _, ok := pr[k]; !ok {
			t.Fatalf("pr lacks %q: %v", k, pr)
		}
	}
	if pr["mergeable"] != nil || pr["behind"] != nil {
		t.Fatalf("unknown mergeable/behind must be null: %v", pr)
	}

	f.state, f.stateErr = forge.PRState{}, errors.New("gh: HTTP 502: Bad Gateway")
	cards = read()
	if q.PRStateNote == nil || *q.PRStateNote != "cerne: PR state not read for 2 PR(s): gh: HTTP 502: Bad Gateway" {
		t.Fatalf("pr_state_note = %v", q.PRStateNote)
	}
	if cards["F-0001"].PRs != nil {
		t.Fatalf("a card without a read PR has no prs: %v", cards["F-0001"].PRs)
	}
}

// Under the merge gate a delivered card with a PR is waiting for the merge,
// not owing a delivery: the background wait is its command, and the tail of a
// card notice carries it.
// F-0607 crit. 5
func TestNextMergeGateCardWaitsForTheMerge(t *testing.T) {
	projDir, repoDir := mergeGateProject(t, &cliFakeForge{},
		store.Feature{ID: "F-0002", State: domain.StateImplemented, DeliveryMRURL: "https://github.com/o/r/pull/13"})
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	if !strings.Contains(nextBlock(out, "WAITING FOR THE MERGE (1)"), "F-0002") || strings.Contains(out, "FINISH DELIVERY") {
		t.Fatalf("F-0002 must wait for the merge, not finish a delivery:\n%s", out)
	}
	if tail := app.NextStepTail(repoDir, projDir, "F-0002"); !strings.Contains(tail, "(run: cerne feature wait F-0002 --for done)") {
		t.Fatalf("tail = %q, want the wait command", tail)
	}
}
