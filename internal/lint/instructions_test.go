package lint

import (
	"strings"
	"testing"
)

func instrFindings(path, text string, exists func(string) bool) []Finding {
	return InstructionFindings([]InstructionFile{{Path: path, Text: text}}, exists)
}

func never(string) bool { return false }

// F-0539 crit. 2
func TestInstructionBrokenPathForms(t *testing.T) {
	text := strings.Join([]string{
		"# Guide",                      // 1
		"See [the doc](docs/gone.md).", // 2 link
		"@docs/imported.md",            // 3 import
		"Read `docs/inline/gone.md`.",  // 4 inline code
		"[anchor](docs/anchor.md#sec)", // 5 anchor stripped
		"Plain `README.md` mention.",   // 6 no slash: not a citation
	}, "\n")
	got := instrFindings("AGENTS.md", text, never)
	want := map[int]string{2: "docs/gone.md", 3: "docs/imported.md", 4: "docs/inline/gone.md", 5: "docs/anchor.md"}
	if len(got) != len(want) {
		t.Fatalf("findings = %+v", got)
	}
	for _, f := range got {
		if f.Rule != RuleInstructionBrokenPath || f.File != "AGENTS.md" || !strings.Contains(f.Detail, want[f.Line]) {
			t.Errorf("unexpected finding %+v", f)
		}
	}
}

// F-0539 crit. 2
func TestInstructionBrokenPathResolvesFromFolderThenRoot(t *testing.T) {
	exists := func(rel string) bool { return rel == "sub/a.md" || rel == "root/b.md" }
	text := "[a](a.md) [b](root/b.md) [c](c.md)"
	got := instrFindings("sub/CLAUDE.md", text, exists)
	if len(got) != 1 || !strings.Contains(got[0].Detail, "c.md") {
		t.Errorf("findings = %+v", got)
	}
}

// F-0539 crit. 3
func TestInstructionBrokenPathExclusions(t *testing.T) {
	text := strings.Join([]string{
		"[u](https://example.com/x.md)",
		"[m](mailto:a@b.c)",
		"[abs](/etc/x.md)",
		"[home](~/x.md)",
		"[p1](docs/<name>.md)",
		"[p2](docs/{id}.md)",
		"[p3](docs/*.md)",
		"[p4](docs/...md)",
		"[p5](docs/NNN_x.md)",
		"[p6](docs/vX.Y.md)",
		"[ign](.docs/CONTEXT.md)",
		"```",
		"[fenced](docs/fenced.md)",
		"```",
		"<!-- cerne:authoring-guide:begin (managed by `cerne skill install`; do not edit) -->",
		"[managed](docs/managed.md)",
		"<!-- cerne:authoring-guide:end -->",
		"[real](docs/real.md)",
	}, "\n")
	exists := func(rel string) bool { return rel == ".docs/CONTEXT.md" }
	got := instrFindings("CLAUDE.md", text, exists)
	if len(got) != 1 || got[0].Line != 18 || !strings.Contains(got[0].Detail, "docs/real.md") {
		t.Errorf("findings = %+v", got)
	}
}

// F-0539 crit. 6
func TestInstructionRulesAreAdvisoryAndRanked(t *testing.T) {
	for _, r := range []string{RuleInstructionBrokenPath, RuleInstructionFileLagging} {
		if !Advisory(r) || Blocking(Finding{Rule: r}) {
			t.Errorf("%s must be advisory", r)
		}
		found := false
		for _, o := range RuleOrder {
			found = found || o == r
		}
		if !found {
			t.Errorf("%s missing from RuleOrder", r)
		}
		if _, ok := ruleRank[r]; !ok {
			t.Errorf("%s missing from ruleRank", r)
		}
	}
}
