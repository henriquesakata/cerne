package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// fakeFetch serves canned responses by URL and records every call. It never
// touches the network.
type fakeFetch struct {
	pages map[string]FetchResponse
	calls []string
}

func (f *fakeFetch) fetch(_ context.Context, url string) (FetchResponse, error) {
	f.calls = append(f.calls, url)
	r, ok := f.pages[url]
	if !ok {
		return FetchResponse{Status: 404, ContentType: "text/plain"}, nil
	}
	return r, nil
}

var fetchDay = time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)

const articleHTML = `<html><head><title>
  A Study of Things  </title><style>p{}</style></head><body>
<nav>Home About</nav><script>var x=1</script><p>First   paragraph.</p><p>Second one.</p><footer>Copyright</footer></body></html>`

func htmlResp(body string) FetchResponse {
	return FetchResponse{Status: 200, ContentType: "text/html; charset=utf-8", Body: []byte(body)}
}

// F-0531 crit. 1 and 2: the body is a source header over the text
// htmlVisibleText sees, and the title is the page's <title>.
func TestFetchReferenceBody_HTML(t *testing.T) {
	const u = "https://example.com/article"
	for _, tc := range []struct {
		lang   doclang.Lang
		header string
	}{
		{doclang.PT, "> Fonte: página · coletada em 2026-11-29"},
		{doclang.EN, "> Source: page · fetched 2026-11-29"},
	} {
		f := &fakeFetch{pages: map[string]FetchResponse{u: htmlResp(articleHTML)}}
		got, err := FetchReferenceBody(context.Background(), u, f.fetch, tc.lang, fetchDay)
		if err != nil {
			t.Fatalf("%s: %v", tc.lang, err)
		}
		if got.Title != "A Study of Things" {
			t.Errorf("%s: title %q", tc.lang, got.Title)
		}
		want := tc.header + "\n\n" + htmlVisibleText([]byte(articleHTML))
		if got.Body != want {
			t.Errorf("%s: body\n%q\nwant\n%q", tc.lang, got.Body, want)
		}
		if strings.Contains(got.Body, "var x") {
			t.Errorf("%s: script text in body", tc.lang)
		}
	}
}

// F-0531 crit. 5: a failed download is a typed error that says why.
func TestFetchReferenceBody_Failures(t *testing.T) {
	const u = "https://example.com/x"
	for _, tc := range []struct {
		name string
		resp FetchResponse
		want error
		said string
	}{
		{"404", FetchResponse{Status: 404, ContentType: "text/html"}, ErrFetchFailed, "404"},
		{"zip", FetchResponse{Status: 200, ContentType: "application/zip", Body: []byte("PK")}, ErrUnsupportedContent, "application/zip"},
		{"too big", FetchResponse{Status: 200, ContentType: "text/html", Body: []byte("<p>x</p>"), Truncated: true}, ErrFetchFailed, "5 MiB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeFetch{pages: map[string]FetchResponse{u: tc.resp}}
			_, err := FetchReferenceBody(context.Background(), u, f.fetch, doclang.EN, fetchDay)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if !strings.Contains(err.Error(), tc.said) {
				t.Fatalf("message %q does not say %q", err, tc.said)
			}
		})
	}
	// a transport error is a failed fetch too
	_, err := FetchReferenceBody(context.Background(), u, func(context.Context, string) (FetchResponse, error) {
		return FetchResponse{}, errors.New("dial tcp: no route")
	}, doclang.EN, fetchDay)
	if !errors.Is(err, ErrFetchFailed) || !strings.Contains(err.Error(), "no route") {
		t.Fatalf("transport error = %v", err)
	}
}
