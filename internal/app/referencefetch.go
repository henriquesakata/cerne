package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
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
	resp, err := fetch(ctx, url)
	if err != nil {
		return FetchedSource{}, fmt.Errorf("%w: %s: %v", ErrFetchFailed, url, err)
	}
	if resp.Status < 200 || resp.Status > 299 {
		return FetchedSource{}, fmt.Errorf("%w: %s answered status %d", ErrFetchFailed, url, resp.Status)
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
