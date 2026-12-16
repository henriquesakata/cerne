package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/forge"
	"github.com/henriquesakata/cerne/internal/project"
)

// dreamForgeProject is a dream project with a github [delivery] forge, the
// fake one installed, and dream.review_feedback as asked.
func dreamForgeProject(t *testing.T, f *cliFakeForge, reviewFeedback bool) (projDir string) {
	t.Helper()
	projDir, _ = dreamPassProject(t, "delegation")
	path := filepath.Join(projDir, ".cernerc")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rc := "\n[delivery]\nforge = \"github\"\ncommit_url = \"https://github.com/o/r/commit/{sha}\"\n"
	if err := os.WriteFile(path, append(data, rc...), 0o644); err != nil {
		t.Fatal(err)
	}
	oldSlug := dreamCLISlug(projDir)
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://github.com/o/r.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", projDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	// git init changes how the main checkout reads (a resolved path): the
	// sessions follow it.
	projects := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects")
	if newSlug := dreamCLISlug(projDir); newSlug != oldSlug {
		if err := os.Rename(filepath.Join(projects, oldSlug), filepath.Join(projects, newSlug)); err != nil {
			t.Fatal(err)
		}
	}
	old := app.NewDeliveryForge
	t.Cleanup(func() { app.NewDeliveryForge = old })
	app.NewDeliveryForge = func(string, string) (forge.DeliveryForge, error) { return f, nil }
	if reviewFeedback {
		if err := project.SetSetting(projDir, "dream.review_feedback", project.ScopeProject, "true"); err != nil {
			t.Fatal(err)
		}
	}
	return projDir
}

const prAnswer = `[{"kind":"new","scope":"project","text":"Wrap errors with %w.","reason":"in 2 PRs and a session",` +
	`"excerpts":[{"session":"sess-a","text":"always run go test, never make test"},` +
	`{"session":"pr:3","text":"wrap the error with %w"},{"session":"pr:4","text":"wrap the error with %w"}]}]`

func twoPRs() *cliFakeForge {
	return &cliFakeForge{
		merged: nowMerged(3, 4),
		reviews: map[int][]forge.ReviewComment{
			3: {{Author: "rev", Body: "wrap the error with %w", Path: "a.go", Line: 7, URL: "https://github.com/o/r/pull/3#discussion_r1"}},
			4: {{Author: "rev", Body: "please wrap the error with %w", URL: "https://github.com/o/r/pull/4#issuecomment-2"}},
		},
	}
}

func nowMerged(ns ...int) (out []forge.MergedPR) {
	for _, n := range ns {
		out = append(out, forge.MergedPR{N: n, URL: "https://github.com/o/r/pull/" + string(rune('0'+n))})
	}
	return out
}

// F-0632 crit. 1, 4, 5: the pass reads the PRs, says how many, the prompt
// carries them, a pattern in 2 PRs and 1 session is queued and `pending` shows
// the PR excerpt with the comment's link.
func TestDreamReadsMergedPRsAndPendingShowsTheLink(t *testing.T) {
	projDir := dreamForgeProject(t, twoPRs(), true)
	out, err := execCerne(t, "dream", "--dir", projDir)
	if err != nil || !strings.Contains(out, "PR reviews: 2 read, 0 left out.") {
		t.Fatalf("dream: %v\n%s", err, out)
	}
	prompt, _ := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(dreamPromptRel)))
	if !strings.Contains(string(prompt), "pr:3") || !strings.Contains(string(prompt), "rev (a.go:7): wrap the error with %w") {
		t.Fatalf("the prompt lacks the PRs:\n%s", prompt)
	}
	if err := os.WriteFile(filepath.Join(projDir, filepath.FromSlash(dreamAnswerRel)), []byte(prAnswer), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "dream", "--ingest", "--dir", projDir); err != nil || !strings.Contains(out, "Queued 1 project") {
		t.Fatalf("ingest: %v\n%s", err, out)
	}
	out, err = execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil || !strings.Contains(out, `pr:3  https://github.com/o/r/pull/3#discussion_r1: "wrap the error with %w"`) || !strings.Contains(out, "pull/4#issuecomment-2") || !strings.Contains(out, "3 sources (1 session, 2 PRs)") {
		t.Fatalf("pending: %v\n%s", err, out)
	}
	js, _ := execCerne(t, "dream", "pending", "--json", "--dir", projDir)
	if !strings.Contains(js, `"url": "https://github.com/o/r/pull/3#discussion_r1"`) {
		t.Fatalf("pending --json lacks the link:\n%s", js)
	}
}

// F-0632 crit. 6: a forge that fails costs the pass only the PRs, and the
// output says how many and why.
func TestDreamWithAFailingForgeGoesOnWithTheSessions(t *testing.T) {
	f := twoPRs()
	f.reviewErr = map[int]error{4: os.ErrDeadlineExceeded}
	projDir := dreamForgeProject(t, f, true)
	out, err := execCerne(t, "dream", "--dir", projDir)
	if err != nil || !strings.Contains(out, "PR reviews: 1 read, 1 left out (PR #4:") || !strings.Contains(out, "3 session(s) read") {
		t.Fatalf("one PR fails: %v\n%s", err, out)
	}
	f = &cliFakeForge{mergedErr: os.ErrDeadlineExceeded}
	projDir = dreamForgeProject(t, f, true)
	out, err = execCerne(t, "dream", "--dir", projDir)
	if err != nil || !strings.Contains(out, "PR reviews: not read (PR list unavailable") || !strings.Contains(out, "3 session(s) read") {
		t.Fatalf("forge down: %v\n%s", err, out)
	}
}

// F-0632 crit. 6, 8: with dream.review_feedback off the forge is never asked
// and the pass says nothing about PRs.
func TestDreamWithoutReviewFeedbackNeverAsksTheForge(t *testing.T) {
	f := twoPRs()
	projDir := dreamForgeProject(t, f, false)
	out, err := execCerne(t, "dream", "--dir", projDir)
	if err != nil || strings.Contains(out, "PR reviews") || f.calls != 0 {
		t.Fatalf("dream: %v, %d forge call(s)\n%s", err, f.calls, out)
	}
}

// F-0632 crit. 6: whatever a PR read, a reason the pass has is on the line.
func TestDreamPRLineAlwaysCarriesTheReason(t *testing.T) {
	got := dreamPRLine(app.DreamPass{PRs: 1, PRsWhy: "PR list unavailable: gh: HTTP 502"})
	if !strings.Contains(got, "1 read") || !strings.Contains(got, "PR list unavailable: gh: HTTP 502") {
		t.Fatalf("line = %q", got)
	}
}

// F-0632 crit. 6: with no session to read, the "nothing to read" line counts
// the PRs it looked at too.
func TestDreamNothingToReadCountsThePRs(t *testing.T) {
	f := &cliFakeForge{
		merged:  nowMerged(3),
		reviews: map[int][]forge.ReviewComment{3: {{Author: "me", ByPRAuthor: true, Body: "only me", URL: "https://github.com/o/r/pull/3#c"}}},
	}
	projDir := dreamForgeProject(t, f, true)
	if err := os.RemoveAll(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects")); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "dream", "--dir", projDir)
	if err != nil || !strings.Contains(out, "Nothing to read: 0 session(s) and 1 merged PR(s) of this project in the last 7 days") {
		t.Fatalf("dream: %v\n%s", err, out)
	}
}
