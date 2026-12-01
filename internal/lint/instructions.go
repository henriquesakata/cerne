package lint

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/mdlink"
)

// RuleInstructionBrokenPath flags a local path cited by a project instruction
// file (AGENTS.md, CLAUDE.md, ...) that does not exist (F-0539). Advisory.
const RuleInstructionBrokenPath = "instruction-broken-path"

// RuleInstructionFileLagging flags an instruction file with its own content
// that fell far behind another one (F-0539). Advisory.
const RuleInstructionFileLagging = "instruction-file-lagging"

// InstructionFile is one versioned instruction file as the harness read it.
type InstructionFile struct {
	Path         string // slash path relative to the project root
	Text         string
	Symlink      bool
	LastEdit     time.Time
	CommitsSince int // commits on HEAD since the last edit of the file
	HasHistory   bool
}

const (
	managedBegin = "<!-- cerne:authoring-guide:begin"
	managedEnd   = "<!-- cerne:authoring-guide:end -->"
)

var (
	instrLink   = regexp.MustCompile(`\]\(\s*(<[^>]*>|[^)\s]+)`)
	instrCode   = regexp.MustCompile("`[^`]*`")
	instrExt    = regexp.MustCompile(`(?i)\.(md|mdx|txt|rst|json|ya?ml|toml)$`)
	instrImport = regexp.MustCompile(`^\s*@(\S+)`)
	instrInline = regexp.MustCompile("`([^`\\s]*/[^`\\s]*\\.md)`")
	instrScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
)

// instrPlaceholders mark a path that is a pattern, not a file.
var instrPlaceholders = []string{"<", "{", "*", "...", "NNN", "X.Y"}

// instrLocal normalizes a cited target to a project path, or "" when it is
// not a local file citation (URL, absolute, home, placeholder, bare anchor).
func instrLocal(raw string) string {
	raw, _, _ = strings.Cut(raw, "#")
	raw = strings.TrimRight(raw, ".,;:)")
	if raw == "" || instrScheme.MatchString(raw) || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "~") || strings.HasPrefix(raw, "$") || strings.HasPrefix(raw, "%") {
		return ""
	}
	for _, p := range instrPlaceholders {
		if strings.Contains(raw, p) {
			return ""
		}
	}
	return raw
}

type instrCitation struct {
	Path string
	Line int
}

// instrCitations lists the local paths a file cites, with their 1-based line,
// skipping fenced code and cerne's managed block.
func instrCitations(text string) (out []instrCitation) {
	fenced, managed := false, false
	for i, line := range strings.Split(text, "\n") {
		switch {
		case strings.Contains(line, managedBegin):
			managed = true
			continue
		case strings.Contains(line, managedEnd):
			managed = false
			continue
		case mdlink.IsFenceDelim(line):
			fenced = !fenced
			continue
		}
		if fenced || managed {
			continue
		}
		var raws []string
		prose := instrCode.ReplaceAllString(line, "") // inline code is prose about a link, not a link
		for _, m := range instrLink.FindAllStringSubmatch(prose, -1) {
			t := m[1]
			if strings.HasPrefix(t, "<") {
				t = strings.TrimSuffix(strings.TrimPrefix(t, "<"), ">")
			}
			if !strings.ContainsAny(t, " \t") {
				raws = append(raws, t)
			}
		}
		if m := instrImport.FindStringSubmatch(prose); m != nil {
			t := strings.TrimRight(m[1], ".,;:)")
			if instrExt.MatchString(t) || strings.HasPrefix(t, "./") || strings.HasPrefix(t, "../") {
				raws = append(raws, t)
			}
		}
		for _, m := range instrInline.FindAllStringSubmatch(line, -1) {
			if !strings.HasPrefix(m[1], "@") {
				raws = append(raws, m[1])
			}
		}
		seen := map[string]bool{}
		for _, r := range raws {
			if p := instrLocal(r); p != "" && !seen[p] {
				seen[p] = true
				out = append(out, instrCitation{p, i + 1})
			}
		}
	}
	return out
}

// inProject reports whether a cleaned relative path stays inside the project.
func inProject(p string) bool { return p != ".." && !strings.HasPrefix(p, "../") }

// HasOwnContent reports whether the file has content of its own: not a
// symlink, and, without cerne's managed block, more than 5 non-empty lines or
// no mention of another instruction file (a pointer such as "@AGENTS.md").
func (f InstructionFile) HasOwnContent() bool { return instrOwnContent(f) }

// InstructionFindings applies both instruction rules. onDisk answers whether a
// project-relative path exists; ignored is asked once, for every cited path
// that is missing, and answers which of them git ignores (a generated file
// such as .docs/CONTEXT.md is valid). A nil ignored means none.
func InstructionFindings(files []InstructionFile, onDisk func(rel string) bool, ignored func(rels []string) map[string]bool) []Finding {
	type miss struct {
		f    InstructionFile
		c    instrCitation
		a, b string
	}
	var misses []miss
	var cands []string
	for _, f := range files {
		if f.Symlink {
			continue
		}
		dir := path.Dir(f.Path)
		reported := map[string]bool{} // one finding per cited path, at its first line
		for _, c := range instrCitations(f.Text) {
			if reported[c.Path] {
				continue
			}
			reported[c.Path] = true
			a, b := path.Join(dir, c.Path), path.Clean(c.Path)
			ina, inb := inProject(a), inProject(b)
			if !ina && !inb {
				continue // escapes the project: out of the lint, and out of the git batch
			}
			if ina && onDisk(a) || inb && onDisk(b) {
				continue
			}
			misses = append(misses, miss{f, c, a, b})
			if ina {
				cands = append(cands, a)
			}
			if inb {
				cands = append(cands, b)
			}
		}
	}
	var ign map[string]bool
	if len(cands) > 0 && ignored != nil {
		ign = ignored(cands)
	}
	var out []Finding
	for _, m := range misses {
		if ign[m.a] || ign[m.b] {
			continue
		}
		out = append(out, Finding{Rule: RuleInstructionBrokenPath, File: m.f.Path, Line: m.c.Line,
			Detail: fmt.Sprintf("%s cites %s, which does not exist: fix the path or remove the line", m.f.Path, m.c.Path)})
	}
	return append(out, laggingInstructions(files)...)
}

// InstructionLagCommits is how many commits behind HEAD an instruction file
// may fall before instruction-file-lagging flags it (F-0539): the median of the
// field research was 246. A named constant on purpose, no settings key.
const InstructionLagCommits = 200

var instrNames = []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md", "copilot-instructions.md"}

// instrOwnContent reports whether a file has content of its own: not a
// symlink, and, without cerne's managed block, more than 5 non-empty lines or
// no mention of another instruction file (a pointer such as "@AGENTS.md").
func instrOwnContent(f InstructionFile) bool {
	if f.Symlink {
		return false
	}
	lines, managed, pointer := 0, false, false
	for _, line := range strings.Split(f.Text, "\n") {
		switch {
		case strings.Contains(line, managedBegin):
			managed = true
			continue
		case strings.Contains(line, managedEnd):
			managed = false
			continue
		}
		if managed || strings.TrimSpace(line) == "" {
			continue
		}
		lines++
		for _, n := range instrNames {
			pointer = pointer || n != path.Base(f.Path) && strings.Contains(line, n)
		}
	}
	return lines > 5 || lines > 0 && !pointer
}

func instrIsRoot(p string) bool {
	return !strings.Contains(p, "/") || p == ".github/copilot-instructions.md"
}

// laggingInstructions flags each root instruction file with its own content
// that is InstructionLagCommits or more behind HEAD while another one with its
// own content was edited after it.
func laggingInstructions(files []InstructionFile) []Finding {
	var own []InstructionFile
	for _, f := range files {
		if f.HasHistory && instrIsRoot(f.Path) && instrOwnContent(f) {
			own = append(own, f)
		}
	}
	var out []Finding
	for _, f := range own {
		if f.CommitsSince < InstructionLagCommits {
			continue
		}
		for _, o := range own {
			if o.LastEdit.After(f.LastEdit) {
				out = append(out, Finding{Rule: RuleInstructionFileLagging, File: f.Path, Line: 1,
					Detail: fmt.Sprintf("%s has not changed in %d commits (last edit %s) while %s changed on %s: turn it into a pointer (@%s) or review it",
						f.Path, f.CommitsSince, f.LastEdit.Format("2006-01-02"), o.Path, o.LastEdit.Format("2006-01-02"), o.Path)})
				break
			}
		}
	}
	return out
}
