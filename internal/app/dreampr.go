package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/forge"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// AddDreamPRs reads the review comments of the PRs merged in the pass's window
// and adds one summary per PR with something to say, id "pr:<n>", next to the
// sessions' (F-0632). The PRs are the ones the forge lists as merged into the
// default branch and the ones the project's features delivered. It never
// fails: a forge that does not answer, a missing credential or no forge at all
// leave the pass with what it had and say so in PRsLeftOut and PRsWhy.
func AddDreamPRs(ctx context.Context, pass *DreamPass, cfg project.Config, projDir, repoDir string) {
	fail := func(why string) {
		if pass.PRsWhy == "" {
			pass.PRsWhy = why
		}
	}
	repo, _, ok := forge.ParseCommitURL(cfg.Delivery.CommitURL)
	if cfg.Delivery.Forge == "" || !ok {
		fail("no forge is configured in [delivery]")
		return
	}
	fg, reason := forgeOnOrigin(cfg, projDir, repo, "the repository")
	if fg == nil {
		fail(reason)
		return
	}
	prs, err := fg.MergedSince(ctx, pass.Since)
	if err != nil {
		fail("PR list unavailable: " + reasonOf(err))
	}
	// The PRs the features delivered join the listed ones once, when the forge
	// says they merged inside the window.
	features, _ := store.LoadAllFeatures(repoDir)
	events, _ := store.ReadEvents(repoDir)
	for _, f := range features {
		if !deliveredInWindow(events, f.ID, pass.Since, pass.Until) {
			continue
		}
		for _, u := range f.DeliveryMRs() {
			r, n, ok := forge.ParsePRURL(u)
			if !ok || r != repo || slices.ContainsFunc(prs, func(p forge.MergedPR) bool { return p.N == n }) {
				continue
			}
			pr, err := fg.PullRequest(ctx, n)
			if err != nil {
				pass.PRsLeftOut++
				fail(fmt.Sprintf("PR #%d: %s", n, reasonOf(err)))
				continue
			}
			if t, err := time.Parse(time.RFC3339, pr.MergedAt); pr.Merged && pr.Base == pr.DefaultBranch && err == nil && !t.Before(pass.Since) && isHTTPURL(u) {
				prs = append(prs, forge.MergedPR{N: n, URL: u})
			}
		}
	}
	slices.SortFunc(prs, func(a, b forge.MergedPR) int { return a.N - b.N })
	for _, pr := range prs {
		comments, err := fg.ReviewComments(ctx, pr.N)
		if err != nil {
			pass.PRsLeftOut++
			fail(fmt.Sprintf("PR #%d: %s", pr.N, reasonOf(err)))
			continue
		}
		pass.PRs++
		if s, ok := prSummary(pr, comments); ok {
			pass.Sessions = append(pass.Sessions, s)
		}
	}
}

// deliveredInWindow reports whether the feature was delivered, completed or
// accepted between since and until: an older delivery's PR is not asked about.
func deliveredInWindow(events []domain.Event, id string, since, until time.Time) bool {
	return slices.ContainsFunc(events, func(e domain.Event) bool {
		return e.EntityID == id && !e.At.Before(since) && !e.At.After(until) &&
			slices.Contains([]string{"feature.delivered", "feature.completed", "feature.accepted"}, e.Type)
	})
}

// A PR's digest keeps the first dreamPRMaxLines comments, each cut to
// dreamPRMaxLine characters, as the session digests are bounded too.
const (
	dreamPRMaxLines = 30
	dreamPRMaxLine  = 500
)

// prSummary is the digest of a PR: one line per comment of a reviewer, the
// PR author's own left out, a bot's marked. Every line is redacted here, and
// each keeps the link of its comment.
func prSummary(pr forge.MergedPR, comments []forge.ReviewComment) (DreamSession, bool) {
	s := DreamSession{ID: fmt.Sprintf("pr:%d", pr.N)}
	if isHTTPURL(pr.URL) {
		s.URL = pr.URL
	}
	var b strings.Builder
	kept, over := 0, 0
	for _, c := range comments {
		body := oneLine(c.Body)
		if c.ByPRAuthor || body == "" {
			continue
		}
		if kept == dreamPRMaxLines {
			over++
			continue
		}
		kept++
		if r := []rune(body); len(r) > dreamPRMaxLine {
			body = string(r[:dreamPRMaxLine]) + "…"
		}
		who := c.Author
		if c.Bot {
			who += " (bot)"
		}
		if c.Path != "" {
			who += fmt.Sprintf(" (%s", c.Path)
			if c.Line > 0 {
				who += fmt.Sprintf(":%d", c.Line)
			}
			who += ")"
		}
		line := RedactSecrets(who + ": " + body)
		l := DreamLink{Text: line}
		if isHTTPURL(c.URL) {
			l.URL = c.URL
		}
		s.Links = append(s.Links, l)
		b.WriteString("- " + line + "\n")
	}
	if b.Len() == 0 {
		return DreamSession{}, false
	}
	if over > 0 {
		fmt.Fprintf(&b, "(%d more comment(s) left out)\n", over)
	}
	s.Text = fmt.Sprintf("Review comments on merged PR #%d:\n%s", pr.N, b.String())
	return s, true
}
