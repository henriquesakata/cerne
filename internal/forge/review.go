package forge

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// What the three forges give for a comment, read into one shape (F-0632).
type reviewUser struct {
	Login string `json:"login"`
	Type  string `json:"type"`
}

type hubComment struct {
	User    reviewUser `json:"user"`
	Body    string     `json:"body"`
	Path    string     `json:"path"`
	Line    int        `json:"line"`
	HTMLURL string     `json:"html_url"`
}

// gitlabBot is the name GitLab gives a project or group access-token bot.
var gitlabBot = regexp.MustCompile(`^(?:project|group)_\d+_bot(?:_|$)`)

// isBot is the forge's word when it gives one (GitHub's user type), else the
// naming convention bots follow.
func isBot(login, typ string) bool {
	l := strings.ToLower(login)
	return typ == "Bot" || gitlabBot.MatchString(l) || strings.HasSuffix(l, "[bot]") || strings.HasSuffix(l, "-bot") || strings.HasSuffix(l, "_bot")
}

func (c hubComment) comment(prAuthor string) (ReviewComment, bool) {
	if strings.TrimSpace(c.Body) == "" {
		return ReviewComment{}, false
	}
	return ReviewComment{Author: c.User.Login, Bot: isBot(c.User.Login, c.User.Type), ByPRAuthor: c.User.Login == prAuthor,
		Body: c.Body, Path: c.Path, Line: c.Line, URL: c.HTMLURL}, true
}

type hubListed struct {
	Number   int    `json:"number"`
	HTMLURL  string `json:"html_url"`
	MergedAt string `json:"merged_at"`
	Head     struct {
		Ref string `json:"ref"`
	} `json:"head"`
	Base struct {
		Ref  string `json:"ref"`
		Repo struct {
			DefaultBranch string `json:"default_branch"`
		} `json:"repo"`
	} `json:"base"`
}

// mergedAfter reports whether the RFC 3339 stamp is set and not before since.
func mergedAfter(stamp string, since time.Time) bool {
	t, err := time.Parse(time.RFC3339, stamp)
	return err == nil && !t.Before(since)
}

func hubMerged(list []hubListed, since time.Time) []MergedPR {
	var out []MergedPR
	for _, p := range list {
		if mergedAfter(p.MergedAt, since) && p.Base.Ref == p.Base.Repo.DefaultBranch {
			out = append(out, MergedPR{p.Number, p.HTMLURL, p.Head.Ref})
		}
	}
	return out
}

func (g github) ReviewComments(ctx context.Context, n int) ([]ReviewComment, error) {
	var pr struct {
		User reviewUser `json:"user"`
	}
	if err := g.api(ctx, &pr, fmt.Sprintf("/pulls/%d", n)); err != nil {
		return nil, err
	}
	var out []ReviewComment
	for _, kind := range []string{"pulls/%d/comments", "issues/%d/comments", "pulls/%d/reviews"} {
		var list []hubComment
		if err := g.api(ctx, &list, "/"+fmt.Sprintf(kind, n)+"?per_page=100"); err != nil {
			return nil, err
		}
		for _, c := range list {
			if rc, ok := c.comment(pr.User.Login); ok {
				out = append(out, rc)
			}
		}
	}
	return out, nil
}

func (g github) MergedSince(ctx context.Context, since time.Time) ([]MergedPR, error) {
	var list []hubListed
	if err := g.api(ctx, &list, "/pulls?state=closed&sort=updated&direction=desc&per_page=100"); err != nil {
		return nil, err
	}
	return hubMerged(list, since), nil
}

func (g gitlab) ReviewComments(ctx context.Context, n int) ([]ReviewComment, error) {
	var mr struct {
		Author struct {
			Username string `json:"username"`
		} `json:"author"`
		WebURL string `json:"web_url"`
	}
	if err := g.api(ctx, &mr, fmt.Sprintf("/merge_requests/%d", n)); err != nil {
		return nil, err
	}
	var notes []struct {
		ID     int    `json:"id"`
		Body   string `json:"body"`
		System bool   `json:"system"`
		Author struct {
			Username string `json:"username"`
		} `json:"author"`
		Position *struct {
			NewPath string `json:"new_path"`
			NewLine int    `json:"new_line"`
		} `json:"position"`
	}
	if err := g.api(ctx, &notes, fmt.Sprintf("/merge_requests/%d/notes?per_page=100&sort=asc", n)); err != nil {
		return nil, err
	}
	var out []ReviewComment
	for _, x := range notes {
		if x.System || strings.TrimSpace(x.Body) == "" {
			continue
		}
		c := ReviewComment{Author: x.Author.Username, Bot: isBot(x.Author.Username, ""), ByPRAuthor: x.Author.Username == mr.Author.Username,
			Body: x.Body, URL: fmt.Sprintf("%s#note_%d", mr.WebURL, x.ID)}
		if x.Position != nil {
			c.Path, c.Line = x.Position.NewPath, x.Position.NewLine
		}
		out = append(out, c)
	}
	return out, nil
}

func (g gitlab) MergedSince(ctx context.Context, since time.Time) ([]MergedPR, error) {
	var r struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := g.api(ctx, &r, ""); err != nil {
		return nil, err
	}
	var list []struct {
		IID          int    `json:"iid"`
		WebURL       string `json:"web_url"`
		MergedAt     string `json:"merged_at"`
		TargetBranch string `json:"target_branch"`
		SourceBranch string `json:"source_branch"`
	}
	q := "/merge_requests?state=merged&updated_after=" + url.QueryEscape(since.UTC().Format(time.RFC3339)) + "&per_page=100"
	if err := g.api(ctx, &list, q); err != nil {
		return nil, err
	}
	var out []MergedPR
	for _, m := range list {
		if mergedAfter(m.MergedAt, since) && m.TargetBranch == r.DefaultBranch {
			out = append(out, MergedPR{m.IID, m.WebURL, m.SourceBranch})
		}
	}
	return out, nil
}

// ReviewComments reads the PR, its general comments and each review with the
// line comments it carries: one call per review, as Gitea has no flat list.
func (g gitea) ReviewComments(ctx context.Context, n int) ([]ReviewComment, error) {
	var pr struct {
		User reviewUser `json:"user"`
	}
	if err := g.get(ctx, &pr, fmt.Sprintf("/pulls/%d", n)); err != nil {
		return nil, err
	}
	var out []ReviewComment
	add := func(list []hubComment) {
		for _, c := range list {
			if rc, ok := c.comment(pr.User.Login); ok {
				out = append(out, rc)
			}
		}
	}
	var general []hubComment
	if err := g.get(ctx, &general, fmt.Sprintf("/issues/%d/comments", n)); err != nil {
		return nil, err
	}
	add(general)
	var reviews []struct {
		hubComment
		ID int `json:"id"`
	}
	if err := g.get(ctx, &reviews, fmt.Sprintf("/pulls/%d/reviews", n)); err != nil {
		return nil, err
	}
	for _, r := range reviews {
		add([]hubComment{r.hubComment})
		// The line comment's position is an offset in the diff, not a line of
		// the file: Line stays unset rather than name a wrong one.
		var lines []hubComment
		if err := g.get(ctx, &lines, fmt.Sprintf("/pulls/%d/reviews/%d/comments", n, r.ID)); err != nil {
			return nil, err
		}
		add(lines)
	}
	return out, nil
}

func (g gitea) MergedSince(ctx context.Context, since time.Time) ([]MergedPR, error) {
	var list []hubListed
	if err := g.get(ctx, &list, "/pulls?state=closed&sort=recentupdate&limit=50"); err != nil {
		return nil, err
	}
	return hubMerged(list, since), nil
}
