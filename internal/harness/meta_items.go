package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
)

// StateDegraded marks a provider capability the surface cannot host (F-0174)
// — not broken, a documented limitation.
const StateDegraded = "degraded"

// StateSupported marks a parity row the agent's surface hosts: a property of
// the install, not something verified in the project (F-0662).
const StateSupported = "supported"

// cerneItems builds the cerne class: the tool itself as a harness piece —
// backend remote, docs.lock pin, the .cernerc keys that govern the harness
// (absent keys shown as their defaults), and whether .docs/ is materialized.
func cerneItems(opts Options, ls *layerSet) []Item {
	var items []Item

	rcPath := filepath.Join(opts.ProjDir, ".cernerc")
	if _, err := os.Stat(rcPath); err != nil {
		ls.layers = append(ls.layers, Layer{Path: rcPath, Readable: false, Error: readErrReason(err)})
	} else if cfg, _, err := project.LoadConfig(opts.ProjDir); err != nil {
		ls.layers = append(ls.layers, Layer{Path: rcPath, Readable: false, Error: err.Error()})
	} else {
		ls.layers = append(ls.layers, Layer{Path: rcPath, Readable: true})
		items = append(items, Item{
			Class: "cerne", Name: "backend", Path: ".cernerc", Origin: OriginProject,
			State: StateConfigured, Detail: cfg.Backend,
		})
		items = append(items, cernercKeyItems(cfg)...)
	}

	if lock, err := project.LoadLock(opts.ProjDir); err == nil {
		items = append(items, Item{
			Class: "cerne", Name: "docs.lock", Path: "docs.lock", Origin: OriginProject,
			State: StateConfigured, Detail: "pin: " + lock.Snapshot,
		})
	} else {
		items = append(items, Item{
			Class: "cerne", Name: "docs.lock", Path: "docs.lock", Origin: OriginProject,
			State: StateMissing, Detail: "no committed pin — run a cerne operation on the pin branch",
		})
	}

	docsItem := Item{Class: "cerne", Name: ".docs", Path: ".docs/", Origin: OriginLocal}
	if fi, err := os.Stat(filepath.Join(opts.ProjDir, ".docs", "CONTEXT.md")); err == nil && !fi.IsDir() {
		docsItem.State = StateOK
		docsItem.Detail = "projection materialized"
	} else {
		docsItem.State = StateMissing
		docsItem.Detail = "projection not materialized"
		docsItem.Fix = "cerne pull"
	}
	items = append(items, docsItem)

	return items
}

// cernercKeyItems renders the effective value of each harness-governing
// .cernerc key; a key left unset shows its default, marked as such.
func cernercKeyItems(cfg project.Config) []Item {
	boolVal := func(set bool, v bool) (string, bool) {
		return fmt.Sprintf("%v", v), set
	}
	type key struct {
		name  string
		value string
		isSet bool
	}
	keys := []key{
		{"gates.approve", cfg.Gates.ApproveGate(), cfg.Gates.Approve != ""},
		{"gates.accept", cfg.Gates.AcceptGate(), cfg.Gates.Accept != ""},
		{"work_gate", fmt.Sprintf("%v", cfg.Gates.WorkGateEnabled()), cfg.Gates.WorkGate != ""},
		{"commit_trailer", fmt.Sprintf("%v", cfg.Gates.CommitTrailerEnabled()), cfg.Gates.CommitTrailer != ""},
	}
	v, set := boolVal(cfg.CompileOnPush, cfg.CompileOnPush)
	keys = append(keys, key{"compile_on_push", v, set})
	keys = append(keys, key{"pin_branch", orDefault(cfg.PinBranch, "(unpinned)"), cfg.PinBranch != ""})
	v, set = boolVal(cfg.SyncSkills, cfg.SyncSkills)
	keys = append(keys, key{"sync_skills", v, set})
	v, set = boolVal(cfg.Skills.Superpowers, cfg.Skills.Superpowers)
	keys = append(keys, key{"skills.superpowers", v, set}) // F-0542
	v, set = boolVal(cfg.OKF, cfg.OKF)
	keys = append(keys, key{"okf", v, set})

	items := make([]Item, 0, len(keys))
	for _, k := range keys {
		detail := k.value
		if !k.isSet {
			detail = "default: " + k.value
		}
		items = append(items, Item{
			Class: "cerne", Name: k.name, Path: ".cernerc", Origin: OriginProject,
			State: StateConfigured, Detail: detail,
		})
	}
	return items
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// contextItems lists the agent context files: present without a canonical to
// compare against, so always unmanaged — presence and origin only.
func contextItems(opts Options) []Item {
	var items []Item
	for _, name := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md"} {
		if _, err := os.Stat(filepath.Join(opts.ProjDir, name)); err == nil {
			items = append(items, Item{
				Class: "context", Name: name, Path: name,
				Origin: OriginProject, State: StateUnmanaged,
			})
		}
	}
	// Copilot's instruction files (F-0624). The managed cerne.instructions.md
	// and cerne-review.instructions.md stay on their "copilot: …instructions" provider rows.
	items = append(items, copilotInstructionItems(filepath.Join(opts.ProjDir, ".github"), ".github/", OriginCopilotProject, false)...)
	if opts.CopilotHome != "" {
		items = append(items, copilotInstructionItems(opts.CopilotHome, "~/.copilot/", OriginCopilotUser, true)...)
	}
	if opts.Home != "" {
		p := filepath.Join(opts.Home, ".claude", "CLAUDE.md")
		if _, err := os.Stat(p); err == nil {
			items = append(items, Item{
				Class: "context", Name: "~/.claude/CLAUDE.md", Path: p,
				Origin: OriginUser, State: StateUnmanaged, OutsideRepo: true,
			})
		}
	}
	return items
}

// copilotInstructionItems lists base/copilot-instructions.md and every
// base/instructions/**/*.instructions.md except the cerne-managed copies; label
// prefixes the name.
func copilotInstructionItems(base, label, origin string, outside bool) []Item {
	var files []string
	if fileExists(filepath.Join(base, "copilot-instructions.md")) {
		files = append(files, "copilot-instructions.md")
	}
	root := filepath.Join(base, "instructions")
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".instructions.md") || d.Name() == "cerne.instructions.md" || d.Name() == "cerne-review.instructions.md" {
			return nil
		}
		rel, _ := filepath.Rel(base, p)
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	items := make([]Item, 0, len(files))
	for _, f := range files {
		items = append(items, Item{
			Class: "context", Name: label + f, Path: filepath.Join(base, filepath.FromSlash(f)),
			Origin: origin, State: StateUnmanaged, OutsideRepo: outside,
		})
	}
	return items
}

// pluginItems lists the marketplace plugins the effective settings enable:
// version from the local registry when installed, broken when the registry
// has no trace of an enabled plugin. Disabled installs are not "used" and
// stay out of the inventory.
func pluginItems(opts Options, ls *layerSet) []Item {
	return append(claudePluginItems(opts, ls), copilotPluginItems(opts.CopilotHome)...)
}

// copilotPluginItems lists <copilotHome>/installed-plugins/<marketplace>/<plugin>
// as "<plugin>@<marketplace>" and installed-plugins/_direct/<id> as "<id>".
// Only directory names are read (F-0624).
func copilotPluginItems(copilotHome string) []Item {
	if copilotHome == "" {
		return nil
	}
	root := filepath.Join(copilotHome, "installed-plugins")
	var items []Item
	add := func(name, dir string) {
		items = append(items, Item{
			Class: "plugins", Name: name, Path: dir, Origin: OriginPlugin,
			State: StateConfigured, OutsideRepo: true,
		})
	}
	for _, market := range subdirs(root) {
		for _, plugin := range subdirs(filepath.Join(root, market)) {
			if market == "_direct" {
				add(plugin, filepath.Join(root, market, plugin))
			} else {
				add(plugin+"@"+market, filepath.Join(root, market, plugin))
			}
		}
	}
	return items
}

// subdirs returns the sorted names of the directories in dir.
func subdirs(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

func claudePluginItems(opts Options, ls *layerSet) []Item {
	if opts.Home == "" {
		return nil
	}
	installed := map[string]string{} // name@marketplace -> version
	regPath := filepath.Join(opts.Home, ".claude", "plugins", "installed_plugins.json")
	if raw, err := os.ReadFile(regPath); err == nil {
		var doc struct {
			Plugins map[string][]struct {
				Version string `json:"version"`
			} `json:"plugins"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			ls.layers = append(ls.layers, Layer{Path: regPath, Readable: false, Error: err.Error()})
		} else {
			ls.layers = append(ls.layers, Layer{Path: regPath, Readable: true})
			for name, entries := range doc.Plugins {
				v := ""
				if len(entries) > 0 {
					v = entries[0].Version
				}
				installed[name] = v
			}
		}
	}

	names := make([]string, 0, len(ls.plugins))
	for name, enabled := range ls.plugins {
		if enabled {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	items := make([]Item, 0, len(names))
	for _, name := range names {
		it := Item{
			Class: "plugins", Name: name, Path: regPath,
			Origin: OriginPlugin, OutsideRepo: true,
		}
		if v, ok := installed[name]; ok {
			it.State = StateConfigured
			it.Detail = "version " + orDefault(v, "unknown")
		} else {
			it.State = StateBroken
			it.Detail = "enabled in settings but not in the installed-plugins registry"
		}
		items = append(items, it)
	}
	return items
}

// providerItems renders the F-0174 parity matrix for each provider whose
// config directory exists in the project — the same table the installer uses.
func providerItems(opts Options) []Item {
	var items []Item
	for _, p := range hooks.DetectProviders(opts.ProjDir) {
		for _, row := range hooks.ParityRows() {
			it := Item{
				Class:  "providers",
				Name:   string(p) + ": " + row.Capability,
				Path:   providerPath(p),
				Origin: OriginProject,
			}
			if deg, reason := row.Degraded(p); deg {
				it.State = StateDegraded
				it.Detail = reason
			} else {
				// What the agent can host, not a check of this project (F-0662).
				it.State = StateSupported
				it.Detail = row.For(p)
			}
			items = append(items, it)
		}
		items = append(items, providerAssets(opts, p, nil)...)
	}
	return items
}

// providerAssets is what cerne delivers to agent p and p reads, each with its
// real file state (F-0662): the rows of the Providers class for a detected
// agent, and the basis of the coverage of every one. Claude Code has no rows of
// its own: its assets are the managed hooks and skills of classes it consumes.
func providerAssets(opts Options, p hooks.Provider, classes []Class) []Item {
	switch p {
	case hooks.ProviderClaude:
		return claudeAssets(classes)
	case hooks.ProviderCopilot:
		return copilotItems(opts.ProjDir, opts.CopilotHome)
	case hooks.ProviderCursor:
		return cursorItems(opts.ProjDir)
	case hooks.ProviderCodex:
		return codexItems(opts.ProjDir)
	case hooks.ProviderGemini:
		return geminiItems(opts.ProjDir)
	case hooks.ProviderDroid:
		return droidItems(opts.ProjDir)
	}
	return nil
}

// claudeAssets keeps the managed lines (ok, divergent or missing; third-party
// ones are configured, broken or unmanaged) of hooks and skills that Claude
// Code consumes, one per name and path.
func claudeAssets(classes []Class) []Item {
	var items []Item
	seen := map[string]bool{}
	for _, c := range classes {
		if c.Name != "hooks" && c.Name != "skills" {
			continue
		}
		for _, it := range c.Items {
			managed := it.State == StateOK || it.State == StateDivergent || it.State == StateMissing
			if key := it.Name + "\x00" + it.Path; managed && !seen[key] && consumes(it, string(hooks.ProviderClaude)) {
				seen[key] = true
				items = append(items, it)
			}
		}
	}
	return items
}

// geminiItems lists what the Gemini install put in the project.
func geminiItems(projDir string) []Item {
	const fixHook, fixSkill = "cerne hook install --provider gemini", "cerne skill install --provider gemini"
	return stateItems(projDir, []stateRow{
		{"gemini: hooks file", ".gemini/settings.json", hooks.GeminiHooksState(projDir), fixHook},
		{"gemini: shell environment", ".gemini/.env", hooks.GeminiEnvState(projDir), fixHook},
		{"gemini: skill", ".gemini/skills/cerne-authoring/SKILL.md", skills.GuideState(projDir, hooks.ProviderGemini), fixSkill},
		{"gemini: GEMINI.md pointer", "GEMINI.md", skills.PointerState(projDir, hooks.ProviderGemini), fixSkill},
	})
}

// copilotItems lists what the Copilot install put in the project, each with
// the same ok / divergent / missing state as the other agents' assets (F-0444).
func copilotItems(projDir, copilotHome string) []Item {
	const fixHook, fixSkill = "cerne hook install --provider copilot", "cerne skill install"
	items := stateItems(projDir, []stateRow{
		{"copilot: hooks file", ".github/hooks/cerne.json", hooks.CopilotHooksState(projDir), fixHook},
		{"copilot: skill", skills.CopilotGuidePath(projDir), skills.CopilotSkillState(projDir), fixSkill},
		{"copilot: instructions", ".github/instructions/cerne.instructions.md", skills.CopilotInstructionsState(projDir), fixSkill},
		{"copilot: review instructions", ".github/instructions/cerne-review.instructions.md", skills.CopilotReviewState(projDir), fixSkill},
		{"copilot: mcp server", ".mcp.json", hooks.CopilotMCPState(projDir), fixHook},
	})
	if it, ok := copilotTrustItem(projDir, copilotHome); ok {
		items = append(items, it)
	}
	return items
}

// copilotTrustItem is the folder trust of the Copilot (F-0638): an untrusted
// folder makes it skip the hooks the install wrote, so it only counts when
// .github/hooks/cerne.json is there. Read-only.
func copilotTrustItem(projDir, copilotHome string) (Item, bool) {
	if copilotHome == "" || hooks.CopilotHooksState(projDir) == hooks.FileMissing {
		return Item{}, false
	}
	state, path := hooks.CopilotTrust(projDir, copilotHome)
	it := Item{Class: "providers", Name: "copilot folder trust", Path: path, Origin: OriginUser, OutsideRepo: true}
	switch state {
	case hooks.TrustTrusted:
		it.State = StateConfigured
	case hooks.TrustUntrusted:
		it.State, it.Fix = StateBroken, hooks.CopilotTrustFix()
		it.Detail = "Copilot does not list this folder in trustedFolders, so it skips the cerne hooks"
	default:
		it.State = StateUnmanaged
		it.Detail = "cannot read trustedFolders from this file: Copilot asks to trust the folder in its first session"
	}
	return it, true
}

// droidItems lists what the Droid install put in the project (F-0569): the
// skill and its pointer are the copy Codex reads too.
func droidItems(projDir string) []Item {
	const fixHook, fixSkill = "cerne hook install --provider droid", "cerne skill install --provider droid"
	return stateItems(projDir, []stateRow{
		{"droid: hooks", ".factory/settings.json", hooks.DroidHooksState(projDir), fixHook},
		{"droid: skill", ".agents/skills/cerne-authoring/SKILL.md", skills.GuideState(projDir, hooks.ProviderDroid), fixSkill},
		{"droid: AGENTS.md pointer", "AGENTS.md", skills.PointerState(projDir, hooks.ProviderDroid), fixSkill},
		{"droid: mcp server", ".factory/mcp.json", hooks.DroidMCPState(projDir), fixHook},
	})
}

// stateRow is one install asset of an agent with its file state.
type stateRow struct{ name, path, state, fix string }

// stateItems turns file states into inventory items, the fix on every
// divergent or missing one.
func stateItems(projDir string, rows []stateRow) []Item {
	items := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := Item{Class: "providers", Name: r.name, Path: r.path, Origin: OriginProject}
		switch r.state {
		case hooks.FileOK:
			it.State = StateOK
		case hooks.FileDivergent:
			it.State, it.Fix, it.Detail = StateDivergent, r.fix, unreadableDetail(projDir, r.path)
		default:
			it.State, it.Fix = StateMissing, r.fix
		}
		items = append(items, it)
	}
	return items
}

// cursorItems lists what the Cursor install put in the project, each with
// the same ok / divergent / missing state as the other agents' assets (F-0526).
func cursorItems(projDir string) []Item {
	const fixHook, fixSkill = "cerne hook install --provider cursor", "cerne skill install"
	rows := []struct{ name, path, state, fix string }{
		{"cursor: rules file", ".cursor/rules/cerne.mdc", hooks.CursorRuleState(projDir), fixHook},
		{"cursor: hooks file", ".cursor/hooks.json", hooks.CursorHooksState(projDir), fixHook},
		{"cursor: sandbox file", ".cursor/sandbox.json", hooks.CursorSandboxState(projDir), fixHook},
		{"cursor: mcp server", ".cursor/mcp.json", hooks.CursorMCPState(projDir), fixHook},
		{"cursor: skill", ".cursor/skills/cerne-authoring/SKILL.md", skills.CursorSkillState(projDir), fixSkill},
	}
	items := make([]Item, 0, len(rows))
	for _, r := range rows {
		// sandbox file: skip it only when no folder is needed and the project
		// has no sandbox.json; a user file that opens every folder shows ok
		// (F-0568, the rule of codexItems).
		if r.name == "cursor: sandbox file" && r.state == hooks.FileOK && !hooks.SandboxNeeded(projDir) {
			if _, err := os.Stat(filepath.Join(projDir, ".cursor", "sandbox.json")); os.IsNotExist(err) {
				continue // absent and not required: nothing to report
			}
		}
		it := Item{Class: "providers", Name: r.name, Path: r.path, Origin: OriginProject}
		switch r.state {
		case hooks.FileOK:
			it.State = StateOK
		case hooks.FileDivergent:
			it.State, it.Fix, it.Detail = StateDivergent, r.fix, unreadableDetail(projDir, r.path)
		default: // FileMissing
			it.State, it.Fix = StateMissing, r.fix
		}
		items = append(items, it)
	}
	return items
}

// codexItems lists what cerne delivers and Codex reads (F-0662): the hook
// file, the environment it gives the shell, the skill, the AGENTS.md pointer
// and the sandbox profile.
func codexItems(projDir string) []Item {
	const fixHook, fixSkill = "cerne hook install --provider codex", "cerne skill install --provider codex"
	const guide = ".agents/skills/cerne-authoring/SKILL.md"
	items := stateItems(projDir, []stateRow{
		{"codex: hooks file", ".codex/hooks.json", hooks.CodexHooksState(projDir), fixHook},
		{"codex: shell environment", ".codex/config.toml", hooks.CodexEnvState(projDir), fixHook},
		{"codex: skill", guide, skills.GuideState(projDir, hooks.ProviderCodex), fixSkill},
		{"codex: AGENTS.md pointer", "AGENTS.md", skills.PointerState(projDir, hooks.ProviderCodex), fixSkill},
	})
	// The install leaves a config.toml of the person's own as it is.
	if env := &items[1]; env.State == StateDivergent {
		env.State = StateBroken
		env.Fix = "add to .codex/config.toml by hand:\n" + hooks.CodexEnvFragment
		if env.Detail == "" {
			env.Detail = "the file has no CERNE_PROVIDER and the install does not edit an existing file"
		}
	}
	// Codex reads AGENTS.override.md instead of AGENTS.md in the same folder
	// (R-0035).
	if raw, err := os.ReadFile(filepath.Join(projDir, "AGENTS.override.md")); err == nil &&
		strings.TrimSpace(string(raw)) != "" && !strings.Contains(string(raw), guide) {
		p := &items[3]
		p.State = StateBroken
		p.Detail = "AGENTS.override.md is not empty, so Codex reads it instead of AGENTS.md"
		p.Fix = "add the guide path `" + guide + "` to AGENTS.override.md, or delete that file"
	}
	return append(items, codexSandboxItem(projDir)...)
}

// codexSandboxItem lists the Codex sandbox profile with the ok / divergent /
// missing state of the other agents' assets (F-0563). A project that needs no
// folder opened and has no .codex/config.toml has nothing to report.
func codexSandboxItem(projDir string) []Item {
	state := hooks.CodexSandboxState(projDir)
	if state == hooks.FileOK && !hooks.SandboxNeeded(projDir) {
		if _, err := os.Stat(filepath.Join(projDir, ".codex", "config.toml")); os.IsNotExist(err) {
			return nil
		}
	}
	it := stateItems(projDir, []stateRow{{"codex: sandbox profile", ".codex/config.toml", state, "cerne hook install --provider codex"}})[0]
	read := "read with the user's $CODEX_HOME/config.toml (~/.codex by default)"
	if it.Detail != "" {
		read = it.Detail + "; " + read
	}
	it.Detail = read
	// Where the install would skip it, no command repairs the row: the note is
	// the manual step. A file that does not parse keeps "repair the file"
	// (F-0563).
	if state != hooks.FileOK && unreadableDetail(projDir, it.Path) == "" {
		if byHand := hooks.CodexSandboxByHand(projDir); byHand != "" {
			it.State, it.Fix = StateBroken, byHand
			it.Detail = "the install does not write it; " + read
		}
	}
	return []Item{it}
}

// providerPath is the project directory a provider's install lives in.
func providerPath(p hooks.Provider) string {
	return hooks.ConfigDir(p) + "/"
}

// configItems lists the settings layers as inventory lines, so the screen's
// Configuração section shows where each layer lives and whether it loaded.
func configItems(opts Options, ls layerSet) []Item {
	items := make([]Item, 0, len(ls.layers))
	for _, l := range ls.layers {
		name := filepath.Base(l.Path)
		origin := OriginProject
		outside := false
		// Project prefix wins over home prefix: a project checked out under
		// the user's home is still the project.
		inProject := strings.HasPrefix(l.Path, opts.ProjDir+string(filepath.Separator))
		switch {
		// A Copilot layer: .github/** in the project, or the Copilot home
		// (checked before Home — COPILOT_HOME may sit anywhere).
		case inProject && strings.HasPrefix(l.Path, filepath.Join(opts.ProjDir, ".github")+string(filepath.Separator)):
			origin = OriginCopilotProject
		case opts.CopilotHome != "" && strings.HasPrefix(l.Path, opts.CopilotHome+string(filepath.Separator)):
			origin = OriginCopilotUser
			outside = true
		case inProject && strings.HasSuffix(name, ".local.json"):
			origin = OriginLocal
		case inProject:
			origin = OriginProject
		case opts.Home != "" && strings.HasPrefix(l.Path, opts.Home+string(filepath.Separator)):
			origin = OriginUser
			outside = true
		}
		it := Item{
			Class: "config", Name: name, Path: l.Path,
			Origin: origin, State: StateConfigured, OutsideRepo: outside,
		}
		if !l.Readable {
			if l.Error == "not present" {
				continue // an absent optional layer is not an inventory line
			}
			it.State = StateBroken
			it.Detail = l.Error
		}
		items = append(items, it)
	}
	return items
}

// unreadableDetail says why the fix alone cannot repair a divergent file: the
// install leaves a file it cannot parse untouched (B-0123), so the file has to
// be repaired first. A file that parses gets no detail.
func unreadableDetail(projDir, path string) string {
	raw, err := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(path)))
	if err != nil {
		return ""
	}
	format := ""
	switch filepath.Ext(path) {
	case ".json":
		if !json.Valid(raw) {
			format = "JSON"
		}
	case ".toml":
		var v map[string]any
		if _, err := toml.Decode(string(raw), &v); err != nil {
			format = "TOML"
		}
	}
	if format == "" {
		return ""
	}
	return "not valid " + format + ": the install leaves it untouched — repair the file, then run the fix"
}
