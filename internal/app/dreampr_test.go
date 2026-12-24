package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/forge"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	prLink = "https://github.com/o/r/pull/"
	// split in halves in source: a token-shaped literal whole trips the push protection (N-0200)
	fakeToken = "ghp_abcdefghij" + "0123456789abcdefghij"
)

// dreamFeatureEvent records an event of a feature, age before dreamNow.
func dreamFeatureEvent(t *testing.T, repoDir, id, typ string, age time.Duration) {
	t.Helper()
	e := domain.NewEvent(id, typ, nil, "test")
	e.At = dreamNow.Add(-age)
	if err := store.AppendEvent(repoDir, e); err != nil {
		t.Fatal(err)
	}
}

func dreamPRPass() DreamPass {
	return DreamPass{Days: 7, Since: dreamNow.AddDate(0, 0, -7), Until: dreamNow}
}

func prSession(t *testing.T, pass DreamPass, id string) (DreamSession, bool) {
	t.Helper()
	for _, s := range pass.Sessions {
		if s.ID == id {
			return s, true
		}
	}
	return DreamSession{}, false
}

// F-0632 crit. 1, 2, 3: a summary per merged PR, the PR author's own comments
// out, the bots' marked, a token redacted; a PR a feature delivered joins the
// listed ones once.
func TestAddDreamPRs_SummarizesMergedPRsWithoutTheAuthorsOwnComments(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCards(t, repoDir, store.Feature{ID: "F-0001", State: domain.StateDone, DeliveryMRURL: prURL("9")}, store.Feature{ID: "F-0002", State: domain.StateDone, DeliveryMRURL: prURL("3")})
	dreamFeatureEvent(t, repoDir, "F-0001", "feature.delivered", 2*24*time.Hour)
	dreamFeatureEvent(t, repoDir, "F-0002", "feature.accepted", 3*24*time.Hour)
	f := &fakeForge{
		merged: []forge.MergedPR{{N: 3, URL: prLink + "3"}, {N: 4, URL: prLink + "4"}},
		prs:    map[int]forge.PullRequest{9: {Merged: true, Closed: true, MergedAt: "2026-12-12T10:00:00Z", Base: "main", DefaultBranch: "main"}, 3: mergedPR},
		reviews: map[int][]forge.ReviewComment{
			3: {
				{Author: "rev", Body: "wrap the   error with %w", Path: "a.go", Line: 7, URL: prLink + "3#r1"},
				{Author: "me", ByPRAuthor: true, Body: "my own reply", URL: prLink + "3#r2"},
				{Author: "copilot[bot]", Bot: true, Body: "use token " + fakeToken, URL: prLink + "3#r3"},
			},
			4: {{Author: "me", ByPRAuthor: true, Body: "only me here", URL: prLink + "4#r1"}},
			9: {{Author: "rev", Body: "wrap the error with %w", URL: prLink + "9#r1"}},
		},
	}
	useFakeForge(t, f)
	pass := dreamPRPass()
	AddDreamPRs(context.Background(), &pass, forgeCfg("github"), projDir, repoDir)

	if pass.PRs != 3 || pass.PRsLeftOut != 0 || pass.PRsWhy != "" || len(pass.Sessions) != 2 {
		t.Fatalf("pass = %d read, %d left out (%q), %d summaries; want 3, 0, \"\", 2 (PR 4 holds only its author's comments)", pass.PRs, pass.PRsLeftOut, pass.PRsWhy, len(pass.Sessions))
	}
	s3, ok := prSession(t, pass, "pr:3")
	if !ok || s3.URL != prLink+"3" {
		t.Fatalf("pr:3 = %+v, %v", s3, ok)
	}
	if !strings.Contains(s3.Text, "rev (a.go:7): wrap the error with %w") || !strings.Contains(s3.Text, "copilot[bot] (bot)") {
		t.Fatalf("summary:\n%s", s3.Text)
	}
	if strings.Contains(s3.Text, "my own reply") || strings.Contains(s3.Text, fakeToken) || !strings.Contains(s3.Text, "[redacted]") {
		t.Fatalf("the author's reply or the token is in the summary:\n%s", s3.Text)
	}
	if _, ok := prSession(t, pass, "pr:9"); !ok {
		t.Fatal("the PR a feature delivered is not in the pass")
	}
}

// F-0632 crit. 3, 4, 5: an excerpt of a PR is checked literally against its
// summary and keeps the comment's link; a PR counts as one source, with the
// sessions.
func TestFilterDreamProposals_PRsCountAsSourcesAndKeepTheLink(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	pass := dreamPassOf() // s1..s4
	pass.Sessions = pass.Sessions[:1]
	for _, n := range []string{"3", "4"} {
		line := "rev (a.go:7): wrap the error with %w (pr " + n + ")"
		pass.Sessions = append(pass.Sessions, DreamSession{ID: "pr:" + n, Text: "Review comments:\n- " + line + "\n", URL: prLink + n,
			Links: []DreamLink{{Text: line, URL: prLink + n + "#c"}}})
	}
	ex := []RawDreamExcerpt{
		{"s1", "always run go test, never make test (s1)"},
		{"pr:3", "wrap the error with %w (pr 3)"},
		{"pr:4", "wrap the error with %w (pr 4)"},
	}
	kept, dropped, err := FilterDreamProposals(repo, pass, nil, []RawDreamProposal{
		dreamRaw(func(r *RawDreamProposal) { r.Excerpts = ex }),
		dreamRaw(func(r *RawDreamProposal) { r.Excerpts = ex[1:] }),
		dreamRaw(func(r *RawDreamProposal) {
			r.Excerpts = []RawDreamExcerpt{ex[0], ex[1], {"pr:4", "not in the summary"}}
		}),
	})
	if err != nil || len(kept) != 1 || dropped[DreamDropFewSessions] != 1 || dropped[DreamDropExcerpt] != 1 {
		t.Fatalf("kept %d, dropped %v, err %v; want 1 kept (2 PRs + 1 session), one too-few (2 PRs), one bad excerpt", len(kept), dropped, err)
	}
	p := kept[0]
	if p.Count != 3 || len(p.Excerpts) != 3 || p.Excerpts[1].Session != "pr:3" || p.Excerpts[1].URL != prLink+"3#c" || p.Excerpts[0].URL != "" {
		t.Fatalf("proposal = %+v", p)
	}
}

// F-0632 crit. 6: the forge's failure never stops the pass; it comes out as a
// count and a reason.
func TestAddDreamPRs_AForgeThatFailsLeavesTheSessionsAlone(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	t.Run("the list fails", func(t *testing.T) {
		useFakeForge(t, &fakeForge{mergedErr: errors.New("gh: HTTP 502")})
		pass := dreamPRPass()
		AddDreamPRs(context.Background(), &pass, forgeCfg("github"), projDir, repoDir)
		if pass.PRs != 0 || len(pass.Sessions) != 0 || !strings.Contains(pass.PRsWhy, "HTTP 502") {
			t.Fatalf("pass = %+v", pass)
		}
	})
	t.Run("one PR fails", func(t *testing.T) {
		useFakeForge(t, &fakeForge{
			merged:    []forge.MergedPR{{N: 3, URL: prLink + "3"}, {N: 4, URL: prLink + "4"}},
			reviewErr: map[int]error{4: errors.New("gh: timed out")},
			reviews:   map[int][]forge.ReviewComment{3: {{Author: "rev", Body: "x", URL: prLink + "3#c"}}},
		})
		pass := dreamPRPass()
		AddDreamPRs(context.Background(), &pass, forgeCfg("github"), projDir, repoDir)
		if pass.PRs != 1 || pass.PRsLeftOut != 1 || !strings.Contains(pass.PRsWhy, "timed out") || len(pass.Sessions) != 1 {
			t.Fatalf("pass = %+v", pass)
		}
	})
	t.Run("no forge configured", func(t *testing.T) {
		pass := dreamPRPass()
		AddDreamPRs(context.Background(), &pass, forgeCfg(""), projDir, repoDir)
		if pass.PRs != 0 || pass.PRsWhy == "" || len(pass.Sessions) != 0 {
			t.Fatalf("pass = %+v", pass)
		}
	})
	t.Run("the host is not the origin", func(t *testing.T) {
		useFakeForge(t, &fakeForge{})
		useOrigin(t, "git@elsewhere.example:o/r.git")
		pass := dreamPRPass()
		AddDreamPRs(context.Background(), &pass, forgeCfg("github"), projDir, repoDir)
		if !strings.Contains(pass.PRsWhy, "origin") {
			t.Fatalf("pass = %+v", pass)
		}
	})
}

// F-0632 crit. 1: the prompt shows the PR as a source with its id.
func TestBuildDreamPrompt_NamesThePRSources(t *testing.T) {
	pass := dreamPRPass()
	pass.Sessions = []DreamSession{{ID: "pr:3", Text: "- rev: wrap\n", URL: prLink + "3"}}
	got := BuildDreamPrompt("", pass, nil, nil, "", "answer.json")
	if !strings.Contains(got, "pr:3") || !strings.Contains(got, "PRs") {
		t.Fatalf("prompt does not teach the PR source:\n%s", got)
	}
}

// F-0632 crit. 6: a list that fails is itself the reason, even when a delivered
// PR was still read.
func TestAddDreamPRs_AFailedListIsReportedEvenWhenADeliveredPRWasRead(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCards(t, repoDir, store.Feature{ID: "F-0001", State: domain.StateDone, DeliveryMRURL: prURL("9")})
	dreamFeatureEvent(t, repoDir, "F-0001", "feature.delivered", 24*time.Hour)
	useFakeForge(t, &fakeForge{
		mergedErr: errors.New("gh: HTTP 502"),
		prs:       map[int]forge.PullRequest{9: {Merged: true, Closed: true, MergedAt: "2026-12-12T10:00:00Z", Base: "main", DefaultBranch: "main"}},
		reviews:   map[int][]forge.ReviewComment{9: {{Author: "rev", Body: "x", URL: prLink + "9#c"}}},
	})
	pass := dreamPRPass()
	AddDreamPRs(context.Background(), &pass, forgeCfg("github"), projDir, repoDir)
	if pass.PRs != 1 || !strings.Contains(pass.PRsWhy, "PR list unavailable: gh: HTTP 502") {
		t.Fatalf("pass = %+v", pass)
	}
}

// F-0632 crit. 6: a delivery outside the window is neither asked about nor
// counted as left out, however the forge answers.
func TestAddDreamPRs_ADeliveryOutsideTheWindowCostsNoCall(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCards(t, repoDir, store.Feature{ID: "F-0001", State: domain.StateDone, DeliveryMRURL: prURL("7")})
	dreamFeatureEvent(t, repoDir, "F-0001", "feature.delivered", 30*24*time.Hour)
	f := &fakeForge{err: errors.New("gh: HTTP 404")}
	useFakeForge(t, f)
	pass := dreamPRPass()
	AddDreamPRs(context.Background(), &pass, forgeCfg("github"), projDir, repoDir)
	if f.calls != 0 || pass.PRsLeftOut != 0 || pass.PRsWhy != "" {
		t.Fatalf("%d call(s), pass = %+v", f.calls, pass)
	}
}

// F-0632 crit. 3: a PR with hundreds of long comments gives a bounded digest.
func TestPRSummary_IsBounded(t *testing.T) {
	var comments []forge.ReviewComment
	for i := 0; i < 200; i++ {
		comments = append(comments, forge.ReviewComment{Author: "rev", Body: strings.Repeat("long ", 500), URL: prLink + "1#c"})
	}
	s, ok := prSummary(forge.MergedPR{N: 1, URL: prLink + "1"}, comments)
	if !ok || len(s.Links) != dreamPRMaxLines || strings.Count(s.Text, "\n- ") != dreamPRMaxLines-1+1 || !strings.Contains(s.Text, "170 more comment(s) left out") {
		t.Fatalf("%d links, %d bytes:\n%.300s", len(s.Links), len(s.Text), s.Text)
	}
	if n := len([]rune(s.Text)); n > dreamPRMaxLines*(dreamPRMaxLine+80)+200 {
		t.Fatalf("digest is %d characters", n)
	}
}
