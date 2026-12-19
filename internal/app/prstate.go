package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/forge"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// PRStateBudget bounds the whole PR read of one cerne next (F-0599 crit. 6);
// a variable so a test can shrink it.
var PRStateBudget = 5 * time.Second

// PRStatus is one open delivery PR as cerne next shows it (F-0599). A nil
// Mergeable or Behind is a value the forge did not give.
type PRStatus struct {
	URL       string   `json:"url"`
	Base      string   `json:"base"`
	CI        string   `json:"ci"`
	Failing   []string `json:"failing"`
	Mergeable *bool    `json:"mergeable"`
	Behind    *int     `json:"behind"`
}

// Line is the text cerne next prints under the card (crit. 1): at most three
// failed checks named; a lag the forge did not give reads "?".
func (s PRStatus) Line() string {
	ci := "CI " + s.CI
	if len(s.Failing) > 0 {
		ci += " (" + strings.Join(s.Failing[:min(3, len(s.Failing))], ", ") + ")"
	}
	merge := "mergeability unknown"
	if s.Mergeable != nil {
		merge = "conflicts"
		if *s.Mergeable {
			merge = "mergeable"
		}
	}
	behind := "?"
	if s.Behind != nil {
		behind = strconv.Itoa(*s.Behind)
	}
	return fmt.Sprintf("%s: %s · %s · %s behind %s", s.URL, ci, merge, behind, s.Base)
}

// ReadPRStates asks the [delivery] forge about every delivery PR of cards:
// each PR once, all at once, under one PRStateBudget (crit. 6). It returns
// the open PRs by card id, and the stderr line when any read failed (crit. 8).
// A PR the credential guard of forgeOnOrigin refuses is never asked and never
// mentioned (crit. 7). No retry, no cache: a PR with no answer in time has no
// state.
func ReadPRStates(cfg project.Config, projDir string, cards []store.Feature) (map[string][]PRStatus, string) {
	if cfg.Delivery.Forge == "" {
		return nil, ""
	}
	type job struct {
		url string
		f   forge.DeliveryForge
		n   int
	}
	var jobs []job
	seen := map[string]bool{}
	guard := map[forge.Repo]forge.DeliveryForge{} // one origin check per repository
	for _, c := range cards {
		for _, u := range c.DeliveryMRs() {
			repo, n, ok := forge.ParsePRURL(u)
			if !ok || seen[u] {
				continue
			}
			seen[u] = true
			f, checked := guard[repo]
			if !checked {
				f, _ = forgeOnOrigin(cfg, projDir, repo, "the PR")
				guard[repo] = f
			}
			if f != nil {
				jobs = append(jobs, job{u, f, n})
			}
		}
	}
	if len(jobs) == 0 {
		return nil, ""
	}

	ctx, cancel := context.WithTimeout(context.Background(), PRStateBudget)
	defer cancel()
	type answer struct {
		i   int
		st  forge.PRState
		err error
	}
	// Buffered: a forge that answers after the budget never blocks.
	ch := make(chan answer, len(jobs))
	for i, j := range jobs {
		go func() {
			st, err := j.f.PRState(ctx, j.n)
			ch <- answer{i, st, err}
		}()
	}
	got := make([]*answer, len(jobs))
wait:
	for range jobs {
		select {
		case a := <-ch:
			got[a.i] = &a
		case <-ctx.Done():
			break wait
		}
	}
	// select picks at random among ready cases: an answer already buffered
	// when the budget ran out still counts.
drain:
	for {
		select {
		case a := <-ch:
			got[a.i] = &a
		default:
			break drain
		}
	}

	open := map[string]PRStatus{}
	failed, first := 0, ""
	for i, j := range jobs {
		a := got[i]
		if a == nil {
			a = &answer{err: ctx.Err()} // no answer within the budget
		}
		switch {
		case a.err != nil:
			if failed++; failed == 1 {
				first = reasonOf(a.err)
				if ctx.Err() != nil && errors.Is(a.err, context.DeadlineExceeded) {
					first = fmt.Sprintf("timed out after %s", PRStateBudget)
				}
			}
		case a.st.Open:
			open[j.url] = PRStatus{URL: j.url, Base: a.st.Base, CI: a.st.CI, Failing: append([]string{}, a.st.Failing...), Mergeable: a.st.Mergeable, Behind: a.st.Behind}
		}
	}
	states := map[string][]PRStatus{}
	for _, c := range cards {
		for _, u := range c.DeliveryMRs() {
			if s, ok := open[u]; ok {
				states[c.ID] = append(states[c.ID], s)
			}
		}
	}
	note := ""
	if failed > 0 {
		note = fmt.Sprintf("cerne: PR state not read for %d PR(s): %s", failed, first)
	}
	return states, note
}

// mergedPRWindow is how far back cerne next looks for a merged PR that cites
// a card still in development (F-0650).
const mergedPRWindow = 30 * 24 * time.Hour

// ReadMergedPRs finds, for each in-development card, the PR the [delivery]
// forge lists as merged recently whose head branch cites the card's id as a
// whole word, case-insensitive: such a card has its delivery on the default
// branch and misses only complete and the accept (F-0650). One forge call per
// project, under PRStateBudget. No forge, or one the credential guard refuses,
// is silence; a failed read is the stderr line.
func ReadMergedPRs(cfg project.Config, projDir string, cards []store.Feature) (map[string]forge.MergedPR, string) {
	if cfg.Delivery.Forge == "" {
		return nil, ""
	}
	cards = slices.DeleteFunc(slices.Clone(cards), func(c store.Feature) bool { return c.State != domain.StateInDevelopment })
	repo, _, ok := forge.ParseCommitURL(cfg.Delivery.CommitURL)
	if len(cards) == 0 || !ok {
		return nil, ""
	}
	f, _ := forgeOnOrigin(cfg, projDir, repo, "the PR")
	if f == nil {
		return nil, ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), PRStateBudget)
	defer cancel()
	prs, err := f.MergedSince(ctx, time.Now().Add(-mergedPRWindow))
	if err != nil {
		return nil, "cerne: merged PRs not read: " + reasonOf(err)
	}
	out := map[string]forge.MergedPR{}
	for _, c := range cards {
		cites := regexp.MustCompile(`(?i)(?:^|[^a-z0-9])` + regexp.QuoteMeta(c.ID) + `(?:[^a-z0-9]|$)`)
		for _, pr := range prs {
			if cites.MatchString(pr.Branch) {
				out[c.ID] = pr
				break
			}
		}
	}
	return out, ""
}
