package guide_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

const (
	recordEntry = "When should I record what I learned?"
	mergeEntry  = "What happened to the cerne-self-learning skill?"
)

// F-0758 crit. 9: both questions, in both languages, get their entry first.
func TestRecordAndMergeQuestionsRankFirst(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for question, want := range map[string]string{
		"when should I record what I learned?":             recordEntry,
		"quando devo registrar o que aprendi?":             recordEntry,
		"what happened to the cerne-self-learning skill?":  mergeEntry,
		"o que aconteceu com a skill cerne-self-learning?": mergeEntry,
	} {
		got := guide.Search(corpus, question, 1)
		if len(got) != 1 || got[0].Source != "faq" || !strings.HasPrefix(got[0].Title, want) {
			t.Errorf("%q: rank 1 is %+v, want %q", question, got, want)
		}
	}
}

// selfLearningExempt are the shipped files that may still name the merged
// skill: history, and the code that removes its folder or says it did.
var selfLearningExempt = []string{
	"CHANGELOG.md",
	"docs/benchmark/diffs/",
	"internal/refresh/",           // lists what releases wrote
	"internal/skills/retired.go", // removes the folder
	"internal/cli/updatecmd.go",  // says it was removed or is left over
}

// F-0758 crit. 8: no shipped text points to the merged skill as one in use.
// Tests and testdata are not shipped.
func TestNoShippedTextPointsToSelfLearning(t *testing.T) {
	out, err := exec.Command("git", "-C", "../..", "ls-files", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Skipf("not a git checkout: %v", err)
	}
	for _, f := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		exempt := slices.ContainsFunc(selfLearningExempt, func(p string) bool { return strings.HasPrefix(f, p) })
		if exempt || strings.HasSuffix(f, "_test.go") || strings.Contains(f, ".test.") || strings.Contains(f, "testdata/") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("../..", f))
		if err != nil {
			continue // deleted in the working tree
		}
		entry := ""
		for i, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "## Q: ") {
				entry = strings.TrimPrefix(line, "## Q: ")
			}
			// The FAQ entry about the merge is where the old name is explained.
			if f == "internal/guide/faq.md" && strings.HasPrefix(entry, mergeEntry) {
				continue
			}
			if strings.Contains(strings.ToLower(line), "self-learning") {
				t.Errorf("%s:%d still names the merged skill: %.100s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}
