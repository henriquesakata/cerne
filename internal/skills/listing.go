package skills

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ListedSkill is one skill the agent sees in a skills folder: what its listing
// costs the prompt (name plus description bytes) and where it lives.
type ListedSkill struct {
	Name  string `json:"name"`
	Bytes int    `json:"bytes"`
	Scope string `json:"scope"` // project or user
	ID    string `json:"id,omitempty"`
}

var generatedFrom = regexp.MustCompile(`Generated from ([A-Z]+-\d+)`)

// Listed reads the skills of <projDir>/.claude/skills and <home>/.claude/skills.
// A folder without SKILL.md is skipped; a missing root lists nothing.
func Listed(projDir, home string) []ListedSkill {
	out := []ListedSkill{}
	for _, r := range []struct{ root, scope string }{{projDir, "project"}, {home, "user"}} {
		if r.root == "" {
			continue
		}
		dir := filepath.Join(r.root, ".claude", "skills")
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
		for _, e := range ents {
			p := filepath.Join(dir, e.Name())
			if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(p, "SKILL.md"))
			if err != nil {
				continue
			}
			name, desc := frontmatterNameDesc(string(raw))
			if name == "" {
				name = e.Name()
			}
			s := ListedSkill{Name: name, Bytes: len(name) + len(desc), Scope: r.scope}
			if strings.HasPrefix(e.Name(), "learned-") {
				if m := generatedFrom.FindStringSubmatch(string(raw)); m != nil {
					s.ID = m[1]
				}
			}
			out = append(out, s)
		}
	}
	return out
}

// frontmatterNameDesc pulls name and description out of the leading --- block.
// The description may be quoted or a > / | block whose lines join with a space.
func frontmatterNameDesc(src string) (name, desc string) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", ""
	}
	var block []string
	for _, l := range lines[1:] {
		if strings.TrimSpace(l) == "---" {
			break
		}
		block = append(block, l)
	}
	for i := 0; i < len(block); i++ {
		k, v, ok := strings.Cut(block[i], ":")
		if !ok || block[i] == "" || block[i][0] == ' ' {
			continue
		}
		v = strings.TrimSpace(v)
		switch k {
		case "name":
			name = unquote(v)
		case "description":
			if strings.HasPrefix(v, ">") || strings.HasPrefix(v, "|") {
				var parts []string
				for i+1 < len(block) && (block[i+1] == "" || block[i+1][0] == ' ' || block[i+1][0] == '\t') {
					i++
					if t := strings.TrimSpace(block[i]); t != "" {
						parts = append(parts, t)
					}
				}
				desc = strings.Join(parts, " ")
			} else {
				desc = unquote(v)
			}
		}
	}
	return name, desc
}

func unquote(v string) string {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		if u, err := strconv.Unquote(v); err == nil {
			return u
		}
	}
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		return v[1 : len(v)-1]
	}
	return v
}
