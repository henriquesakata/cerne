package forge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/version"
)

// fakeCLI replaces RunCLI: it records the argv and answers by the last path
// element it sees in the args.
type fakeCLI struct {
	calls [][]string
	reply func(args []string) (string, error)
}

func (f *fakeCLI) install(t *testing.T) {
	t.Helper()
	old := RunCLI
	t.Cleanup(func() { RunCLI = old })
	var mu sync.Mutex // a forge may call in parallel (F-0599)
	RunCLI = func(_ context.Context, name string, args ...string) ([]byte, error) {
		mu.Lock()
		f.calls = append(f.calls, append([]string{name}, args...))
		mu.Unlock()
		out, err := f.reply(args)
		return []byte(out), err
	}
}

func TestParseCommitURL(t *testing.T) {
	cases := []struct{ in, host, path, sha string }{
		{"https://github.com/henriquesakata/cerne/commit/{sha}", "github.com", "henriquesakata/cerne", "{sha}"},
		{"https://git.example.com/acme/hub/commit/d2f4a4d8c", "git.example.com", "acme/hub", "d2f4a4d8c"},
		{"https://gitlab.com/acme/cerne/-/commit/abc1234", "gitlab.com", "acme/cerne", "abc1234"},
		{"https://gitlab.com/g/sub/repo/-/commit/abc1234", "gitlab.com", "g/sub/repo", "abc1234"},
	}
	for _, c := range cases {
		r, sha, ok := ParseCommitURL(c.in)
		if !ok || r.Host != c.host || r.Path != c.path || sha != c.sha {
			t.Errorf("%s: got %+v %q %v", c.in, r, sha, ok)
		}
	}
	if _, _, ok := ParseCommitURL("https://example.com/pull/3"); ok {
		t.Error("a non-commit URL must not parse")
	}
	if _, err := New("bitbucket", cases[0].in); !errors.Is(err, ErrUnknownForge) {
		t.Errorf("New(bitbucket) = %v, want ErrUnknownForge", err)
	}
}

// F-0355 crit. 2: GitHub asks gh api repos/<o>/<r>/commits/<sha>/pulls.
func TestGitHubPRForCommit(t *testing.T) {
	f := &fakeCLI{reply: func([]string) (string, error) {
		return `[{"number":12,"html_url":"https://github.com/henriquesakata/cerne/pull/12"}]`, nil
	}}
	f.install(t)
	g, _ := New("github", "https://github.com/henriquesakata/cerne/commit/{sha}")
	url, n, err := g.PRForCommit(context.Background(), "d2f4a4d8c")
	if err != nil || n != 12 || url != "https://github.com/henriquesakata/cerne/pull/12" {
		t.Fatalf("got %q %d %v", url, n, err)
	}
	if got, want := strings.Join(f.calls[0], " "), "gh api --hostname github.com repos/henriquesakata/cerne/commits/d2f4a4d8c/pulls"; got != want {
		t.Fatalf("argv = %q, want %q", got, want)
	}
	// Every host is named, the CLI default included (B-0031).
	f.calls = nil
	g, _ = New("github", "https://ghe.example/o/r/commit/{sha}")
	_, _, _ = g.PRForCommit(context.Background(), "abc1234")
	if got := strings.Join(f.calls[0], " "); got != "gh api --hostname ghe.example repos/o/r/commits/abc1234/pulls" {
		t.Fatalf("argv = %q", got)
	}
}

// F-0355 crit. 3: zero PRs, several, and a failing CLI all come back as errors
// the caller turns into the stderr line; none is a panic or a success.
func TestPRForCommitNoSingle(t *testing.T) {
	for name, tc := range map[string]struct {
		reply string
		err   error
		want  string
	}{
		"zero":  {reply: `[]`, want: "no PR contains the commit"},
		"two":   {reply: `[{"number":1,"html_url":"a"},{"number":2,"html_url":"b"}]`, want: "2 PRs contain the commit"},
		"fails": {err: errors.New("gh: Not Found (HTTP 404)"), want: "Not Found"},
		"junk":  {reply: `not json`, want: "unreadable answer"},
	} {
		t.Run(name, func(t *testing.T) {
			(&fakeCLI{reply: func([]string) (string, error) { return tc.reply, tc.err }}).install(t)
			g, _ := New("github", "https://github.com/o/r/commit/{sha}")
			_, _, err := g.PRForCommit(context.Background(), "abc1234")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if (name == "zero" || name == "two") != errors.Is(err, ErrNoSinglePR) {
				t.Fatalf("errors.Is(ErrNoSinglePR) wrong for %v", err)
			}
		})
	}
}

// F-0355 crit. 3: a call past the deadline fails with the context's error.
func TestCallTimeout(t *testing.T) {
	old := CallTimeout
	CallTimeout = 20 * time.Millisecond
	t.Cleanup(func() { CallTimeout = old })
	oldRun := RunCLI
	t.Cleanup(func() { RunCLI = oldRun })
	RunCLI = func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	g, _ := New("github", "https://github.com/o/r/commit/{sha}")
	_, _, err := g.PRForCommit(context.Background(), "abc1234")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
}

func TestGitHubOnDefaultBranch(t *testing.T) {
	for status, want := range map[string]bool{"behind": true, "identical": true, "ahead": false, "diverged": false} {
		f := &fakeCLI{reply: func(args []string) (string, error) {
			if strings.Contains(args[len(args)-1], "/compare/") {
				return `{"status":"` + status + `"}`, nil
			}
			return `{"default_branch":"main"}`, nil
		}}
		f.install(t)
		g, _ := New("github", "https://github.com/o/r/commit/{sha}")
		ok, br, err := g.OnDefaultBranch(context.Background(), "abc1234")
		if err != nil || ok != want || br != "main" {
			t.Fatalf("%s: got %v %q %v, want %v main", status, ok, br, err, want)
		}
		if got := f.calls[1][len(f.calls[1])-1]; got != "repos/o/r/compare/main...abc1234" {
			t.Fatalf("compare path = %q", got)
		}
	}
}

// F-0355 crit. 2: GitLab asks glab api with the project url-encoded.
func TestGitLabPRForCommit(t *testing.T) {
	f := &fakeCLI{reply: func([]string) (string, error) {
		return `[{"iid":7,"web_url":"https://gitlab.com/acme/cerne/-/merge_requests/7"}]`, nil
	}}
	f.install(t)
	g, _ := New("gitlab", "https://gitlab.com/acme/cerne/-/commit/{sha}")
	url, n, err := g.PRForCommit(context.Background(), "abc1234")
	if err != nil || n != 7 || !strings.HasSuffix(url, "/merge_requests/7") {
		t.Fatalf("got %q %d %v", url, n, err)
	}
	if got, want := strings.Join(f.calls[0], " "), "glab api --hostname gitlab.com projects/acme%2Fcerne/repository/commits/abc1234/merge_requests"; got != want {
		t.Fatalf("argv = %q, want %q", got, want)
	}
	f.calls = nil
	g, _ = New("gitlab", "https://git.example/g/r/-/commit/{sha}")
	_, _, _ = g.PRForCommit(context.Background(), "abc1234")
	if got := strings.Join(f.calls[0], " "); !strings.HasPrefix(got, "glab api --hostname git.example projects/g%2Fr/") {
		t.Fatalf("argv = %q", got)
	}
}

func TestGitLabOnDefaultBranch(t *testing.T) {
	for name, tc := range map[string]struct {
		mergeBase string
		want      bool
	}{"inside": {"abc1234deadbeef", true}, "outside": {"ffff0000", false}} {
		f := &fakeCLI{reply: func(args []string) (string, error) {
			if strings.Contains(args[len(args)-1], "merge_base") {
				return `{"id":"` + tc.mergeBase + `"}`, nil
			}
			return `{"default_branch":"main"}`, nil
		}}
		f.install(t)
		g, _ := New("gitlab", "https://gitlab.com/acme/cerne/-/commit/{sha}")
		ok, br, err := g.OnDefaultBranch(context.Background(), "abc1234")
		if err != nil || ok != tc.want || br != "main" {
			t.Fatalf("%s: got %v %q %v", name, ok, br, err)
		}
	}
}

// giteaServer points the Gitea client at an httptest server and fixes the
// credential helper's answer. Every request is checked for the token header
// and the User-Agent (crit. 10).
func giteaServer(t *testing.T, token string, h func(w http.ResponseWriter, r *http.Request)) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, p, basic := r.BasicAuth(); r.Header.Get("Authorization") != "token "+token && !(basic && p == token) {
			t.Errorf("Authorization = %q, want the token (header or Basic retry)", r.Header.Get("Authorization"))
		}
		if got, want := r.Header.Get("User-Agent"), "cerne/"+version.Version; got != want {
			t.Errorf("User-Agent = %q, want %q", got, want)
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	oldBase, oldCred := apiBase, CredentialFill
	t.Cleanup(func() { apiBase, CredentialFill = oldBase, oldCred })
	apiBase = func(string) string { return srv.URL + "/api/v1" }
	CredentialFill = func(context.Context, string) (string, string) { return "root", token }
}

func TestGiteaPRForCommit(t *testing.T) {
	giteaServer(t, "s3cr3t-token", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/acme/hub/commits/abc1234/pull" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"number":2150,"html_url":"https://git.example.com/acme/hub/pulls/2150"}`)
	})
	g, _ := New("gitea", "https://git.example.com/acme/hub/commit/{sha}")
	url, n, err := g.PRForCommit(context.Background(), "abc1234")
	if err != nil || n != 2150 || !strings.HasSuffix(url, "/pulls/2150") {
		t.Fatalf("got %q %d %v", url, n, err)
	}
	// No PR for the commit: Gitea answers 404, which is "zero PRs".
	_, _, err = g.PRForCommit(context.Background(), "ffff000")
	if !errors.Is(err, ErrNoSinglePR) {
		t.Fatalf("404 err = %v, want ErrNoSinglePR", err)
	}
}

// F-0355 crit. 10: no error the client returns carries the token, whatever the
// server answers or echoes.
func TestGiteaTokenNeverInErrors(t *testing.T) {
	const token = "s3cr3t-token"
	giteaServer(t, token, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, "bad credentials for "+r.Header.Get("Authorization")) // an echoing server
	})
	g, _ := New("gitea", "https://git.example.com/acme/hub/commit/{sha}")
	_, _, err := g.PRForCommit(context.Background(), "abc1234")
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("err = %v: want an error without the token", err)
	}
	_, _, err = g.OnDefaultBranch(context.Background(), "abc1234")
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("err = %v: want an error without the token", err)
	}
	// An unreachable server: the transport error must not leak either.
	origDo := HTTPDo
	HTTPDo = func(*http.Request) (*http.Response, error) {
		return nil, errors.New("dial: Authorization: token " + token)
	}
	t.Cleanup(func() { HTTPDo = origDo })
	_, _, err = g.PRForCommit(context.Background(), "abc1234")
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("transport err = %v: want an error without the token", err)
	}
}

// F-0355 crit. 10: without a credential there is no request and the reason
// names the host.
func TestGiteaNoCredentials(t *testing.T) {
	old := CredentialFill
	t.Cleanup(func() { CredentialFill = old })
	CredentialFill = func(context.Context, string) (string, string) { return "root", "" }
	oldDo := HTTPDo
	t.Cleanup(func() { HTTPDo = oldDo })
	HTTPDo = func(*http.Request) (*http.Response, error) {
		t.Fatal("request sent without a credential")
		return nil, nil
	}
	g, _ := New("gitea", "https://git.example.com/acme/hub/commit/{sha}")
	_, _, err := g.PRForCommit(context.Background(), "abc1234")
	if err == nil || err.Error() != "no credentials for git.example.com" {
		t.Fatalf("err = %v", err)
	}
}

func TestGiteaOnDefaultBranch(t *testing.T) {
	for name, tc := range map[string]struct {
		total int
		want  bool
	}{"inside": {0, true}, "outside": {3, false}} {
		giteaServer(t, "tok", func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "/compare/main...abc1234") {
				fmt.Fprintf(w, `{"total_commits":%d}`, tc.total)
				return
			}
			fmt.Fprint(w, `{"default_branch":"main"}`)
		})
		g, _ := New("gitea", "https://git.example.com/acme/hub/commit/{sha}")
		ok, br, err := g.OnDefaultBranch(context.Background(), "abc1234")
		if err != nil || ok != tc.want || br != "main" {
			t.Fatalf("%s: got %v %q %v", name, ok, br, err)
		}
	}
}

func TestParseCredential(t *testing.T) {
	out := "protocol=https\nhost=h\nusername=root\npassword=tok\n"
	if u, got := parseCredential(out); got != "tok" || u != "root" {
		t.Fatalf("got %q %q", u, got)
	}
	if _, got := parseCredential("protocol=https\n"); got != "" {
		t.Fatalf("got %q", got)
	}
}

// The helper may hold the account password, not an access token: the token
// header is refused (401) and the one retry goes as HTTP Basic (seen against
// git.example.com, 2026-11-12).
func TestGiteaBasicFallback(t *testing.T) {
	const secret = "the-account-password"
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = append(sent, r.Header.Get("Authorization"))
		if u, p, ok := r.BasicAuth(); !ok || u != "root" || p != secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if got, want := r.Header.Get("User-Agent"), "cerne/"+version.Version; got != want {
			t.Errorf("User-Agent = %q, want %q", got, want)
		}
		fmt.Fprint(w, `{"number":5,"html_url":"https://git.example.com/acme/hub/pulls/5"}`)
	}))
	t.Cleanup(srv.Close)
	oldBase, oldCred := apiBase, CredentialFill
	t.Cleanup(func() { apiBase, CredentialFill = oldBase, oldCred })
	apiBase = func(string) string { return srv.URL + "/api/v1" }
	CredentialFill = func(context.Context, string) (string, string) { return "root", secret }
	g, _ := New("gitea", "https://git.example.com/acme/hub/commit/{sha}")
	_, n, err := g.PRForCommit(context.Background(), "abc1234")
	if err != nil || n != 5 {
		t.Fatalf("got %d %v", n, err)
	}
	if len(sent) != 2 || sent[0] != "token "+secret || !strings.HasPrefix(sent[1], "Basic ") {
		t.Fatalf("attempts = %d, want token then Basic", len(sent))
	}
	// Both refused: the error is the 401, without the secret.
	CredentialFill = func(context.Context, string) (string, string) { return "root", "wrong" }
	_, _, err = g.PRForCommit(context.Background(), "abc1234")
	if err == nil || err.Error() != "gitea: HTTP 401" {
		t.Fatalf("err = %v", err)
	}
}

// B-0031: the default host is named too, so glab does not fall back to the
// GitLab host of the current directory nor gh/glab to GH_HOST/GITLAB_HOST.
func TestHostArgsAlwaysNamesTheHost(t *testing.T) {
	for _, host := range []string{"github.com", "gitlab.com", "ghe.example"} {
		got := HostArgs(host)
		if len(got) != 2 || got[0] != "--hostname" || got[1] != host {
			t.Errorf("HostArgs(%q) = %q, want [--hostname %s]", host, got, host)
		}
	}
}

func TestDeliveryLookupNamesDefaultHostDespiteEnv(t *testing.T) {
	t.Setenv("GITLAB_HOST", "gitlab.acme.example")
	t.Setenv("GH_HOST", "ghe.example.com")
	for _, tc := range []struct{ kind, url, want string }{
		{"gitlab", "https://gitlab.com/acme/cerne/-/commit/{sha}", "glab api --hostname gitlab.com "},
		{"github", "https://github.com/o/r/commit/{sha}", "gh api --hostname github.com "},
	} {
		f := &fakeCLI{reply: func([]string) (string, error) { return `[]`, nil }}
		f.install(t)
		g, _ := New(tc.kind, tc.url)
		_, _, _ = g.PRForCommit(context.Background(), "abc1234")
		if got := strings.Join(f.calls[0], " "); !strings.HasPrefix(got, tc.want) {
			t.Errorf("%s argv = %q, want prefix %q", tc.kind, got, tc.want)
		}
	}
}

// F-0488 crit. 2: the PR URL each forge writes reads back as the repository
// and the number; anything else does not parse.
func TestParsePRURL(t *testing.T) {
	cases := []struct {
		in, host, path string
		n              int
	}{
		{"https://github.com/henriquesakata/cerne/pull/158", "github.com", "henriquesakata/cerne", 158},
		{"https://gitlab.com/g/sub/repo/-/merge_requests/7", "gitlab.com", "g/sub/repo", 7},
		{"https://git.example.com/acme/hub/pulls/3", "git.example.com", "acme/hub", 3},
		{"https://github.com/o/r/pull/12/", "github.com", "o/r", 12},
	}
	for _, c := range cases {
		r, n, ok := ParsePRURL(c.in)
		if !ok || r.Host != c.host || r.Path != c.path || n != c.n {
			t.Errorf("%s: got %+v %d %v", c.in, r, n, ok)
		}
	}
	for _, bad := range []string{"https://github.com/o/r/commit/abc1234", "https://github.com/o/r/pull/x", "https://u@github.com/o/r/pull/1", "github.com/o/r/pull/1"} {
		if _, _, ok := ParsePRURL(bad); ok {
			t.Errorf("%s must not parse as a PR URL", bad)
		}
	}
}

// F-0488 crit. 2: GitHub answers merged, base and default branch in one call
// to gh api repos/<path>/pulls/<n>.
func TestGitHubPullRequest(t *testing.T) {
	for name, tc := range map[string]struct {
		reply string
		want  PullRequest
	}{
		"merged":        {`{"state":"closed","merged":true,"merged_at":"2026-11-21T14:38:57Z","base":{"ref":"main","repo":{"default_branch":"main"}}}`, PullRequest{Merged: true, Closed: true, MergedAt: "2026-11-21T14:38:57Z", Base: "main", DefaultBranch: "main"}},
		"open":          {`{"state":"open","merged":false,"merged_at":null,"base":{"ref":"main","repo":{"default_branch":"main"}}}`, PullRequest{Base: "main", DefaultBranch: "main"}},
		"closed":        {`{"state":"closed","merged":false,"merged_at":null,"base":{"ref":"main","repo":{"default_branch":"main"}}}`, PullRequest{Closed: true, Base: "main", DefaultBranch: "main"}},
		"stacked merge": {`{"state":"closed","merged":true,"merged_at":"2026-11-21T10:00:00Z","base":{"ref":"feat/a","repo":{"default_branch":"main"}}}`, PullRequest{Merged: true, Closed: true, MergedAt: "2026-11-21T10:00:00Z", Base: "feat/a", DefaultBranch: "main"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeCLI{reply: func([]string) (string, error) { return tc.reply, nil }}
			f.install(t)
			g, _ := New("github", "https://github.com/o/r/commit/{sha}")
			got, err := g.PullRequest(context.Background(), 158)
			if err != nil || got != tc.want {
				t.Fatalf("got %+v %v, want %+v", got, err, tc.want)
			}
			if argv, want := strings.Join(f.calls[0], " "), "gh api --hostname github.com repos/o/r/pulls/158"; argv != want {
				t.Fatalf("argv = %q, want %q", argv, want)
			}
		})
	}
}

// F-0488 crit. 2: GitLab reads the MR, then the project's default branch.
func TestGitLabPullRequest(t *testing.T) {
	for name, tc := range map[string]struct {
		reply string
		want  PullRequest
	}{
		"merged":        {`{"state":"merged","merged_at":"2026-11-21T14:38:57Z","target_branch":"main"}`, PullRequest{Merged: true, Closed: true, MergedAt: "2026-11-21T14:38:57Z", Base: "main", DefaultBranch: "main"}},
		"opened":        {`{"state":"opened","merged_at":null,"target_branch":"main"}`, PullRequest{Base: "main", DefaultBranch: "main"}},
		"closed":        {`{"state":"closed","merged_at":null,"target_branch":"main"}`, PullRequest{Closed: true, Base: "main", DefaultBranch: "main"}},
		"stacked merge": {`{"state":"merged","merged_at":"2026-11-21T10:00:00Z","target_branch":"feat/a"}`, PullRequest{Merged: true, Closed: true, MergedAt: "2026-11-21T10:00:00Z", Base: "feat/a", DefaultBranch: "main"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeCLI{reply: func(args []string) (string, error) {
				if strings.HasSuffix(args[len(args)-1], "/merge_requests/7") {
					return tc.reply, nil
				}
				return `{"default_branch":"main"}`, nil
			}}
			f.install(t)
			g, _ := New("gitlab", "https://gitlab.com/acme/cerne/-/commit/{sha}")
			got, err := g.PullRequest(context.Background(), 7)
			if err != nil || got != tc.want {
				t.Fatalf("got %+v %v, want %+v", got, err, tc.want)
			}
			if argv, want := strings.Join(f.calls[0], " "), "glab api --hostname gitlab.com projects/acme%2Fcerne/merge_requests/7"; argv != want {
				t.Fatalf("argv = %q, want %q", argv, want)
			}
		})
	}
}

// F-0488 crit. 2: Gitea answers like GitHub, over its HTTP API.
func TestGiteaPullRequest(t *testing.T) {
	for name, tc := range map[string]struct {
		reply string
		want  PullRequest
	}{
		"merged":        {`{"state":"closed","merged":true,"merged_at":"2026-11-21T14:38:57Z","base":{"ref":"main","repo":{"default_branch":"main"}}}`, PullRequest{Merged: true, Closed: true, MergedAt: "2026-11-21T14:38:57Z", Base: "main", DefaultBranch: "main"}},
		"open":          {`{"state":"open","merged":false,"base":{"ref":"main","repo":{"default_branch":"main"}}}`, PullRequest{Base: "main", DefaultBranch: "main"}},
		"closed":        {`{"state":"closed","merged":false,"base":{"ref":"main","repo":{"default_branch":"main"}}}`, PullRequest{Closed: true, Base: "main", DefaultBranch: "main"}},
		"stacked merge": {`{"state":"closed","merged":true,"merged_at":"2026-11-21T10:00:00Z","base":{"ref":"feat/a","repo":{"default_branch":"main"}}}`, PullRequest{Merged: true, Closed: true, MergedAt: "2026-11-21T10:00:00Z", Base: "feat/a", DefaultBranch: "main"}},
	} {
		t.Run(name, func(t *testing.T) {
			giteaServer(t, "tok", func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/repos/acme/hub/pulls/3" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprint(w, tc.reply)
			})
			g, _ := New("gitea", "https://git.example.com/acme/hub/commit/{sha}")
			got, err := g.PullRequest(context.Background(), 3)
			if err != nil || got != tc.want {
				t.Fatalf("got %+v %v, want %+v", got, err, tc.want)
			}
		})
	}
}

// stateString renders a PRState with its pointers read, for comparison.
func stateString(s PRState) string {
	m, b := "nil", "nil"
	if s.Mergeable != nil {
		m = fmt.Sprint(*s.Mergeable)
	}
	if s.Behind != nil {
		b = fmt.Sprint(*s.Behind)
	}
	return fmt.Sprintf("open=%v base=%s head=%s ci=%s failing=%v mergeable=%s behind=%s", s.Open, s.Base, s.Head, s.CI, s.Failing, m, b)
}

// GitHub reads the PR, then the compare against its base and the check runs
// and statuses of its head commit; a closed PR costs one call.
// F-0599 crit. 3
func TestGitHubPRState(t *testing.T) {
	const pull = `{"state":"open","mergeable":%s,"base":{"ref":"main"},"head":{"sha":"abc1234"}}`
	for name, tc := range map[string]struct {
		mergeable, runs, statuses, want string
	}{
		"check failed": {"true", `[{"name":"build","status":"completed","conclusion":"failure"},{"name":"lint","status":"completed","conclusion":"success"},{"name":"e2e","status":"completed","conclusion":"timed_out"}]`, `[]`,
			"open=true base=main head=abc1234 ci=failing failing=[build e2e] mergeable=true behind=3"},
		"same name in a run and a status": {"true", `[{"name":"build","status":"completed","conclusion":"failure"},{"name":"build","status":"completed","conclusion":"cancelled"}]`, `[{"context":"build","state":"failure"},{"context":"lint","state":"error"}]`,
			"open=true base=main head=abc1234 ci=failing failing=[build lint] mergeable=true behind=3"},
		"status error": {"false", `[{"name":"build","status":"completed","conclusion":"success"}]`, `[{"context":"web-build","state":"error"}]`,
			"open=true base=main head=abc1234 ci=failing failing=[web-build] mergeable=false behind=3"},
		"status pending": {"true", `[{"name":"build","status":"completed","conclusion":"success"}]`, `[{"context":"deploy","state":"pending"}]`,
			"open=true base=main head=abc1234 ci=pending failing=[] mergeable=true behind=3"},
		"run in progress": {"true", `[{"name":"build","status":"in_progress","conclusion":null}]`, `[]`,
			"open=true base=main head=abc1234 ci=pending failing=[] mergeable=true behind=3"},
		"all green": {"true", `[{"name":"build","status":"completed","conclusion":"success"},{"name":"docs","status":"completed","conclusion":"skipped"}]`, `[{"context":"ci","state":"success"}]`,
			"open=true base=main head=abc1234 ci=passing failing=[] mergeable=true behind=3"},
		"no checks, mergeability not computed": {"null", `[]`, `[]`,
			"open=true base=main head=abc1234 ci=none failing=[] mergeable=nil behind=3"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeCLI{reply: func(args []string) (string, error) {
				switch p := args[len(args)-1]; p {
				case "repos/o/r/pulls/7":
					return fmt.Sprintf(pull, tc.mergeable), nil
				case "repos/o/r/compare/main...abc1234":
					return `{"behind_by":3,"ahead_by":2}`, nil
				case "repos/o/r/commits/abc1234/check-runs?per_page=100":
					return `{"total_count":1,"check_runs":` + tc.runs + `}`, nil
				case "repos/o/r/commits/abc1234/status?per_page=100":
					return `{"state":"x","statuses":` + tc.statuses + `}`, nil
				default:
					return "", errors.New("unexpected path " + p)
				}
			}}
			f.install(t)
			g, _ := New("github", "https://github.com/o/r/commit/{sha}")
			got, err := g.PRState(context.Background(), 7)
			if err != nil || stateString(got) != tc.want {
				t.Fatalf("got %s, %v\nwant %s", stateString(got), err, tc.want)
			}
		})
	}
	f := &fakeCLI{reply: func([]string) (string, error) {
		return `{"state":"closed","merged":true,"base":{"ref":"main"},"head":{"sha":"abc1234"}}`, nil
	}}
	f.install(t)
	g, _ := New("github", "https://github.com/o/r/commit/{sha}")
	if got, err := g.PRState(context.Background(), 7); err != nil || got.Open || len(f.calls) != 1 {
		t.Fatalf("closed PR: got %s, %v after %d calls; want not open after 1", stateString(got), err, len(f.calls))
	}
}

// GitLab answers everything in the one MR call with the diverged count.
// F-0599 crit. 5
func TestGitLabPRState(t *testing.T) {
	const mr = `{"state":"%s","target_branch":"main","sha":"abc1234","has_conflicts":%s,"diverged_commits_count":4,"head_pipeline":%s}`
	for name, tc := range map[string]struct {
		state, conflicts, pipeline, want string
	}{
		"conflicts, pipeline failed": {"opened", "true", `{"status":"failed"}`, "open=true base=main head=abc1234 ci=failing failing=[] mergeable=false behind=4"},
		"pipeline passed":            {"opened", "false", `{"status":"success"}`, "open=true base=main head=abc1234 ci=passing failing=[] mergeable=true behind=4"},
		"pipeline running":           {"opened", "false", `{"status":"running"}`, "open=true base=main head=abc1234 ci=pending failing=[] mergeable=true behind=4"},
		"no pipeline":                {"opened", "false", `null`, "open=true base=main head=abc1234 ci=none failing=[] mergeable=true behind=4"},
		"merged":                     {"merged", "false", `null`, "open=false base= head= ci= failing=[] mergeable=nil behind=nil"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeCLI{reply: func([]string) (string, error) {
				return fmt.Sprintf(mr, tc.state, tc.conflicts, tc.pipeline), nil
			}}
			f.install(t)
			g, _ := New("gitlab", "https://gitlab.com/acme/cerne/-/commit/{sha}")
			got, err := g.PRState(context.Background(), 7)
			if err != nil || stateString(got) != tc.want {
				t.Fatalf("got %s, %v\nwant %s", stateString(got), err, tc.want)
			}
			if len(f.calls) != 1 {
				t.Fatalf("%d calls, want 1", len(f.calls))
			}
			if argv, want := strings.Join(f.calls[0], " "), "glab api --hostname gitlab.com projects/acme%2Fcerne/merge_requests/7?include_diverged_commits_count=true"; argv != want {
				t.Fatalf("argv = %q, want %q", argv, want)
			}
		})
	}
}

// Gitea reads the PR, the combined status of its head commit and the base
// commits the head lacks.
// F-0599 crit. 4
func TestGiteaPRState(t *testing.T) {
	for name, tc := range map[string]struct {
		mergeable, status, want string
	}{
		"status failure": {"false", `{"state":"failure","total_count":2,"statuses":[{"context":"ci / web-build","state":"failure"},{"context":"ci / lint","state":"success"}]}`,
			"open=true base=main head=abc1234 ci=failing failing=[ci / web-build] mergeable=false behind=5"},
		"same context twice": {"false", `{"state":"failure","total_count":2,"statuses":[{"context":"ci / build","state":"failure"},{"context":"ci / build","state":"error"}]}`,
			"open=true base=main head=abc1234 ci=failing failing=[ci / build] mergeable=false behind=5"},
		"status warning": {"true", `{"state":"warning","total_count":1,"statuses":[{"context":"ci / lint","state":"warning"}]}`,
			"open=true base=main head=abc1234 ci=passing failing=[] mergeable=true behind=5"},
		"status pending": {"true", `{"state":"pending","total_count":1,"statuses":[{"context":"ci / build","state":"pending"}]}`,
			"open=true base=main head=abc1234 ci=pending failing=[] mergeable=true behind=5"},
		"no status": {"true", `{"state":"","total_count":0,"statuses":null}`,
			"open=true base=main head=abc1234 ci=none failing=[] mergeable=true behind=5"},
	} {
		t.Run(name, func(t *testing.T) {
			giteaServer(t, "tok", func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/repos/acme/hub/pulls/3":
					fmt.Fprintf(w, `{"state":"open","mergeable":%s,"base":{"ref":"main"},"head":{"sha":"abc1234"}}`, tc.mergeable)
				case "/api/v1/repos/acme/hub/commits/abc1234/status":
					fmt.Fprint(w, tc.status)
				case "/api/v1/repos/acme/hub/compare/abc1234...main":
					fmt.Fprint(w, `{"total_commits":5}`)
				default:
					http.NotFound(w, r)
				}
			})
			g, _ := New("gitea", "https://git.example.com/acme/hub/commit/{sha}")
			got, err := g.PRState(context.Background(), 3)
			if err != nil || stateString(got) != tc.want {
				t.Fatalf("got %s, %v\nwant %s", stateString(got), err, tc.want)
			}
		})
	}
	var paths []string
	giteaServer(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		fmt.Fprint(w, `{"state":"closed","merged":true,"base":{"ref":"main"},"head":{"sha":"abc1234"}}`)
	})
	g, _ := New("gitea", "https://git.example.com/acme/hub/commit/{sha}")
	if got, err := g.PRState(context.Background(), 3); err != nil || got.Open || len(paths) != 1 {
		t.Fatalf("closed PR: got %s, %v after %v; want not open after one call", stateString(got), err, paths)
	}
}

// The three reads after the PR hang on its head commit alone and run in
// parallel: an open PR costs two round trips of gh, not four, inside the 5 s
// of cerne next (measured on the cerne repository: four in a row took 4.7 s).
// F-0599 crit. 6
func TestGitHubPRStateReadsInParallel(t *testing.T) {
	var mu sync.Mutex
	arrived := 0
	all := make(chan struct{})
	f := &fakeCLI{reply: func(args []string) (string, error) {
		p := args[len(args)-1]
		if p == "repos/o/r/pulls/7" {
			return `{"state":"open","mergeable":true,"base":{"ref":"main"},"head":{"sha":"abc1234"}}`, nil
		}
		mu.Lock()
		if arrived++; arrived == 3 {
			close(all)
		}
		mu.Unlock()
		select {
		case <-all:
		case <-time.After(2 * time.Second):
			return "", errors.New("the reads after the PR ran one at a time")
		}
		switch {
		case strings.Contains(p, "/compare/"):
			return `{"behind_by":1}`, nil
		case strings.Contains(p, "/check-runs"):
			return `{"check_runs":[]}`, nil
		}
		return `{"statuses":[]}`, nil
	}}
	f.install(t)
	g, _ := New("github", "https://github.com/o/r/commit/{sha}")
	got, err := g.PRState(context.Background(), 7)
	if err != nil || stateString(got) != "open=true base=main head=abc1234 ci=none failing=[] mergeable=true behind=1" {
		t.Fatalf("got %s, %v", stateString(got), err)
	}
}
