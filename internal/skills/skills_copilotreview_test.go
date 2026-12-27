package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

const reviewRel = ".github/instructions/cerne-review.instructions.md"

// TestCopilotInstructionsExcludeCodeReview: F-0639 crit. 1
func TestCopilotInstructionsExcludeCodeReview(t *testing.T) {
	got := copilotInstructions("x/SKILL.md")
	head := "---\ndescription: cerne project rules — work registration discipline\napplyTo: \"**\"\nexcludeAgent: \"code-review\"\n---\n"
	if !strings.HasPrefix(got, head) {
		t.Fatalf("frontmatter wrong:\n%s", got)
	}
	body := "\n" + hooks.RegisterRules + "\n\ncerne authoring guide: before creating or managing cerne features, decisions or references, read `x/SKILL.md`.\n"
	if got[len(head):] != body {
		t.Fatalf("body changed:\n%s", got[len(head):])
	}
}

// TestCopilotReviewInstructionsText: F-0639 crit. 2, 3
func TestCopilotReviewInstructionsText(t *testing.T) {
	got := copilotReviewInstructions()
	if !strings.HasPrefix(got, "---\n") || !strings.Contains(got, "applyTo: \"**\"\n") || !strings.Contains(got, "excludeAgent: \"cloud-agent\"\n") {
		t.Fatalf("frontmatter wrong:\n%s", got)
	}
	for _, bad := range []string{"cerne feature new", "work registration discipline"} {
		if strings.Contains(got, bad) {
			t.Errorf("review text carries the registration rules: %q", bad)
		}
	}
	for _, want := range []string{
		"F-0123", "B-0123", "T-0123", "title", "branch name", "description",
		"cerne MCP server", "`show`", `"Acceptance criteria"`,
		`"criterion N"`,
		"docs.lock", ".docs/", "cards", "specs", "work registration",
		"say once", "no acceptance criteria",
		"These instructions are for reviewing a pull request",
		// The critic's pass before the live round (F-0639): precedence of the
		// id, the fallback when show fails, only the spec's criteria, nothing
		// invented, the documentation exception, where to say it once.
		"title first", "only in the changed code", "the call fails", "no numbered criteria",
		"not the plan", "cannot judge from the diff", "unless a numbered criterion is about it",
		"in the review summary",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("review text lacks %q", want)
		}
	}
}

// TestSkillInstallCopilotReviewFile: F-0639 crit. 2
func TestSkillInstallCopilotReviewFile(t *testing.T) {
	status := func(rs []Result) Status {
		for _, r := range rs {
			if r.Path == reviewRel {
				return r.Status
			}
		}
		t.Fatalf("no result for %s: %+v", reviewRel, rs)
		return ""
	}
	dir := t.TempDir()
	path := filepath.Join(dir, filepath.FromSlash(reviewRel))
	rs, _ := Install(dir, hooks.ProviderCopilot)
	if status(rs) != StatusCreated || read(t, path) != copilotReviewInstructions() {
		t.Fatalf("not created with the rendering: %+v", rs)
	}
	rs, _ = Install(dir, hooks.ProviderCopilot)
	if status(rs) != StatusUnchanged {
		t.Fatalf("second run: %+v", rs)
	}
	if err := os.WriteFile(path, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, _ = Install(dir, hooks.ProviderCopilot)
	if status(rs) != StatusUpdated || read(t, path) != copilotReviewInstructions() {
		t.Fatalf("edited file not rewritten whole: %+v", rs)
	}

	dir = t.TempDir()
	outside := filepath.Join(t.TempDir(), "x.md")
	if err := os.WriteFile(outside, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".github", "instructions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, filepath.FromSlash(reviewRel))); err != nil {
		t.Skip("symlinks unavailable")
	}
	rs, _ = Install(dir, hooks.ProviderCopilot)
	if status(rs) != StatusSkipped || read(t, outside) != "keep" {
		t.Fatalf("symlink written through: %+v", rs)
	}
	if _, err := os.Stat(filepath.Join(dir, ".github", "instructions", "cerne.instructions.md")); err != nil {
		t.Fatalf("registration file not written beside the skipped one: %v", err)
	}
}

// TestCopilotReviewWrittenWithInstructions: F-0639 crit. 6
func TestCopilotReviewWrittenWithInstructions(t *testing.T) {
	cases := map[string]func(string) ([]Result, error){
		"Install":          func(d string) ([]Result, error) { return Install(d, hooks.ProviderCopilot) },
		"InstallProviders": func(d string) ([]Result, error) { return InstallProviders(d, hooks.ProviderCopilot) },
		"InstallExcept": func(d string) ([]Result, error) {
			return InstallExcept(d, []string{".claude/skills/" + guideName}, hooks.ProviderClaude, hooks.ProviderCopilot)
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			rs, err := run(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, rel := range []string{".github/instructions/cerne.instructions.md", reviewRel} {
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
					t.Errorf("%s missing: %v", rel, err)
				}
			}
			for _, r := range rs {
				if r.Path == reviewRel && r.Agent != hooks.ProviderCopilot {
					t.Errorf("agent = %q", r.Agent)
				}
			}
		})
	}
}

// TestCopilotReviewState: F-0639 crit. 5
func TestCopilotReviewState(t *testing.T) {
	dir := t.TempDir()
	if got := CopilotReviewState(dir); got != hooks.FileMissing {
		t.Fatalf("empty project: %q", got)
	}
	for _, s := range Stale(dir) {
		if strings.Contains(s, "copilot") {
			t.Fatalf("stale names copilot in an empty project: %v", s)
		}
	}
	if _, err := Install(dir, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	if got := CopilotReviewState(dir); got != hooks.FileOK {
		t.Fatalf("after install: %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(reviewRel)), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := CopilotReviewState(dir); got != hooks.FileDivergent {
		t.Fatalf("edited: %q", got)
	}
	if !strings.Contains(strings.Join(Stale(dir), "|"), "copilot review instructions") {
		t.Fatalf("Stale = %v", Stale(dir))
	}
}
