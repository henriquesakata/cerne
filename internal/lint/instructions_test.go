package lint

import (
	"strings"
	"testing"
	"time"
)

func instrFindings(path, text string, exists func(string) bool) []Finding {
	return InstructionFindings([]InstructionFile{{Path: path, Text: text}}, exists, nil)
}

// F-0539 crit. 3: a citation that escapes the project stays out of the lint
// and out of the git batch, so it cannot abort the ignored paths after it.
func TestInstructionEscapingPathStaysOutOfTheBatch(t *testing.T) {
	var asked []string
	ignored := func(rels []string) map[string]bool {
		asked = append(asked, rels...)
		return map[string]bool{".docs/CONTEXT.md": true}
	}
	text := "[a](../x.md)\n[b](.docs/CONTEXT.md)"
	got := InstructionFindings([]InstructionFile{{Path: "CLAUDE.md", Text: text}}, func(string) bool { return false }, ignored)
	if len(got) != 0 {
		t.Errorf("findings = %+v", got)
	}
	for _, r := range asked {
		if r == ".." || strings.HasPrefix(r, "../") {
			t.Errorf("escaping path %q reached the git batch", r)
		}
	}
	// From a subfolder, ../x.md still resolves inside the project.
	got = InstructionFindings([]InstructionFile{{Path: "sub/CLAUDE.md", Text: "[a](../x.md)"}}, func(string) bool { return false }, nil)
	if len(got) != 1 {
		t.Errorf("sub/../x.md must be checked: %+v", got)
	}
}

// F-0539 crit. 2: what sits inside an inline code span is prose about a link.
func TestInstructionLinkInsideInlineCodeIsIgnored(t *testing.T) {
	text := "Write links as `[text](docs/a.md)` and imports as `@docs/b.md`.\nBut `docs/c.md` is a real citation."
	got := instrFindings("AGENTS.md", text, never)
	if len(got) != 1 || got[0].Line != 2 || !strings.Contains(got[0].Detail, "docs/c.md") {
		t.Errorf("findings = %+v", got)
	}
}

// F-0539 crit. 2: a missing path cited several times in a file is one finding, at its first line.
func TestInstructionBrokenPathReportedOncePerFile(t *testing.T) {
	text := "intro\n[a](docs/gone.md)\ntext\n[b](docs/gone.md)\n`docs/gone.md`\n[c](docs/other.md)"
	got := instrFindings("AGENTS.md", text, never)
	if len(got) != 2 || got[0].Line != 2 || got[1].Line != 6 {
		t.Errorf("findings = %+v", got)
	}
	two := InstructionFindings([]InstructionFile{{Path: "AGENTS.md", Text: "[a](docs/gone.md)"}, {Path: "CLAUDE.md", Text: "[a](docs/gone.md)"}}, never, nil)
	if len(two) != 2 {
		t.Errorf("each file reports its own: %+v", two)
	}
}

// F-0539 crit. 2: a target with a space is skipped.
func TestInstructionTargetWithSpaceIsSkipped(t *testing.T) {
	if got := instrFindings("AGENTS.md", "[x](<my file.md>) [y](<other.md>)", never); len(got) != 1 || !strings.Contains(got[0].Detail, "other.md") {
		t.Errorf("findings = %+v", got)
	}
}

// F-0539 crit. 2, 3: @ counts as an import only for something that looks like a file.
func TestInstructionImportMustLookLikeAFile(t *testing.T) {
	text := strings.Join([]string{
		"@types/node", "@foo.bar", "@someone.", "@docs/guide.md", "@./local.md", "@$HOME/x.md", "[v](%VAR%/x.md) [w]($ROOT/y.md)",
	}, "\n")
	got := instrFindings("AGENTS.md", text, never)
	if len(got) != 2 || got[0].Line != 4 || got[1].Line != 5 {
		t.Errorf("findings = %+v", got)
	}
}

// F-0539 crit. 3: an unterminated fence skips the rest of the file (pins the behaviour).
func TestInstructionUnterminatedFenceSkipsTheRest(t *testing.T) {
	if got := instrFindings("AGENTS.md", "```\n[a](docs/a.md)\n[b](docs/b.md)", never); len(got) != 0 {
		t.Errorf("findings = %+v", got)
	}
}

// F-0539 crit. 4: a pointer must name a DIFFERENT instruction file; the lagging finding has a line.
func TestInstructionOwnContentAndLine(t *testing.T) {
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	titled := "# CLAUDE.md\nuse tabs\nrun the tests\n"
	got := InstructionFindings([]InstructionFile{
		lagFile("CLAUDE.md", titled, 300, day),
		lagFile("AGENTS.md", strings.Repeat("rule\n", 8), 0, day.Add(time.Hour)),
	}, func(string) bool { return true }, nil)
	if len(got) != 1 || got[0].Rule != RuleInstructionFileLagging || got[0].Line != 1 {
		t.Errorf("findings = %+v", got)
	}
}

// F-0539 crit. 3: git-ignored paths are asked in one batch, only the missing ones.
func TestInstructionIgnoredPathsAreBatched(t *testing.T) {
	calls := 0
	ignored := func(rels []string) map[string]bool {
		calls++
		return map[string]bool{".docs/CONTEXT.md": true}
	}
	text := "[a](.docs/CONTEXT.md) [b](here.md) [c](gone.md) [d](gone2.md)"
	got := InstructionFindings([]InstructionFile{{Path: "CLAUDE.md", Text: text}}, func(r string) bool { return r == "here.md" }, ignored)
	if calls != 1 || len(got) != 2 {
		t.Errorf("calls = %d, findings = %+v", calls, got)
	}
	calls = 0
	InstructionFindings([]InstructionFile{{Path: "CLAUDE.md", Text: "[b](here.md)"}}, func(string) bool { return true }, ignored)
	if calls != 0 {
		t.Errorf("nothing is missing, yet ignored was asked %d times", calls)
	}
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

func lagFile(path, text string, commits int, edit time.Time) InstructionFile {
	return InstructionFile{Path: path, Text: text, CommitsSince: commits, LastEdit: edit, HasHistory: true}
}

// F-0539 crit. 4
func TestInstructionFileLagging(t *testing.T) {
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	own := strings.Repeat("a rule\n", 10)
	managed := "<!-- cerne:authoring-guide:begin (x) -->\nguide\n<!-- cerne:authoring-guide:end -->\n"
	cases := []struct {
		name  string
		files []InstructionFile
		want  string // path flagged, "" for none
	}{
		{"stale own content with a newer sibling", []InstructionFile{lagFile("CLAUDE.md", own, 250, day), lagFile("AGENTS.md", own, 0, day.Add(48*time.Hour))}, "CLAUDE.md"},
		{"stale but no newer sibling", []InstructionFile{lagFile("CLAUDE.md", own, 250, day.Add(48*time.Hour)), lagFile("AGENTS.md", own, 0, day)}, ""},
		{"199 commits", []InstructionFile{lagFile("CLAUDE.md", own, 199, day), lagFile("AGENTS.md", own, 0, day.Add(time.Hour))}, ""},
		{"exactly 200", []InstructionFile{lagFile("CLAUDE.md", own, 200, day), lagFile("AGENTS.md", own, 0, day.Add(time.Hour))}, "CLAUDE.md"},
		{"pointer is not own content", []InstructionFile{lagFile("CLAUDE.md", "@AGENTS.md\n", 900, day), lagFile("AGENTS.md", own, 0, day.Add(time.Hour))}, ""},
		{"symlink is not own content", []InstructionFile{{Path: "CLAUDE.md", Symlink: true, HasHistory: true, CommitsSince: 900, LastEdit: day}, lagFile("AGENTS.md", own, 0, day.Add(time.Hour))}, ""},
		{"managed block only", []InstructionFile{lagFile("GEMINI.md", managed, 900, day), lagFile("AGENTS.md", own, 0, day.Add(time.Hour))}, ""},
		{"newer sibling is only a pointer", []InstructionFile{lagFile("CLAUDE.md", own, 900, day), lagFile("AGENTS.md", "see CLAUDE.md\n", 0, day.Add(time.Hour))}, ""},
		{"nested is ignored", []InstructionFile{lagFile("sub/CLAUDE.md", own, 900, day), lagFile("AGENTS.md", own, 0, day.Add(time.Hour))}, ""},
		{"no history", []InstructionFile{{Path: "CLAUDE.md", Text: own}, lagFile("AGENTS.md", own, 0, day)}, ""},
	}
	for _, c := range cases {
		var got []string
		for _, f := range InstructionFindings(c.files, func(string) bool { return true }, nil) {
			if f.Rule == RuleInstructionFileLagging {
				got = append(got, f.File)
				if c.want != "" && c.name == "stale own content with a newer sibling" && !strings.Contains(f.Detail, "250") {
					t.Errorf("detail lacks the commit count: %q", f.Detail)
				}
			}
		}
		if c.want == "" && len(got) != 0 || c.want != "" && (len(got) != 1 || got[0] != c.want) {
			t.Errorf("%s: flagged %v, want %q", c.name, got, c.want)
		}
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
