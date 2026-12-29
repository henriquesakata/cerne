package guide_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// F-0769 crit. 14: no shipped text teaches the removed channel: skill, guide,
// --help (the strings in the Go sources), installed hooks and documentation.
// Tests, testdata and history are not shipped; .claude and .docs are this
// repository's own installed copies and documents.
func TestNoShippedTextTeachesTheChannel(t *testing.T) {
	gone := regexp.MustCompile(`(?i)cerne msg|project.channel|permanent channel|channel message|canal do projeto|canal permanente|channel\.human_name|copilot-wake`)
	exempt := []string{"CHANGELOG.md", "docs/benchmark/", ".docs/", ".claude/", "internal/refresh/", "ui/dist/"}
	out, err := exec.Command("git", "-C", "../..", "ls-files", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Skipf("not a git checkout: %v", err)
	}
	for _, f := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if slices.ContainsFunc(exempt, func(p string) bool { return strings.HasPrefix(f, p) }) ||
			strings.HasSuffix(f, "_test.go") || strings.Contains(f, ".test.") || strings.Contains(f, "testdata/") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("../..", f))
		if err != nil {
			continue // deleted in the working tree
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if m := gone.FindString(line); m != "" {
				t.Errorf("%s:%d still says %q", f, i+1, m)
			}
		}
	}
}

// F-0769 crit. 16: the CHANGELOG says what left, what to use instead and how to
// delete a tracked extension.
func TestChangelogExplainsTheChannelRemoval(t *testing.T) {
	raw, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(raw), "The project channel is gone")
	if !ok {
		t.Fatal("no entry for the removed channel")
	}
	entry, _, _ := strings.Cut(strings.ReplaceAll(after, "\r\n", "\n"), "\n## [")
	for _, want := range []string{"cerne msg", "channel.human_name", "claude --resume", "own app", "copied", "git rm .github/extensions/cerne/extension.mjs"} {
		if !strings.Contains(entry, want) {
			t.Errorf("the entry lacks %q", want)
		}
	}
}
