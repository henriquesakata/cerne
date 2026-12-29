package skills

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/slug"
)

// StatusRemoved reports a generated skill deleted because its source entity is
// no longer active or no longer promoted.
const StatusRemoved Status = "removed"

// learnedPrefix namespaces the generated-skill directories SyncLearned owns
// under .claude/skills/. Everything else in the tree is out of bounds.
const learnedPrefix = "learned-"

// Learned is one promoted entity to materialize as a generated agent skill.
type Learned struct {
	ID         string // cerne id (N-NNNN / RB-NNNN), the provenance anchor
	Title      string
	Body       string // full entity markdown body
	Components []string
	Skill      string // short name a person promoted it under (F-0663)
}

// managedMarker is the provenance line renderLearned writes — only directories
// whose SKILL.md contains it are removed from .cursor/skills/ when .claude/skills
// is the reconciliation target (F-0527).
const managedMarker = "by `cerne skill sync`"

// SyncLearned reconciles the learned-* namespace against items: one generated
// skill per entity (created/updated/unchanged), and any learned-* directory
// without a backing item is removed. Directories outside the learned- prefix
// are never touched.
//
// When <projDir>/.claude/skills exists, learned-* live there; managed copies
// under .cursor/skills/ are pruned. When only .cursor exists, learned-* sync
// to .cursor/skills/ instead (F-0527). The folders in skip, project-relative and
// slash-separated, are neither written nor removed (B-0183).
func SyncLearned(projDir string, items []Learned, skip ...string) ([]Result, error) {
	want := WantLearned(items)
	skillsDir := ProjectSkillsDir(projDir)
	results, err := syncLearnedInto(projDir, skillsDir, want, "", skip)
	if err != nil {
		return nil, err
	}
	// Copilot reads its own folder when it is not the project's (F-0630).
	if cd := CopilotDir(projDir); cd != skillsDir && copilotDetected(projDir) {
		more, err := syncLearnedInto(projDir, cd, want, hooks.ProviderCopilot, skip)
		if err != nil {
			return nil, err
		}
		results = append(results, more...)
	}
	if err := pruneManagedLearnedCursor(projDir, skip); err != nil {
		return nil, err
	}
	return results, nil
}

func copilotDetected(projDir string) bool {
	return slices.Contains(hooks.DetectProviders(projDir), hooks.ProviderCopilot)
}

// syncLearnedInto reconciles the learned-* folders of one skills root with want.
func syncLearnedInto(projDir, skillsDir string, want map[string]string, agent hooks.Provider, skip []string) ([]Result, error) {
	root, err := filepath.Rel(projDir, skillsDir)
	if err != nil {
		return nil, err
	}
	held := func(name string) bool { return slices.Contains(skip, filepath.ToSlash(root)+"/"+name) }
	results := make([]Result, 0, len(want))
	names := make([]string, 0, len(want))
	for name := range want {
		if !held(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		status, err := writeSkill(filepath.Join(skillsDir, name, "SKILL.md"), want[name])
		if err != nil {
			return nil, err
		}
		results = append(results, Result{Skill: name, Status: status, Agent: agent})
	}
	entries, err := os.ReadDir(skillsDir)
	if os.IsNotExist(err) {
		return results, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), learnedPrefix) {
			continue
		}
		if _, ok := want[e.Name()]; ok || held(e.Name()) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(skillsDir, e.Name())); err != nil {
			return nil, err
		}
		results = append(results, Result{Skill: e.Name(), Status: StatusRemoved, Agent: agent})
	}
	return results, nil
}

// CursorOnly reports a project whose skills live in .cursor/skills alone
// (F-0527): .cursor/ is there and .claude/skills is not.
func CursorOnly(projDir string) bool {
	if _, err := os.Stat(filepath.Join(projDir, ".claude", "skills")); err == nil {
		return false
	}
	_, err := os.Stat(filepath.Join(projDir, ".cursor"))
	return err == nil
}

// ProjectSkillsDir is where the project's canonical and learned-* skills live:
// .cursor/skills in a Cursor-only project (F-0527), .github/skills in one with
// Copilot alone (F-0630), .claude/skills otherwise.
func ProjectSkillsDir(projDir string) string {
	if CursorOnly(projDir) {
		return filepath.Join(projDir, ".cursor", "skills")
	}
	if !claudeConnected(projDir) && copilotDetected(projDir) {
		return filepath.Join(projDir, filepath.FromSlash(githubSkills))
	}
	return filepath.Join(projDir, ".claude", "skills")
}

// pruneManagedLearnedCursor drops cerne-managed learned-* from .cursor/skills
// when .claude/skills is the primary target, so Third-Party Imports does not
// list each skill twice.
func pruneManagedLearnedCursor(projDir string, skip []string) error {
	claude := filepath.Join(projDir, ".claude", "skills")
	if _, err := os.Stat(claude); err != nil {
		return nil
	}
	cursor := filepath.Join(projDir, ".cursor", "skills")
	entries, err := os.ReadDir(cursor)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), learnedPrefix) {
			continue
		}
		if slices.Contains(skip, ".cursor/skills/"+e.Name()) || !isManagedLearned(filepath.Join(cursor, e.Name())) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(cursor, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// isManagedLearned reports whether the skill folder carries the provenance
// line renderLearned writes, that is, cerne generated it.
func isManagedLearned(dir string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	return err == nil && strings.Contains(string(raw), managedMarker)
}

// WantLearned returns the target learned-* namespace for items — dir name to
// rendered SKILL.md content, exactly what SyncLearned writes. The harness
// inspection (F-0251) diffs the disk against this without writing.
func WantLearned(items []Learned) map[string]string {
	held, _ := claimLearned(items)
	want := make(map[string]string, len(held))
	for name, it := range held {
		want[name] = renderLearned(name, it)
	}
	return want
}

// claimLearned gives each folder to the lowest id that maps to it and lists a
// warning for every other one.
func claimLearned(items []Learned) (map[string]Learned, []string) {
	sorted := slices.Clone(items)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	held := make(map[string]Learned, len(sorted))
	var warns []string
	for _, it := range sorted {
		name, err := LearnedName(it.Skill)
		if err != nil {
			continue // an invalid name never reaches here through promote; skip, never crash a pull
		}
		if first, taken := held[name]; taken {
			warns = append(warns, fmt.Sprintf("%s is left out: %s already holds %s", it.ID, first.ID, name))
			continue
		}
		held[name] = it
	}
	return held, warns
}

// LearnedCollisions reports the promoted entities left out of the namespace
// because a lower id already holds their folder.
func LearnedCollisions(items []Learned) []string {
	_, warns := claimLearned(items)
	return warns
}

// LearnedPrefix exposes the namespace prefix generated skills live under.
const LearnedPrefix = learnedPrefix

// renderLearned builds the generated SKILL.md: deterministic frontmatter (the
// description is the entity title alone, F-0663) plus the entity body under a
// provenance banner.
func renderLearned(name string, it Learned) string {
	title := strings.TrimSpace(it.Title)
	if title == "" {
		title = name // never an empty description
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + name + "\n")
	b.WriteString("description: " + strconvQuote(title) + "\n")
	b.WriteString("---\n\n")
	b.WriteString("# " + title + "\n\n")
	b.WriteString(fmt.Sprintf("> Generated from %s by `cerne skill sync` — do not edit; update the entity (`cerne show %s`) and re-sync.\n\n", it.ID, it.ID))
	b.WriteString(strings.TrimRight(it.Body, "\n"))
	b.WriteString("\n")
	return b.String()
}

// strconvQuote wraps s in double quotes with YAML-safe escaping of quotes and
// backslashes (the description may contain backticks and punctuation freely).
func strconvQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// ErrSkillNameEmpty and ErrSkillNameTooLong refuse a promotion name that would
// not make a valid Agent Skills name (F-0663, R-0260).
var (
	ErrSkillNameEmpty   = errors.New("skill name is empty after normalizing")
	ErrSkillNameTooLong = errors.New("skill name is longer than 64 characters with the learned- prefix")
)

// LearnedName is the folder (and skill) name for a promoted entity's short name:
// learned- plus the slug, with no doubled or edge hyphens, at most 64 characters.
func LearnedName(name string) (string, error) {
	parts := strings.FieldsFunc(slug.Make(name), func(r rune) bool { return r == '-' })
	if len(parts) == 0 {
		return "", ErrSkillNameEmpty
	}
	full := learnedPrefix + strings.Join(parts, "-")
	if len(full) > 64 {
		return "", ErrSkillNameTooLong
	}
	return full, nil
}

// RemoveLearned deletes every cerne-generated learned-* folder under the three
// skills trees (.claude, .cursor, .github), whatever the project's agents:
// skills.learned off leaves none behind (F-0663). A folder without the
// provenance marker is somebody else's and stays.
func RemoveLearned(projDir string, skip ...string) ([]Result, error) {
	var results []Result
	for _, rel := range []string{".claude/skills", ".cursor/skills", githubSkills} {
		root := filepath.Join(projDir, filepath.FromSlash(rel))
		entries, err := os.ReadDir(root)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return results, err
		}
		for _, e := range entries {
			dir := filepath.Join(root, e.Name())
			if !e.IsDir() || !strings.HasPrefix(e.Name(), learnedPrefix) || slices.Contains(skip, rel+"/"+e.Name()) || !isManagedLearned(dir) {
				continue
			}
			if err := os.RemoveAll(dir); err != nil {
				return results, err
			}
			results = append(results, Result{Skill: e.Name(), Status: StatusRemoved, Path: rel + "/" + e.Name()})
		}
	}
	return results, nil
}
