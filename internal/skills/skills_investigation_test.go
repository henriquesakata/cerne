package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCerneAuthoringInvestigationLeavesATrail pins F-0635 crit. 1: the work
// guide and SKILL.md tell an investigation to log each finding and close with
// its conclusion (a research --informs W-… cited in the note, or the note
// itself); research.md says a research covers an investigation without the web.
func TestCerneAuthoringInvestigationLeavesATrail(t *testing.T) {
	refs := references(t)
	skill, err := os.ReadFile(filepath.Join("..", "..", "skills", "cerne-authoring", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	for file, passages := range map[string][]string{
		"SKILL.md": {"Investigating? `cerne work log W-… \"<finding>\"` each finding; close with the conclusion (`--note` or research `--informs W-…`)"},
		"work-and-handoffs.md": {
			"In an investigation or a troubleshooting, record each finding on the work as it appears — `cerne work log W-… \"<finding>\"`",
			"`cerne research new \"<question>\" --file <body.md> --informs W-…`",
			"cited in `cerne work done W-… --note \"<conclusion, see Q-NNNN>\"`, or a `--note` that carries the conclusion itself",
		},
		"research.md": {
			"A research is not only a web search.",
			"logs, a heap or thread dump, the code, a screenshot of an error",
			"its `## Method` names those sources",
			"`--informs W-NNNN`",
		},
	} {
		text := refs[file]
		if file == "SKILL.md" {
			text = string(skill)
		}
		for _, p := range passages {
			if !strings.Contains(text, p) {
				t.Errorf("%s lacks %q", file, p)
			}
		}
	}
}
