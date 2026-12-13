package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/forge"
	"github.com/henriquesakata/cerne/internal/store"
)

func ptr[T any](v T) *T { return &v }

// Only an open PR comes back, under its card; each PR is asked once even when
// two cards share it.
// F-0599 crit. 1, 2, 6
func TestReadPRStatesOpenOnly(t *testing.T) {
	f := &fakeForge{states: map[int]forge.PRState{
		1: {Open: true, Base: "main", Head: "abc1234", CI: "failing", Failing: []string{"build"}, Mergeable: ptr(false), Behind: ptr(3)},
		2: {}, // merged or closed: the forge says not open
		3: {},
	}}
	useFakeForge(t, f)
	cards := []store.Feature{
		{ID: "F-0001", DeliveryMRURLs: []string{prURL("1"), prURL("2")}},
		{ID: "F-0002", DeliveryMRURL: prURL("3")},
		{ID: "F-0003", DeliveryMRURL: prURL("1")},
	}
	got, note := ReadPRStates(forgeCfg("github"), "p", cards)
	if note != "" {
		t.Fatalf("note = %q, want none", note)
	}
	want := "https://github.com/o/r/pull/1: CI failing (build) · conflicts · 3 behind main"
	for _, id := range []string{"F-0001", "F-0003"} {
		if len(got[id]) != 1 || got[id][0].Line() != want || got[id][0].URL != prURL("1") {
			t.Fatalf("%s = %+v, want the one open PR with %q", id, got[id], want)
		}
	}
	if _, ok := got["F-0002"]; ok {
		t.Fatalf("F-0002 has only a closed PR, got %+v", got["F-0002"])
	}
	if n := f.stateCalls.Load(); n != 3 {
		t.Fatalf("forge asked %d times, want 3 (each PR once)", n)
	}
}

// F-0599 crit. 1
func TestPRStatusLine(t *testing.T) {
	for _, tc := range []struct {
		s    PRStatus
		want string
	}{
		{PRStatus{URL: "u", Base: "main", CI: "failing", Failing: []string{"a", "b", "c", "d"}, Mergeable: ptr(false), Behind: ptr(3)}, "u: CI failing (a, b, c) · conflicts · 3 behind main"},
		{PRStatus{URL: "u", Base: "main", CI: "passing", Mergeable: ptr(true), Behind: ptr(0)}, "u: CI passing · mergeable · 0 behind main"},
		{PRStatus{URL: "u", Base: "feat/a", CI: "none"}, "u: CI none · mergeability unknown · ? behind feat/a"},
	} {
		if got := tc.s.Line(); got != tc.want {
			t.Errorf("Line() = %q, want %q", got, tc.want)
		}
	}
}

// A forge that never answers is cut at the budget: the read returns, the PR
// has no state and counts in the failure line; the PR that answered keeps its
// state.
// F-0599 crit. 6
func TestReadPRStatesBudget(t *testing.T) {
	old := PRStateBudget
	PRStateBudget = 50 * time.Millisecond
	t.Cleanup(func() { PRStateBudget = old })
	stuck := make(chan struct{})
	t.Cleanup(func() { close(stuck) })
	slow := &stuckForge{fakeForge: &fakeForge{states: map[int]forge.PRState{1: {Open: true, Base: "main", CI: "passing"}}}, stuck: stuck}
	useFakeForge(t, slow.fakeForge)
	NewDeliveryForge = func(string, string) (forge.DeliveryForge, error) { return slow, nil }
	start := time.Now()
	got, note := ReadPRStates(forgeCfg("github"), "p", []store.Feature{
		{ID: "F-0001", DeliveryMRURL: prURL("1")},
		{ID: "F-0002", DeliveryMRURLs: []string{prURL("2"), prURL("3")}},
	})
	if el := time.Since(start); el > time.Second {
		t.Fatalf("read took %s, want it cut at the 50ms budget", el)
	}
	if note != "cerne: PR state not read for 2 PR(s): timed out after 50ms" {
		t.Fatalf("note = %q", note)
	}
	if len(got["F-0001"]) != 1 || len(got["F-0002"]) != 0 {
		t.Fatalf("states = %+v, want only F-0001's", got)
	}
}

// stuckForge never answers for a PR other than #1, whatever the context says.
type stuckForge struct {
	*fakeForge
	stuck chan struct{}
}

func (s *stuckForge) PRState(ctx context.Context, n int) (forge.PRState, error) {
	if n == 1 {
		return s.fakeForge.PRState(ctx, n)
	}
	<-s.stuck
	return forge.PRState{}, nil
}

// No forge, a PR of another repository, a host that is not the origin
// remote: the forge is never asked and nothing is said about the PR.
// F-0599 crit. 7
func TestReadPRStatesGuard(t *testing.T) {
	for name, tc := range map[string]struct {
		forge, pr, origin string
	}{
		"no forge":        {"", prURL("1"), "git@github.com:o/r.git"},
		"other repo":      {"github", "https://github.com/x/y/pull/1", "git@github.com:o/r.git"},
		"host not origin": {"github", prURL("1"), "git@gitlab.com:o/r.git"},
		"not a PR URL":    {"github", "https://github.com/o/r/issues/1", "git@github.com:o/r.git"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeForge{states: map[int]forge.PRState{1: {Open: true}}}
			useFakeForge(t, f)
			useOrigin(t, tc.origin)
			got, note := ReadPRStates(forgeCfg(tc.forge), "p", []store.Feature{{ID: "F-0001", DeliveryMRURL: tc.pr}})
			if n := f.stateCalls.Load(); n != 0 || len(got) != 0 || note != "" {
				t.Fatalf("calls %d, states %+v, note %q; want none", n, got, note)
			}
		})
	}
}

// Any failed read is one line for the run, with the count and the first
// reason; the other PRs keep their state.
// F-0599 crit. 8
func TestReadPRStatesNote(t *testing.T) {
	f := &fakeForge{stateErr: errors.New("gh: HTTP 502: Bad Gateway")}
	useFakeForge(t, f)
	got, note := ReadPRStates(forgeCfg("github"), "p", []store.Feature{
		{ID: "F-0001", DeliveryMRURL: prURL("1")},
		{ID: "F-0002", DeliveryMRURL: prURL("2")},
	})
	if note != "cerne: PR state not read for 2 PR(s): gh: HTTP 502: Bad Gateway" || len(got) != 0 {
		t.Fatalf("note %q, states %+v", note, got)
	}
	f.stateErr = fmt.Errorf("gh: %w", context.DeadlineExceeded) // one call past forge.CallTimeout
	if _, note = ReadPRStates(forgeCfg("github"), "p", []store.Feature{{ID: "F-0001", DeliveryMRURL: prURL("1")}}); note != "cerne: PR state not read for 1 PR(s): timed out after 5s" {
		t.Fatalf("note = %q", note)
	}
}

// The real Gitea client with a fake secret in the credential helper and a
// server that echoes it: the line never carries it.
// F-0599 crit. 8
func TestReadPRStatesSecretNeverInNote(t *testing.T) {
	const secret = "s3cr3t-pr-token"
	oldCred, oldDo := forge.CredentialFill, forge.HTTPDo
	t.Cleanup(func() { forge.CredentialFill, forge.HTTPDo = oldCred, oldDo })
	forge.CredentialFill = func(context.Context, string) (string, string) { return "root", secret }
	useOrigin(t, "https://git.example.com/acme/hub.git")
	cfg := forgeCfg("gitea")
	cfg.Delivery.CommitURL = "https://git.example.com/acme/hub/commit/{sha}"
	cards := []store.Feature{{ID: "F-0001", DeliveryMRURL: "https://git.example.com/acme/hub/pulls/3"}}
	for name, do := range map[string]func(*http.Request) (*http.Response, error){
		"echoing 401": func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader("bad credentials: " + r.Header.Get("Authorization")))}, nil
		},
		"transport error": func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial: Authorization: token " + secret)
		},
	} {
		t.Run(name, func(t *testing.T) {
			forge.HTTPDo = do
			_, note := ReadPRStates(cfg, "p", cards)
			if !strings.HasPrefix(note, "cerne: PR state not read for 1 PR(s): gitea: ") || strings.Contains(note, secret) {
				t.Fatalf("note = %q: want the failure line without the secret", note)
			}
		})
	}
}
