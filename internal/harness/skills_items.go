package harness

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
)

const (
	fixSkillInstall = "cerne skill install"
	fixSkillSync    = "cerne skill sync"
	// fixSkillInstallCursor keeps a Cursor-only project without .claude (F-0527).
	fixSkillInstallCursor = "cerne skill install --provider cursor"
)

// skillItems builds the Skills class: canonical cerne skills diffed against
// the embed, learned-* dirs reconciled (dry-run) against the backend's
// promoted entities, third-party project skills and user-level skills.
// cerne-managed skills are gitignored → origin local.
func skillItems(opts Options, ls layerSet) []Item {
	var items []Item
	// .cursor/skills in a Cursor-only project, .claude/skills otherwise (F-0527).
	skillsDir := skills.ProjectSkillsDir(opts.ProjDir)
	rel, _ := filepath.Rel(opts.ProjDir, skillsDir)
	cursorOnly := skills.CursorOnly(opts.ProjDir)
	install := fixSkillInstall
	if cursorOnly {
		install = fixSkillInstallCursor
	}
	// Without .claude/ a plain install leaves Claude Code out of a project of
	// other agents, so its repair names it (F-0662).
	if filepath.ToSlash(rel) == ".claude/skills" && !hooks.Detected(opts.ProjDir, hooks.ProviderClaude) {
		install += " --provider claude"
	}

	retired := skills.Retired(opts.ProjDir)
	leftover := map[string]bool{} // absolute paths, listed by leftoverItems alone
	for _, f := range retired {
		leftover[filepath.Join(opts.ProjDir, filepath.FromSlash(f.Path))] = true
	}

	stale := map[string]bool{}
	for _, n := range skills.Stale(opts.ProjDir) {
		stale[n] = true
	}
	canonical := map[string]bool{}
	for _, s := range skills.All() {
		canonical[s.Name] = true
		it := Item{
			Class:  "skills",
			Name:   s.Name,
			Path:   filepath.Join(rel, filepath.FromSlash(s.RelPath)),
			Origin: OriginLocal,
		}
		switch {
		// First: Stale does not name a copy no renewal writes (B-0173).
		case !fileExists(filepath.Join(skillsDir, filepath.FromSlash(s.RelPath))):
			it.State = StateMissing
			it.Fix = install
		case !stale[s.Name]:
			it.State = StateOK
		default:
			it.State = StateDivergent
			it.Detail = "differs from the canonical skill of this cerne build"
			it.Fix = install
		}
		items = append(items, it)
	}

	// Learned skills: what SyncLearned would write vs what is on disk.
	want := map[string]string{}
	learnedKnown := opts.RepoDir != ""
	// skills.learned off: no learned-* is expected (F-0663).
	if learnedKnown && project.LearnedSkills(opts.ProjDir) {
		if learned, err := skills.LoadPromoted(opts.RepoDir); err == nil {
			want = skills.WantLearned(learned)
		} else {
			learnedKnown = false
		}
	}
	if learnedKnown {
		names := make([]string, 0, len(want))
		for name := range want {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			it := Item{
				Class:  "skills",
				Name:   name,
				Path:   filepath.Join(rel, name, "SKILL.md"),
				Origin: OriginLocal,
			}
			disk, err := os.ReadFile(filepath.Join(skillsDir, name, "SKILL.md"))
			switch {
			case err != nil:
				it.State = StateMissing
				it.Detail = "promoted entity not materialized"
				it.Fix = fixSkillSync
			case string(disk) == want[name]:
				it.State = StateOK
			default:
				it.State = StateDivergent
				it.Detail = "differs from the promoted entity's render"
				it.Fix = fixSkillSync
			}
			items = append(items, it)
		}
	}

	// Remaining project skill dirs: learned orphans (backing entity gone) or
	// third-party skills the project carries.
	if entries, err := os.ReadDir(skillsDir); err == nil {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() && !canonical[e.Name()] {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			if _, expected := want[name]; expected {
				continue
			}
			it := Item{
				Class:  "skills",
				Name:   name,
				Path:   filepath.Join(rel, name),
				Origin: OriginProject,
			}
			if strings.HasPrefix(name, skills.LearnedPrefix) && learnedKnown {
				it.Origin = OriginLocal
				it.State = StateDivergent
				it.Detail = "no promoted entity backs it in the backend"
				it.Fix = fixSkillSync
			} else {
				it.State = StateUnmanaged
			}
			items = append(items, it)
		}
	}

	// User-level skills: present on this machine only.
	if opts.Home != "" {
		userDir := filepath.Join(opts.Home, ".claude", "skills")
		if entries, err := os.ReadDir(userDir); err == nil {
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				if e.IsDir() {
					names = append(names, e.Name())
				}
			}
			sort.Strings(names)
			for _, name := range names {
				items = append(items, Item{
					Class:       "skills",
					Name:        name,
					Path:        filepath.Join(userDir, name),
					Origin:      OriginUser,
					State:       StateConfigured,
					OutsideRepo: true,
				})
			}
		}
	}

	// Project .cursor/skills/ — Cursor reads natively (R-0066).
	// cerne-authoring, if installed, is compared against the canonical embed;
	// third-party skills are listed as unmanaged.
	// A Cursor-only project's .cursor/skills is the class above already.
	if !cursorOnly {
		items = append(items, cursorSkillItems(opts.ProjDir, false)...)
	}

	// User ~/.cursor/skills/ — Cursor reads natively.
	if opts.Home != "" {
		items = append(items, cursorSkillItems(opts.Home, true)...)
	}

	// Project .agents/skills/ — read by Cursor, Codex, Gemini, Copilot
	// (agent-skills standard, R-0064).
	items = append(items, agentsSkillItems(opts.ProjDir, false)...)

	// User ~/.agents/skills/.
	if opts.Home != "" {
		items = append(items, agentsSkillItems(opts.Home, true)...)
	}

	// Copilot's own skill roots: .github/skills (project) and
	// <CopilotHome>/skills (user) (F-0624).
	// The project's own skills dir, when it is .github/skills, is the class
	// above already; with Copilot sharing .claude/skills, what is left in
	// .github/skills is not managed (F-0630).
	ghSkills := filepath.Join(opts.ProjDir, ".github", "skills")
	switch {
	case skillsDir == ghSkills:
	case skills.CopilotDir(opts.ProjDir) != ghSkills:
		items = append(items, copilotSkillItems(ghSkills, OriginCopilotProject, "")...)
	default:
		items = append(items, copilotSkillItems(ghSkills, OriginCopilotProject, opts.ProjDir)...)
	}
	if opts.CopilotHome != "" {
		items = append(items, copilotSkillItems(filepath.Join(opts.CopilotHome, "skills"), OriginCopilotUser, "")...)
	}

	items = slices.DeleteFunc(items, func(it Item) bool {
		path := it.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(opts.ProjDir, path)
		}
		dir := strings.TrimSuffix(path, string(filepath.Separator)+"SKILL.md")
		return leftover[dir]
	})
	return append(items, leftoverItems(retired)...)
}

// leftoverItems is what skills.Retired reads: the reason a folder stays and the
// command that removes it, or the install that would remove it (F-0758).
func leftoverItems(retired []skills.RetiredFolder) []Item {
	var items []Item
	for _, f := range retired {
		it := Item{
			Class: "skills", Name: path.Base(f.Path), Path: f.Path, Origin: OriginLocal,
			State: StateLeftover, Detail: "merged into cerne-authoring; kept: " + f.Reason, Fix: f.Command,
		}
		switch {
		case f.Agent == hooks.ProviderCopilot:
			it.Origin = OriginCopilotProject
		case strings.HasPrefix(f.Command, "git "):
			it.Origin = OriginProject
		}
		if f.Reason == "" {
			it.Detail, it.Fix = "merged into cerne-authoring", fixSkillInstall
		}
		items = append(items, it)
	}
	return items
}

// copilotSkillItems lists the skills under dir. With projDir set, the managed
// cerne-authoring copy takes the state of the "copilot: skill" row; every
// other skill is configured — no canonical to diff against.
func copilotSkillItems(dir, origin, projDir string) []Item {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var items []Item
	for _, name := range names {
		it := Item{
			Class: "skills", Name: name, Path: filepath.Join(dir, name),
			Origin: origin, State: StateConfigured, OutsideRepo: origin == OriginCopilotUser,
		}
		if projDir != "" && name == "cerne-authoring" {
			switch skills.CopilotSkillState(projDir) {
			case hooks.FileOK:
				it.State = StateOK
			case hooks.FileDivergent:
				it.State, it.Fix = StateDivergent, fixSkillInstall
				it.Detail = "differs from the canonical skill of this cerne build"
			default:
				it.State, it.Fix = StateMissing, fixSkillInstall
			}
		}
		items = append(items, it)
	}
	return items
}

// cursorSkillItems lists skills under <base>/.cursor/skills/ — the cerne-authoring
// skill is compared against the embed; others are unmanaged.
func cursorSkillItems(base string, outside bool) []Item {
	dir := filepath.Join(base, ".cursor", "skills")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	origin := OriginProject
	if outside {
		origin = OriginUser
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	var items []Item
	const cursorAuthoringName = "cerne-authoring"
	for _, name := range names {
		skillDir := filepath.Join(dir, name)
		it := Item{
			Class:       "skills",
			Name:        name,
			Path:        filepath.Join(skillDir, "SKILL.md"),
			Origin:      origin,
			OutsideRepo: outside,
		}
		if name == cursorAuthoringName && !outside {
			// Managed copy: the same check as the "cursor: skill" row.
			switch skills.CursorSkillState(base) {
			case hooks.FileOK:
				it.State = StateOK
			case hooks.FileDivergent:
				it.State, it.Fix = StateDivergent, fixSkillInstall
				it.Detail = "differs from the canonical skill of this cerne build"
			default:
				it.State, it.Fix = StateMissing, fixSkillInstall
			}
		} else {
			it.State = StateConfigured
			if name == cursorAuthoringName {
				// User-level cerne-authoring — not managed by this project's cerne.
				it.State = StateUnmanaged
			}
		}
		items = append(items, it)
	}
	return items
}

// agentsSkillItems lists skills under <base>/.agents/skills/ as unmanaged; the
// project's cerne-authoring copy, which cerne manages, is compared with the
// embed (F-0662).
func agentsSkillItems(base string, outside bool) []Item {
	dir := filepath.Join(base, ".agents", "skills")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	origin := OriginProject
	if outside {
		origin = OriginUser
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	items := make([]Item, 0, len(names))
	for _, name := range names {
		it := Item{
			Class:       "skills",
			Name:        name,
			Path:        filepath.Join(dir, name),
			Origin:      origin,
			State:       StateUnmanaged,
			OutsideRepo: outside,
		}
		if name == "cerne-authoring" && !outside {
			switch skills.GuideState(base, hooks.ProviderCodex) {
			case hooks.FileOK:
				it.State = StateOK
			case hooks.FileDivergent:
				it.State, it.Fix = StateDivergent, "cerne skill install --provider codex"
				it.Detail = "differs from the canonical skill of this cerne build"
			}
		}
		items = append(items, it)
	}
	return items
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
