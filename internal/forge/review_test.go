package forge

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

var since = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)

// answerByPath makes a fake gh/glab answer with the reply whose key the argv's
// path ends with.
func answerByPath(replies map[string]string) func([]string) (string, error) {
	return func(args []string) (string, error) {
		path := args[len(args)-1]
		for k, v := range replies {
			if strings.HasSuffix(path, k) {
				return v, nil
			}
		}
		return "", fmt.Errorf("unexpected call %v", args)
	}
}

// F-0632 crit. 1, 7: GitHub reads the line comments, the general ones and the
// review summaries, and says who is a bot and who wrote the PR.
func TestGitHubReviewComments(t *testing.T) {
	f := &fakeCLI{reply: answerByPath(map[string]string{
		"/pulls/12": `{"user":{"login":"henrique"}}`,
		"/pulls/12/comments?per_page=100": `[{"user":{"login":"rev","type":"User"},"body":"wrap the error with %w","path":"a.go","line":7,"html_url":"https://github.com/o/r/pull/12#discussion_r1"},
			{"user":{"login":"henrique","type":"User"},"body":"done","path":"a.go","line":7,"html_url":"https://github.com/o/r/pull/12#discussion_r2"}]`,
		"/issues/12/comments?per_page=100": `[{"user":{"login":"copilot-bot[bot]","type":"Bot"},"body":"nit: name","html_url":"https://github.com/o/r/pull/12#issuecomment-3"}]`,
		"/pulls/12/reviews?per_page=100":   `[{"user":{"login":"rev","type":"User"},"body":"","html_url":"x"},{"user":{"login":"rev","type":"User"},"body":"needs the mark","html_url":"https://github.com/o/r/pull/12#pullrequestreview-4"}]`,
	})}
	f.install(t)
	g, _ := New("github", "https://github.com/o/r/commit/{sha}")
	got, err := g.ReviewComments(context.Background(), 12)
	if err != nil {
		t.Fatal(err)
	}
	want := []ReviewComment{
		{Author: "rev", Body: "wrap the error with %w", Path: "a.go", Line: 7, URL: "https://github.com/o/r/pull/12#discussion_r1"},
		{Author: "henrique", ByPRAuthor: true, Body: "done", Path: "a.go", Line: 7, URL: "https://github.com/o/r/pull/12#discussion_r2"},
		{Author: "copilot-bot[bot]", Bot: true, Body: "nit: name", URL: "https://github.com/o/r/pull/12#issuecomment-3"},
		{Author: "rev", Body: "needs the mark", URL: "https://github.com/o/r/pull/12#pullrequestreview-4"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// F-0632 crit. 1, 7: only PRs merged into the default branch since the date.
func TestGitHubMergedSince(t *testing.T) {
	f := &fakeCLI{reply: answerByPath(map[string]string{
		"/pulls?state=closed&sort=updated&direction=desc&per_page=100": `[
		 {"number":3,"html_url":"https://github.com/o/r/pull/3","merged_at":"2026-12-10T10:00:00Z","head":{"ref":"feat/f-0618-x"},"base":{"ref":"main","repo":{"default_branch":"main"}}},
		 {"number":2,"html_url":"https://github.com/o/r/pull/2","merged_at":"2026-12-01T10:00:00Z","base":{"ref":"main","repo":{"default_branch":"main"}}},
		 {"number":4,"html_url":"https://github.com/o/r/pull/4","merged_at":null,"base":{"ref":"main","repo":{"default_branch":"main"}}},
		 {"number":5,"html_url":"https://github.com/o/r/pull/5","merged_at":"2026-12-10T10:00:00Z","base":{"ref":"feat/x","repo":{"default_branch":"main"}}}]`,
	})}
	f.install(t)
	g, _ := New("github", "https://github.com/o/r/commit/{sha}")
	got, err := g.MergedSince(context.Background(), since)
	if err != nil || fmt.Sprint(got) != fmt.Sprint([]MergedPR{{3, "https://github.com/o/r/pull/3", "feat/f-0618-x"}}) {
		t.Fatalf("got %+v %v", got, err)
	}
}

// F-0632 crit. 1, 7: GitLab notes: system notes are left out, a diff note
// carries its file and line, the link is the MR's with the note anchor.
func TestGitLabReviewComments(t *testing.T) {
	f := &fakeCLI{reply: answerByPath(map[string]string{
		"/merge_requests/9": `{"author":{"username":"henrique"},"web_url":"https://gitlab.com/g/p/-/merge_requests/9"}`,
		"/merge_requests/9/notes?per_page=100&sort=asc": `[
		 {"id":1,"body":"added 2 commits","system":true,"author":{"username":"henrique"}},
		 {"id":2,"body":"wrap with %w","system":false,"author":{"username":"rev"},"position":{"new_path":"a.go","new_line":7}},
		 {"id":3,"body":"ok","system":false,"author":{"username":"henrique"}},
		 {"id":4,"body":"style","system":false,"author":{"username":"ci_bot"}}]`,
	})}
	f.install(t)
	g, _ := New("gitlab", "https://gitlab.com/g/p/-/commit/{sha}")
	got, err := g.ReviewComments(context.Background(), 9)
	if err != nil {
		t.Fatal(err)
	}
	u := "https://gitlab.com/g/p/-/merge_requests/9#note_"
	want := []ReviewComment{
		{Author: "rev", Body: "wrap with %w", Path: "a.go", Line: 7, URL: u + "2"},
		{Author: "henrique", ByPRAuthor: true, Body: "ok", URL: u + "3"},
		{Author: "ci_bot", Bot: true, Body: "style", URL: u + "4"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestGitLabMergedSince(t *testing.T) {
	f := &fakeCLI{reply: func(args []string) (string, error) {
		if p := args[len(args)-1]; strings.HasSuffix(p, "g%2Fp") {
			return `{"default_branch":"main"}`, nil
		} else if strings.Contains(p, "/merge_requests?state=merged&updated_after=2026-12-08T00%3A00%3A00Z") {
			return `[{"iid":9,"web_url":"https://gitlab.com/g/p/-/merge_requests/9","merged_at":"2026-12-10T10:00:00Z","target_branch":"main","source_branch":"feat/f-0633-y"},
			 {"iid":8,"web_url":"https://gitlab.com/g/p/-/merge_requests/8","merged_at":"2026-12-09T10:00:00Z","target_branch":"feat/x"},
			 {"iid":7,"web_url":"https://gitlab.com/g/p/-/merge_requests/7","merged_at":"2026-12-01T10:00:00Z","target_branch":"main"}]`, nil
		}
		return "", fmt.Errorf("unexpected call %v", args)
	}}
	f.install(t)
	g, _ := New("gitlab", "https://gitlab.com/g/p/-/commit/{sha}")
	got, err := g.MergedSince(context.Background(), since)
	if err != nil || fmt.Sprint(got) != fmt.Sprint([]MergedPR{{9, "https://gitlab.com/g/p/-/merge_requests/9", "feat/f-0633-y"}}) {
		t.Fatalf("got %+v %v", got, err)
	}
}

// F-0632 crit. 1, 7: Gitea over a fake HTTP server, with the review comments
// read through each review.
func TestGiteaReviewComments(t *testing.T) {
	giteaServer(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/api/v1/repos/acme/hub") {
		case "/pulls/5":
			fmt.Fprint(w, `{"user":{"login":"henrique"}}`)
		case "/issues/5/comments":
			fmt.Fprint(w, `[{"user":{"login":"rev"},"body":"general","html_url":"https://git.example.com/acme/hub/pulls/5#issuecomment-1"}]`)
		case "/pulls/5/reviews":
			fmt.Fprint(w, `[{"id":77,"user":{"login":"rev"},"body":"summary","html_url":"https://git.example.com/acme/hub/pulls/5#issuecomment-2"}]`)
		case "/pulls/5/reviews/77/comments":
			fmt.Fprint(w, `[{"user":{"login":"henrique"},"body":"line one","path":"a.go","position":7,"html_url":"https://git.example.com/acme/hub/pulls/5#issuecomment-3"}]`)
		default:
			http.NotFound(w, r)
		}
	})
	g, _ := New("gitea", "https://git.example.com/acme/hub/commit/{sha}")
	got, err := g.ReviewComments(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	u := "https://git.example.com/acme/hub/pulls/5#issuecomment-"
	want := []ReviewComment{
		{Author: "rev", Body: "general", URL: u + "1"},
		{Author: "rev", Body: "summary", URL: u + "2"},
		{Author: "henrique", ByPRAuthor: true, Body: "line one", Path: "a.go", URL: u + "3"}, // position is a diff offset, not a file line
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// F-0632 crit. 7: GitLab project and group bots are bots; a person is not.
func TestIsBot(t *testing.T) {
	for login, want := range map[string]bool{
		"project_12_bot_ab12cd34": true, "group_7_bot_ff00": true, "project_12_bot": true,
		"dependabot[bot]": true, "ci-bot": true, "ci_bot": true,
		"alice": false, "project_manager": false, "group_leader": false, "robot_fan": false,
	} {
		if got := isBot(login, ""); got != want {
			t.Errorf("isBot(%q) = %v, want %v", login, got, want)
		}
	}
}

func TestGiteaMergedSince(t *testing.T) {
	giteaServer(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/acme/hub/pulls" || r.URL.Query().Get("state") != "closed" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `[
		 {"number":6,"html_url":"https://git.example.com/acme/hub/pulls/6","merged":true,"merged_at":"2026-12-10T10:00:00Z","head":{"ref":"feat/f-0640-z"},"base":{"ref":"main","repo":{"default_branch":"main"}}},
		 {"number":5,"html_url":"https://git.example.com/acme/hub/pulls/5","merged":false,"merged_at":null,"base":{"ref":"main","repo":{"default_branch":"main"}}},
		 {"number":4,"html_url":"https://git.example.com/acme/hub/pulls/4","merged":true,"merged_at":"2026-12-01T10:00:00Z","base":{"ref":"main","repo":{"default_branch":"main"}}}]`)
	})
	g, _ := New("gitea", "https://git.example.com/acme/hub/commit/{sha}")
	got, err := g.MergedSince(context.Background(), since)
	if err != nil || fmt.Sprint(got) != fmt.Sprint([]MergedPR{{6, "https://git.example.com/acme/hub/pulls/6", "feat/f-0640-z"}}) {
		t.Fatalf("got %+v %v", got, err)
	}
}
