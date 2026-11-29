package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	neturl "net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// Why a source could not be fetched (F-0531).
var (
	ErrFetchFailed        = errors.New("fetch failed")
	ErrUnsupportedContent = errors.New("unsupported content type")
	ErrVideoURL           = errors.New("video URL")
)

// FetchedSource is the title and body `reference new --fetch` records.
type FetchedSource struct{ Title, Body string }

// FetchReferenceBody downloads url and turns it into a reference body: a one
// line header (origin and date, in the project's docs language) over the
// text of the page.
func FetchReferenceBody(ctx context.Context, url string, fetch Fetcher, lang doclang.Lang, now time.Time) (FetchedSource, error) {
	if isVideoURL(url) {
		return FetchedSource{}, fmt.Errorf("%w: %s is a video, and its speech is not in the page: "+
			"register it from a transcript with `cerne reference new --url <video> --file <transcript>`; "+
			"the optional watch skill makes the transcript (install: npx skills add bradautomates/claude-video -g --skill watch)",
			ErrVideoURL, url)
	}
	if m := githubRoot.FindStringSubmatch(url); m != nil {
		return fetchGitHubReadme(ctx, m[1], m[2], fetch, lang, now)
	}
	resp, err := getOK(ctx, url, fetch)
	if err != nil {
		return FetchedSource{}, err
	}
	if resp.Truncated {
		return FetchedSource{}, fmt.Errorf("%w: %s is larger than the 5 MiB cap", ErrFetchFailed, url)
	}
	mt, _, _ := mime.ParseMediaType(resp.ContentType)
	if mt != "text/html" && mt != "application/xhtml+xml" {
		return FetchedSource{}, fmt.Errorf("%w: %s is %q, only HTML pages are read", ErrUnsupportedContent, url, mt)
	}
	return FetchedSource{
		Title: htmlTitle(resp.Body),
		Body:  sourceHeader(lang, "page", now) + "\n\n" + htmlVisibleText(resp.Body),
	}, nil
}

// sourceHeader is the line that opens a fetched body. kind is "page" or "README".
func sourceHeader(lang doclang.Lang, kind string, now time.Time) string {
	day := now.Format("2006-01-02")
	if lang == doclang.EN {
		return "> Source: " + kind + " · fetched " + day
	}
	if kind == "page" {
		kind = "página"
	}
	return "> Fonte: " + kind + " · coletada em " + day
}

// htmlTitle is the text of the first <title>, whitespace collapsed.
func htmlTitle(body []byte) string {
	z := html.NewTokenizer(bytes.NewReader(body))
	inTitle := false
	var sb strings.Builder
	for {
		switch z.Next() {
		case html.ErrorToken:
			return strings.Join(strings.Fields(sb.String()), " ")
		case html.StartTagToken:
			if name, _ := z.TagName(); string(name) == "title" {
				inTitle = true
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == "title" && inTitle {
				return strings.Join(strings.Fields(sb.String()), " ")
			}
		case html.TextToken:
			if inTitle {
				sb.Write(z.Text())
			}
		}
	}
}

// githubAPIBase is swappable in tests.
var githubAPIBase = "https://api.github.com"

// isVideoURL reports a YouTube, youtu.be or Vimeo host. It looks at the host
// only, so no request is needed to refuse.
func isVideoURL(raw string) bool {
	u, err := neturl.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	host = strings.TrimPrefix(host, "m.")
	return host == "youtube.com" || host == "youtu.be" || host == "vimeo.com"
}

// githubRoot matches a repository's root page: owner and repo, nothing deeper.
var githubRoot = regexp.MustCompile(`^https?://(?:www\.)?github\.com/([\w.-]+)/([\w.-]+?)(?:\.git)?/?$`)

// getOK fetches url and wraps a transport error or a non-2xx status in ErrFetchFailed.
func getOK(ctx context.Context, url string, fetch Fetcher) (FetchResponse, error) {
	resp, err := fetch(ctx, url)
	if err != nil {
		return FetchResponse{}, fmt.Errorf("%w: %s: %v", ErrFetchFailed, url, err)
	}
	if resp.Status < 200 || resp.Status > 299 {
		return FetchResponse{}, fmt.Errorf("%w: %s answered status %d (a 403 from the GitHub API can be its hourly limit: retry later or use --file)", ErrFetchFailed, url, resp.Status)
	}
	return resp, nil
}

// fetchGitHubReadme reads a repository's name, description and README through
// the public API: two requests, no token.
func fetchGitHubReadme(ctx context.Context, owner, repo string, fetch Fetcher, lang doclang.Lang, now time.Time) (FetchedSource, error) {
	api := githubAPIBase + "/repos/" + owner + "/" + repo
	meta, err := getOK(ctx, api, fetch)
	if err != nil {
		return FetchedSource{}, err
	}
	var info struct {
		FullName    string `json:"full_name"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(meta.Body, &info); err != nil {
		return FetchedSource{}, fmt.Errorf("%w: %s: %v", ErrFetchFailed, api, err)
	}
	rd, err := getOK(ctx, api+"/readme", fetch)
	if err != nil {
		return FetchedSource{}, err
	}
	var file struct {
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal(rd.Body, &file); err != nil || file.Encoding != "base64" {
		return FetchedSource{}, fmt.Errorf("%w: %s/readme is not a base64 README", ErrFetchFailed, api)
	}
	text, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(file.Content, "\n", ""))
	if err != nil {
		return FetchedSource{}, fmt.Errorf("%w: %s/readme: %v", ErrFetchFailed, api, err)
	}
	title := info.FullName
	if title == "" {
		title = owner + "/" + repo
	}
	if info.Description != "" {
		title += " — " + info.Description
	}
	return FetchedSource{Title: title, Body: sourceHeader(lang, "README", now) + "\n\n" + string(text)}, nil
}
