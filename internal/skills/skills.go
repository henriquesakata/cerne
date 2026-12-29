// Package skills embeds cerne's canonical Claude Code skills and installs them
// into a project's .claude/skills/ tree. cerne owns these guides; clients
// consume them via `cerne skill install` instead of maintaining divergent copies.
package skills

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	skilltree "github.com/henriquesakata/cerne/skills"
)

var files = skilltree.FS

// Skill is one embedded skill: Name is its directory, RelPath its location
// relative to .claude/skills/, Content the canonical markdown, References the
// files installed beside it (F-0399).
type Skill struct {
	Name       string
	RelPath    string
	Content    string
	References []Reference
}

// Reference is one file under a skill's reference/ folder: RelPath is relative
// to the skill's directory (e.g. "reference/gauntlet.md").
type Reference struct {
	RelPath string
	Content string
}

// ErrOptionalLeft: an opt-out could not delete every optional skill folder;
// the choice stays recorded so nothing is left unrenewed (F-0542).
var ErrOptionalLeft = errors.New("optional skill folder left in place")

// optionalNames are the skills a project installs only by choice (F-0542).
var optionalNames = []string{"cerne-brainstorming", "cerne-writing-plans"}

// All returns every canonical skill cerne ships.
func All() []Skill {
	return []Skill{
		{Name: "cerne-authoring", RelPath: "cerne-authoring/SKILL.md", Content: mustRead("cerne-authoring/SKILL.md"), References: embeddedReferences("cerne-authoring")},
	}
}

// Optional returns the skills a project installs only by choice (F-0542):
// adapted from obra/superpowers, kept out of All() so the guide, the harness
// and the refresh see only the canonical ones.
func Optional() []Skill {
	out := make([]Skill, 0, len(optionalNames))
	for _, name := range optionalNames {
		dir := "superpowers/" + name
		entries, err := files.ReadDir(dir)
		if err != nil {
			panic("skills: embedded skill missing: " + dir)
		}
		s := Skill{Name: name, RelPath: name + "/SKILL.md", Content: mustRead(dir + "/SKILL.md")}
		for _, e := range entries { // LICENSE and prompts beside SKILL.md
			if e.Name() != "SKILL.md" {
				s.References = append(s.References, Reference{RelPath: e.Name(), Content: mustRead(dir + "/" + e.Name())})
			}
		}
		out = append(out, s)
	}
	return out
}

// installed is what a project holds: the canonical skills, plus the optional
// ones when <projDir>/.cernerc chose them.
func installed(projDir string) []Skill {
	if !project.SuperpowersSkills(projDir) {
		return All()
	}
	return append(All(), Optional()...)
}

// Read returns one embedded skill file by its path under skills/ (e.g.
// "cerne-authoring/SKILL.md"); ok is false when it is not embedded.
func Read(rel string) (content string, ok bool) {
	b, err := files.ReadFile(rel)
	return string(b), err == nil
}

// embeddedReferences returns the embedded reference/*.md files of a skill, by name.
func embeddedReferences(skill string) []Reference {
	entries, err := files.ReadDir(skill + "/reference")
	if err != nil {
		return nil
	}
	out := make([]Reference, 0, len(entries))
	for _, e := range entries {
		out = append(out, Reference{RelPath: "reference/" + e.Name(), Content: mustRead(skill + "/reference/" + e.Name())})
	}
	return out
}

// mustRead returns the embedded file or panics — a missing embed is a build-time
// bug, not a runtime condition.
func mustRead(name string) string {
	b, err := files.ReadFile(name)
	if err != nil {
		panic("skills: embedded file missing: " + name)
	}
	return string(b)
}

// Status is the outcome of installing one skill.
type Status string

const (
	StatusCreated   Status = "created"
	StatusUpdated   Status = "updated"
	StatusUnchanged Status = "unchanged"
	// StatusSkipped marks an asset cerne could not deliver to another agent;
	// Result.Note carries the manual step. Never an error (F-0362).
	StatusSkipped Status = "skipped"
)

// Result pairs a skill with what Install did to it.
type Result struct {
	Skill  string
	Status Status
	Agent  hooks.Provider // set for non-Claude deliveries
	Path   string         // project-relative location, slash-separated, for display
	Note   string         // manual step when skipped or kept; why when removed
}

// Install writes every canonical skill into <projDir>/.claude/skills/<RelPath>,
// overwriting to the canonical content (these are managed artifacts). It reports
// per skill whether the file was created, updated, or already current.
//
// For each requested non-Claude provider (the set hooks.DetectProviders
// returns) it also delivers the authoring guide — the same SKILL.md, one
// source — to that agent's own skills directory (Agent Skills standard; paths
// per R-0064/R-0065/R-0066), and Codex/Gemini get a one-line managed pointer in
// AGENTS.md/GEMINI.md. A failure there degrades to a skipped result (F-0362).
func Install(projDir string, providers ...hooks.Provider) ([]Result, error) {
	return InstallExcept(projDir, nil, append([]hooks.Provider{hooks.ProviderClaude}, providers...)...)
}

// InstallExcept delivers the skills to exactly the given agents, Claude Code's
// .claude/skills only when it is among them (B-0174), and leaves as they are the
// skill folders and instructions files in skip, project-relative and
// slash-separated (B-0099: the ones the project's git tracks).
func InstallExcept(projDir string, skip []string, agents ...hooks.Provider) ([]Result, error) {
	claude := slices.Contains(agents, hooks.ProviderClaude)
	var results []Result
	for _, s := range installed(projDir) {
		if !claude || slices.Contains(skip, ".claude/skills/"+s.Name) {
			continue
		}
		status, err := writeSkillFiles(filepath.Join(projDir, ".claude", "skills", filepath.FromSlash(s.RelPath)), s)
		if err != nil {
			return nil, err
		}
		results = append(results, Result{Skill: s.Name, Status: status, Path: ".claude/skills/" + s.Name})
	}
	for _, p := range agents {
		results = append(results, installProvider(projDir, p, claude, skip)...)
		results = append(results, installOptional(projDir, p, skip)...)
		results = append(results, pruneRetired(projDir, p)...)
	}
	if project.SuperpowersOff(projDir) {
		// F-0544: with the choice off, an optional folder is a leftover of a
		// choice turned off on another clone. The error only repeats the
		// skipped results: a renewal never fails on a folder it must leave.
		removed, _ := RemoveOptional(projDir)
		results = append(results, removed...)
	}
	return results, nil
}

// RemoveOptional deletes the optional skills' folders from .claude/skills
// and from every agent's skills folder (F-0542), one result per folder
// removed. A folder reached through a symlink is left alone, as skipped.
func RemoveOptional(projDir string) ([]Result, error) {
	var dirs []string
	for _, t := range targets {
		if t.skillsDir != "" { // "" would be the project root
			dirs = append(dirs, t.skillsDir)
		}
	}
	slices.Sort(dirs)
	roots := append([]string{".claude/skills"}, dirs...)
	var out []Result
	for _, root := range roots {
		for _, name := range optionalNames {
			rel := root + "/" + name
			if _, err := os.Lstat(filepath.Join(projDir, filepath.FromSlash(rel))); err != nil {
				continue
			}
			if link := symlinkOnPath(projDir, rel); link != "" {
				out = append(out, Result{Skill: name, Path: rel, Status: StatusSkipped, Note: link + " is a symlink — not removed through; delete " + rel + " by hand"})
				continue
			}
			if err := os.RemoveAll(filepath.Join(projDir, filepath.FromSlash(rel))); err != nil {
				out = append(out, Result{Skill: name, Path: rel, Status: StatusSkipped, Note: "could not delete (" + err.Error() + ") — delete " + rel + " by hand"})
				continue
			}
			out = append(out, Result{Skill: name, Path: rel, Status: StatusRemoved})
		}
	}
	// The refusal names each folder itself: the settings screen shows only
	// this text, not the result lines the CLI prints above it (F-0544).
	var left []string
	for _, r := range out {
		if r.Status == StatusSkipped {
			left = append(left, r.Path+": "+r.Note)
		}
	}
	if len(left) > 0 {
		return out, fmt.Errorf("%w: %s; the choice stays in .cernerc until every folder is gone, then turn skills.superpowers off again (or run `cerne skill install --superpowers=false`)", ErrOptionalLeft, strings.Join(left, "; "))
	}
	return out, nil
}

// SyncOptional makes the optional skills alone match the project's choice
// (F-0544), the session start's part when the choice arrives through git:
// written into .claude/skills and the given agents' folders when chosen,
// deleted as leftovers when the .cernerc reads off. The canonical skills are
// not touched, so an edited guide stays edited.
func SyncOptional(projDir string, providers ...hooks.Provider) []Result {
	if project.SuperpowersOff(projDir) {
		removed, _ := RemoveOptional(projDir) // a folder it must leave is a skipped result
		return removed
	}
	if !project.SuperpowersSkills(projDir) {
		return nil // no readable choice: nothing to follow
	}
	root := ProjectSkillsDir(projDir)
	roots := []string{root}
	if len(guideAgents(projDir)) > 0 {
		roots = nil // no .claude/skills there: each agent's own folder, below (B-0174)
	}
	if cd := CopilotDir(projDir); cd != root && slices.Contains(providers, hooks.ProviderCopilot) {
		roots = append(roots, cd)
	}
	var out []Result
	for i, r := range roots {
		for _, s := range Optional() {
			rel, _ := filepath.Rel(projDir, filepath.Join(r, s.Name))
			res := Result{Skill: s.Name, Path: filepath.ToSlash(rel)}
			if i > 0 {
				res.Agent = hooks.ProviderCopilot
			}
			st, err := writeSkillFiles(filepath.Join(r, filepath.FromSlash(s.RelPath)), s)
			if err != nil {
				res.Status, res.Note = StatusSkipped, "could not write "+res.Path+" ("+err.Error()+")"
			} else {
				res.Status = st
			}
			out = append(out, res)
		}
	}
	for _, p := range providers {
		out = append(out, installOptional(projDir, p, nil)...)
	}
	return out
}

// SetSuperpowers records the project's choice of the optional skills, the
// one step every writer of skills.superpowers takes before its install
// (F-0544): `cerne skill install --superpowers[=false]`, `cerne settings` and
// the settings screen. Off deletes the folders first and drops the choice
// only once all are gone, so a folder left behind is still renewed, never
// orphaned (F-0542); on only records it, and the install that follows writes
// the two skills.
func SetSuperpowers(projDir string, on bool) ([]Result, error) {
	if on {
		return nil, project.SetSuperpowersSkills(projDir, true)
	}
	removed, err := RemoveOptional(projDir)
	if err != nil {
		return removed, err
	}
	return removed, project.SetSuperpowersSkills(projDir, false)
}

// InstallProviders delivers the authoring guide to the given non-Claude
// providers only, leaving .claude/skills untouched (F-0477: an agent whose
// files cannot be renewed must not be rewritten by another's renewal).
func InstallProviders(projDir string, providers ...hooks.Provider) ([]Result, error) {
	var results []Result
	for _, p := range providers {
		results = append(results, installProvider(projDir, p, false, nil)...)
		results = append(results, installOptional(projDir, p, nil)...)
		if p != hooks.ProviderClaude { // nothing of Claude Code's is written here
			results = append(results, pruneRetired(projDir, p)...)
		}
	}
	return results, nil
}

// writeSkillFiles writes SKILL.md at dst and the skill's reference files in
// the reference/ folder beside it. The status is SKILL.md's, except that an
// unchanged SKILL.md with a reference created or repaired reads as updated.
func writeSkillFiles(dst string, s Skill) (Status, error) {
	status, err := writeSkill(dst, s.Content)
	if err != nil {
		return "", err
	}
	if len(s.References) > 0 && pruneStale(filepath.Join(filepath.Dir(dst), "reference"), s.References) && status == StatusUnchanged {
		status = StatusUpdated
	}
	for _, r := range s.References {
		st, err := writeSkill(filepath.Join(filepath.Dir(dst), filepath.FromSlash(r.RelPath)), r.Content)
		if err != nil {
			return "", err
		}
		if status == StatusUnchanged && st != StatusUnchanged {
			status = StatusUpdated
		}
	}
	return status, nil
}

// pruneStale removes the *.md files of dir the skill no longer ships, so a
// renamed or dropped reference cannot contradict the guide. It reports whether
// it removed any; files of other kinds are left alone.
func pruneStale(dir string, keep []Reference) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	shipped := map[string]bool{}
	for _, r := range keep {
		shipped["reference/"+filepath.Base(r.RelPath)] = true
	}
	pruned := false
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".md" || shipped["reference/"+e.Name()] {
			continue
		}
		if os.Remove(filepath.Join(dir, e.Name())) == nil {
			pruned = true
		}
	}
	return pruned
}

// writeSkill writes content to dst (creating parent dirs), reporting whether the
// file was created, updated, or left unchanged (byte-identical).
func writeSkill(dst, content string) (Status, error) {
	existing, err := os.ReadFile(dst)
	if err == nil {
		if bytes.Equal(existing, []byte(content)) {
			return StatusUnchanged, nil
		}
		if err := writeAtomic(dst, []byte(content), 0o644); err != nil {
			return "", err
		}
		return StatusUpdated, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if err := writeAtomic(dst, []byte(content), 0o644); err != nil {
		return "", err
	}
	return StatusCreated, nil
}

// Stale names the canonical skills whose SKILL.md or reference files are
// missing or differ from the embed under <projDir>/.claude/skills (F-0405), or
// under the agents' own folders where only they are connected (B-0173). It only
// reads: the one comparison shared by the harness and the session start.
func Stale(projDir string) []string {
	var out []string
	root := ProjectSkillsDir(projDir) // .cursor/skills in a Cursor-only project (F-0527)
	if agents := guideAgents(projDir); len(agents) > 0 {
		out = staleGuides(projDir, agents)
	} else {
		for _, s := range installed(projDir) {
			if !skillCurrent(root, s) {
				out = append(out, s.Name)
			}
		}
	}
	if project.SuperpowersOff(projDir) { // a leftover the next install deletes (F-0544)
		for _, name := range optionalNames {
			if _, err := os.Lstat(filepath.Join(root, name)); err == nil {
				out = append(out, name+" (left over: skills.superpowers is off)")
			}
		}
	}
	// Copilot's own folder, when it is not the project's (F-0630): a skill
	// absent there counts as stale, since the agent is connected.
	if cd := CopilotDir(projDir); cd != root && copilotDetected(projDir) {
		for _, s := range installed(projDir) {
			if !skillCurrent(cd, s) {
				out = append(out, s.Name+" (copilot)")
			}
		}
	}
	for _, n := range copilotDuplicates(projDir) {
		out = append(out, n+" (copilot: duplicate in .github/skills)")
	}
	if CopilotInstructionsState(projDir) == hooks.FileDivergent {
		out = append(out, "copilot instructions")
	}
	if CopilotReviewState(projDir) == hooks.FileDivergent {
		out = append(out, "copilot review instructions")
	}
	return out
}

// guideAgents is the connected agents of a project that has only Codex, Gemini
// or Droid: ProjectSkillsDir falls back to a .claude/skills no renewal writes
// there. Empty when Claude Code, Cursor, Copilot or no agent is connected.
func guideAgents(projDir string) []hooks.Provider {
	found := hooks.DetectProviders(projDir)
	if hooks.Detected(projDir, hooks.ProviderClaude) ||
		slices.Contains(found, hooks.ProviderCursor) || slices.Contains(found, hooks.ProviderCopilot) {
		return nil
	}
	return found
}

// staleGuides names what is out of date in the agents' own folders, once per
// folder: Codex and Droid share one.
func staleGuides(projDir string, agents []hooks.Provider) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range agents {
		dir := GuideDir(projDir, p)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		for _, s := range guideSet(projDir) {
			if !skillCurrent(dir, s) {
				out = append(out, s.Name+" ("+string(p)+")")
			}
		}
	}
	return out
}

// StaleFolders is the skill folders of the given agents that miss a file or
// differ from the embed, project-relative and slash-separated, once each
// (B-0174). It only reads.
func StaleFolders(projDir string, agents ...hooks.Provider) []string {
	var out []string
	for _, p := range agents {
		dir := GuideDir(projDir, p)
		for _, s := range skillSet(projDir, p) {
			rel, err := filepath.Rel(projDir, filepath.Join(dir, s.Name))
			if err != nil || skillCurrent(dir, s) {
				continue
			}
			if rel = filepath.ToSlash(rel); !slices.Contains(out, rel) {
				out = append(out, rel)
			}
		}
	}
	return out
}

// Pending is the skill folders and Copilot instructions files InstallExcept to
// these agents would write, project-relative and slash-separated: the caller
// holds back the ones the project's git tracks (B-0183). A missing file counts,
// so a tracked one deleted locally is not recreated. It only reads.
func Pending(projDir string, agents ...hooks.Provider) []string {
	out := StaleFolders(projDir, agents...)
	if !slices.Contains(agents, hooks.ProviderCopilot) {
		return out
	}
	if CopilotInstructionsState(projDir) != hooks.FileOK {
		out = append(out, targets[hooks.ProviderCopilot].instructions)
	}
	if CopilotReviewState(projDir) != hooks.FileOK {
		out = append(out, copilotReviewFile)
	}
	return out
}

// InstructionsPath is the file behind one of the names Stale gives Copilot's
// instructions files, "" for any other name.
func InstructionsPath(name string) string {
	switch name {
	case "copilot instructions":
		return targets[hooks.ProviderCopilot].instructions
	case "copilot review instructions":
		return copilotReviewFile
	}
	return ""
}

// skillCurrent reports whether skill s under root holds SKILL.md and every
// reference as the embed has them.
func skillCurrent(root string, s Skill) bool {
	if !sameFile(filepath.Join(root, filepath.FromSlash(s.RelPath)), s.Content) {
		return false
	}
	for _, r := range s.References {
		if !sameFile(filepath.Join(root, s.Name, filepath.FromSlash(r.RelPath)), r.Content) {
			return false
		}
	}
	return true
}

// sameFile reports whether path holds content. A read error other than
// not-exist leaves the verdict unknown, which counts as current: the check
// must never flag (or rewrite) what it cannot read.
func sameFile(path, content string) bool {
	disk, err := os.ReadFile(path)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	return bytes.Equal(disk, []byte(content))
}
