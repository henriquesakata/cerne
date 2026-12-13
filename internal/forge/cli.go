package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// CallJSON runs a forge CLI under the call deadline and decodes its JSON stdout.
func CallJSON(ctx context.Context, v any, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	out, err := RunCLI(ctx, name, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(out, v); err != nil {
		return fmt.Errorf("%s: unreadable answer: %w", name, err)
	}
	return nil
}

// HostArgs always names the host: without --hostname glab follows the git
// repository of the working directory and gh/glab follow GH_HOST/GITLAB_HOST,
// even for the CLI's own default host (B-0031).
func HostArgs(host string) []string {
	return []string{"--hostname", host}
}

// github talks to GitHub through gh.
type github struct{ repo Repo }

func (g github) api(ctx context.Context, v any, path string) error {
	args := append([]string{"api"}, HostArgs(g.repo.Host)...)
	return CallJSON(ctx, v, "gh", append(args, "repos/"+g.repo.Path+path)...)
}

func (g github) PRForCommit(ctx context.Context, sha string) (string, int, error) {
	var prs []struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
	}
	if err := g.api(ctx, &prs, "/commits/"+sha+"/pulls"); err != nil {
		return "", 0, err
	}
	if len(prs) != 1 {
		return "", 0, noSingle(len(prs))
	}
	return prs[0].HTMLURL, prs[0].Number, nil
}

func (g github) OnDefaultBranch(ctx context.Context, sha string) (bool, string, error) {
	var r struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := g.api(ctx, &r, ""); err != nil {
		return false, "", err
	}
	var c struct {
		Status string `json:"status"`
	}
	if err := g.api(ctx, &c, "/compare/"+r.DefaultBranch+"..."+sha); err != nil {
		return false, "", err
	}
	return inBase(c.Status), r.DefaultBranch, nil
}

// hubPull is a pull request as GitHub and Gitea return it.
type hubPull struct {
	State     string `json:"state"`
	Merged    bool   `json:"merged"`
	MergedAt  string `json:"merged_at"`
	Mergeable *bool  `json:"mergeable"` // F-0599: null while GitHub computes it
	Head      struct {
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref  string `json:"ref"`
		Repo struct {
			DefaultBranch string `json:"default_branch"`
		} `json:"repo"`
	} `json:"base"`
}

func (p hubPull) pullRequest() PullRequest {
	return PullRequest{Merged: p.Merged, Closed: p.State == "closed", MergedAt: p.MergedAt, Base: p.Base.Ref, DefaultBranch: p.Base.Repo.DefaultBranch}
}

func (g github) PullRequest(ctx context.Context, n int) (PullRequest, error) {
	var p hubPull
	if err := g.api(ctx, &p, fmt.Sprintf("/pulls/%d", n)); err != nil {
		return PullRequest{}, err
	}
	return p.pullRequest(), nil
}

// gitlab talks to GitLab through glab; the project path is url-encoded.
type gitlab struct{ repo Repo }

func (g gitlab) api(ctx context.Context, v any, path string) error {
	args := append([]string{"api"}, HostArgs(g.repo.Host)...)
	return CallJSON(ctx, v, "glab", append(args, "projects/"+url.PathEscape(g.repo.Path)+path)...)
}

func (g gitlab) PRForCommit(ctx context.Context, sha string) (string, int, error) {
	var mrs []struct {
		IID    int    `json:"iid"`
		WebURL string `json:"web_url"`
	}
	if err := g.api(ctx, &mrs, "/repository/commits/"+sha+"/merge_requests"); err != nil {
		return "", 0, err
	}
	if len(mrs) != 1 {
		return "", 0, noSingle(len(mrs))
	}
	return mrs[0].WebURL, mrs[0].IID, nil
}

func (g gitlab) OnDefaultBranch(ctx context.Context, sha string) (bool, string, error) {
	var r struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := g.api(ctx, &r, ""); err != nil {
		return false, "", err
	}
	// The merge base of the commit and the default branch is the commit itself
	// exactly when the commit is reachable from the branch.
	var mb struct {
		ID string `json:"id"`
	}
	q := "/repository/merge_base?refs[]=" + url.QueryEscape(sha) + "&refs[]=" + url.QueryEscape(r.DefaultBranch)
	if err := g.api(ctx, &mb, q); err != nil {
		return false, "", err
	}
	return mb.ID != "" && strings.HasPrefix(mb.ID, strings.ToLower(sha)), r.DefaultBranch, nil
}

func (g gitlab) PullRequest(ctx context.Context, n int) (PullRequest, error) {
	var mr struct {
		State        string `json:"state"`
		MergedAt     string `json:"merged_at"`
		TargetBranch string `json:"target_branch"`
	}
	if err := g.api(ctx, &mr, fmt.Sprintf("/merge_requests/%d", n)); err != nil {
		return PullRequest{}, err
	}
	var r struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := g.api(ctx, &r, ""); err != nil {
		return PullRequest{}, err
	}
	merged := mr.State == "merged"
	return PullRequest{Merged: merged, Closed: merged || mr.State == "closed", MergedAt: mr.MergedAt, Base: mr.TargetBranch, DefaultBranch: r.DefaultBranch}, nil
}

// PRState reads the PR; an open one also costs the compare against its base
// and the check runs and statuses of its head commit (F-0599 crit. 3).
func (g github) PRState(ctx context.Context, n int) (PRState, error) {
	var p hubPull
	if err := g.api(ctx, &p, fmt.Sprintf("/pulls/%d", n)); err != nil {
		return PRState{}, err
	}
	if p.State != "open" {
		return PRState{}, nil
	}
	s := PRState{Open: true, Base: p.Base.Ref, Head: p.Head.SHA, Mergeable: p.Mergeable}
	var c struct {
		BehindBy int `json:"behind_by"`
	}
	var runs struct {
		CheckRuns []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"check_runs"`
	}
	var st combinedStatus
	// The three reads hang on the head commit alone: in parallel, an open PR
	// costs two round trips of gh instead of four (4.7 s of the 5 s budget).
	errs := make([]error, 3)
	var wg sync.WaitGroup
	for i, read := range []func() error{
		func() error { return g.api(ctx, &c, "/compare/"+s.Base+"..."+s.Head) },
		func() error { return g.api(ctx, &runs, "/commits/"+s.Head+"/check-runs?per_page=100") },
		func() error { return g.api(ctx, &st, "/commits/"+s.Head+"/status?per_page=100") },
	} {
		wg.Go(func() { errs[i] = read() })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return PRState{}, err
		}
	}
	s.Behind = &c.BehindBy
	pending := false
	for _, r := range runs.CheckRuns {
		switch {
		case r.Status != "completed":
			pending = true
		case slices.Contains([]string{"failure", "timed_out", "cancelled", "action_required"}, r.Conclusion):
			s.failed(r.Name)
		}
	}
	for _, x := range st.Statuses {
		switch x.State {
		case "pending":
			pending = true
		case "failure", "error":
			s.failed(x.Context)
		}
	}
	switch {
	case len(s.Failing) > 0:
		s.CI = "failing"
	case pending:
		s.CI = "pending"
	case len(runs.CheckRuns)+len(st.Statuses) > 0:
		s.CI = "passing"
	default:
		s.CI = "none"
	}
	return s, nil
}

// failed adds name to the failed checks once, in first-seen order: one check
// can come as a check run and as a status under the same name.
func (s *PRState) failed(name string) {
	if !slices.Contains(s.Failing, name) {
		s.Failing = append(s.Failing, name)
	}
}

// combinedStatus is a commit's combined status as GitHub and Gitea return it.
type combinedStatus struct {
	State    string `json:"state"`
	Statuses []struct {
		Context string `json:"context"`
		State   string `json:"state"`
	} `json:"statuses"`
}

// PRState is one call: the MR with its diverged count (F-0599 crit. 5).
func (g gitlab) PRState(ctx context.Context, n int) (PRState, error) {
	var mr struct {
		State        string `json:"state"`
		TargetBranch string `json:"target_branch"`
		SHA          string `json:"sha"`
		HasConflicts bool   `json:"has_conflicts"`
		Diverged     *int   `json:"diverged_commits_count"`
		HeadPipeline *struct {
			Status string `json:"status"`
		} `json:"head_pipeline"`
	}
	if err := g.api(ctx, &mr, fmt.Sprintf("/merge_requests/%d?include_diverged_commits_count=true", n)); err != nil {
		return PRState{}, err
	}
	if mr.State != "opened" {
		return PRState{}, nil
	}
	mergeable := !mr.HasConflicts
	s := PRState{Open: true, Base: mr.TargetBranch, Head: mr.SHA, Mergeable: &mergeable, Behind: mr.Diverged, CI: "pending"}
	switch {
	case mr.HeadPipeline == nil:
		s.CI = "none"
	case mr.HeadPipeline.Status == "failed":
		s.CI = "failing"
	case mr.HeadPipeline.Status == "success":
		s.CI = "passing"
	}
	return s, nil
}
