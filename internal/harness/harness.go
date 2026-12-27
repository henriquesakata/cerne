// Package harness inspects the effective agent harness of a cerne project
// (F-0251): the merge of what cerne installs (hooks, skills, .cernerc) with
// what comes from outside the repo (user-level ~/.claude, marketplace plugins,
// MCP servers, PATH binaries, context files). Read-only by construction — it
// reports state, never repairs it.
package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/version"
)

// Origins: where an item comes from. 3 of the 5 live outside the repository —
// another machine or another dev does not inherit them on clone.
const (
	OriginProject = "project" // versioned in the repo
	OriginLocal   = "local"   // in the project tree, gitignored
	OriginUser    = "user"    // ~/.claude/**
	OriginPlugin  = "plugin"  // marketplace plugin
	OriginPath    = "path"    // external binary on PATH
)

// States. Managed artifacts (cerne-installed) get ok/divergent/missing;
// third-party artifacts get configured/broken/unmanaged — no canonical to
// diff against means no drift verdict, by design.
const (
	StateOK         = "ok"
	StateDivergent  = "divergent"
	StateMissing    = "missing"
	StateConfigured = "configured"
	StateBroken     = "broken"
	StateUnmanaged  = "unmanaged"
	// StateLeftover is a retired skill's folder still on disk (F-0758): not a
	// problem to repair, cerne decided to keep it or has yet to remove it.
	StateLeftover = "leftover"
)

// Item is one line of the inventory.
type Item struct {
	Class       string   `json:"class"`
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	Origin      string   `json:"origin"`
	State       string   `json:"state"`
	Detail      string   `json:"detail,omitempty"`
	Fix         string   `json:"fix,omitempty"`
	OutsideRepo bool     `json:"outsideRepo"`
	Consumers   []string `json:"consumers"`
}

// Class groups the inventory items of one section of the screen.
type Class struct {
	Name  string `json:"name"`
	Items []Item `json:"items"`
}

// Layer is one config source consulted; an unreadable layer is reported with
// its reason instead of failing the whole inventory (spec criterion 15).
type Layer struct {
	Path     string `json:"path"`
	Readable bool   `json:"readable"`
	Error    string `json:"error,omitempty"`
}

// Inventory is the full harness report — the /api/harness payload and the
// `cerne harness --json` output.
type Inventory struct {
	Version  string             `json:"version"`
	Classes  []Class            `json:"classes"`
	Layers   []Layer            `json:"layers"`
	Coverage []ProviderCoverage `json:"coverage"`
}

// Options parameterizes an inspection. Home is injectable so tests never read
// the developer's real ~; empty Home skips the user layer.
type Options struct {
	ProjDir string
	RepoDir string // backend clone, for learned-skill reconciliation; may be empty
	Home    string
	// CopilotHome is the Copilot user layer (COPILOT_HOME or ~/.copilot),
	// resolved by the caller; empty skips it (F-0624).
	CopilotHome string
}

// wiredHook is one hook command found in the effective settings merge.
type wiredHook struct {
	Event   string
	Matcher string
	Command string
	Origin  string
	Locator string // position in the settings file: hooks.<Event>[i].hooks[j]
}

// layerSet is the resolved settings merge: every layer consulted, the union
// of hook wirings (Claude Code merges hooks arrays across files) and the
// effective enabledPlugins map (later layers override earlier ones).
type layerSet struct {
	layers  []Layer
	hooks   []wiredHook
	plugins map[string]bool
}

// wiringFor reports the first wiring whose command mentions script.
func (ls layerSet) wiringFor(script string) (wiredHook, bool) {
	for _, h := range ls.hooks {
		if strings.Contains(h.Command, script) {
			return h, true
		}
	}
	return wiredHook{}, false
}

// readLayers reads the three Claude Code settings layers (user, project,
// local). A missing or malformed file becomes an unreadable Layer with the
// reason — never an error.
func readLayers(projDir, home string) layerSet {
	type src struct {
		path   string
		origin string
	}
	var srcs []src
	if home != "" {
		srcs = append(srcs, src{filepath.Join(home, ".claude", "settings.json"), OriginUser})
	}
	srcs = append(srcs,
		src{filepath.Join(projDir, ".claude", "settings.json"), OriginProject},
		src{filepath.Join(projDir, ".claude", "settings.local.json"), OriginLocal},
	)
	ls := layerSet{plugins: map[string]bool{}}
	for _, s := range srcs {
		raw, err := os.ReadFile(s.path)
		if err != nil {
			ls.layers = append(ls.layers, Layer{Path: s.path, Readable: false, Error: readErrReason(err)})
			continue
		}
		hooks, plugins, err := parseSettings(raw, s.origin)
		if err != nil {
			ls.layers = append(ls.layers, Layer{Path: s.path, Readable: false, Error: err.Error()})
			continue
		}
		ls.layers = append(ls.layers, Layer{Path: s.path, Readable: true})
		ls.hooks = append(ls.hooks, hooks...)
		for name, enabled := range plugins {
			ls.plugins[name] = enabled
		}
	}
	return ls
}

func readErrReason(err error) string {
	if os.IsNotExist(err) {
		return "not present"
	}
	return err.Error()
}

// parseSettings extracts every hook wiring {event, matcher, command} and the
// enabledPlugins map from one settings document.
func parseSettings(raw []byte, origin string) ([]wiredHook, map[string]bool, error) {
	var doc struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, nil, err
	}
	var out []wiredHook
	for event, entries := range doc.Hooks {
		for i, e := range entries {
			for j, h := range e.Hooks {
				loc := fmt.Sprintf("hooks.%s[%d].hooks[%d]", event, i, j)
				out = append(out, wiredHook{Event: event, Matcher: e.Matcher, Command: h.Command, Origin: origin, Locator: loc})
			}
		}
	}
	return out, doc.EnabledPlugins, nil
}

// Inspect builds the harness inventory for one project. Strictly read-only.
func Inspect(opts Options) Inventory {
	ls := readLayers(opts.ProjDir, opts.Home)
	// Read cursor hooks.json files (project + user), adding layers only when
	// they exist so the Claude Code layer count stays stable (F-0526).
	cursorLayers := readCursorHooksLayers(opts.ProjDir, opts.Home)
	ls.layers = append(ls.layers, cursorLayers...)
	ls.layers = append(ls.layers, readCopilotLayers(opts.ProjDir, opts.CopilotHome)...)

	cerne := cerneItems(opts, &ls)
	mcp := mcpItems(opts, &ls)
	plugins := pluginItems(opts, &ls)
	classes := []Class{
		{Name: "cerne", Items: cerne},
		{Name: "hooks", Items: hookItems(opts, ls)},
		{Name: "skills", Items: skillItems(opts, ls)},
		{Name: "agents", Items: agentItems(opts)},
		{Name: "plugins", Items: plugins},
		{Name: "mcp", Items: mcp},
		{Name: "config", Items: configItems(opts, ls)},
		{Name: "context", Items: contextItems(opts)},
		{Name: "providers", Items: providerItems(opts)},
	}
	usesCopilot := false
	for _, p := range hooks.DetectProviders(opts.ProjDir) {
		usesCopilot = usesCopilot || p == hooks.ProviderCopilot
	}
	annotateConsumers(classes, usesCopilot)
	inv := Inventory{
		Version:  version.Short(),
		Classes:  classes,
		Layers:   ls.layers,
		Coverage: coverage(opts, classes),
	}
	// The rows keep their state and command; one whose file the command would
	// leave alone says so, the convention of unreadableDetail (F-0563).
	for ci := range classes {
		for ii := range classes[ci].Items {
			it := &classes[ci].Items[ii]
			if why, _ := blocker(opts.ProjDir, *it); why != "" && it.Detail == "" {
				it.Detail = why + " — repair the file, then run the fix"
			}
		}
	}
	return inv
}

// CopilotHomeDir resolves the Copilot user layer (one rule, in hooks).
func CopilotHomeDir(home string) string { return hooks.CopilotHomeDir(home) }

// copilotHookFiles lists the Copilot hook files present: .github/hooks/*.json,
// .github/copilot/settings.json, then <copilotHome>/hooks/*.json, each with
// its origin. Absent files are not listed.
func copilotHookFiles(projDir, copilotHome string) []struct{ path, origin string } {
	var out []struct{ path, origin string }
	add := func(paths []string, origin string) {
		sort.Strings(paths)
		for _, p := range paths {
			out = append(out, struct{ path, origin string }{p, origin})
		}
	}
	proj, _ := filepath.Glob(filepath.Join(projDir, ".github", "hooks", "*.json"))
	add(proj, OriginCopilotProject)
	if fileExists(filepath.Join(projDir, ".github", "copilot", "settings.json")) {
		add([]string{filepath.Join(projDir, ".github", "copilot", "settings.json")}, OriginCopilotProject)
	}
	if copilotHome != "" {
		user, _ := filepath.Glob(filepath.Join(copilotHome, "hooks", "*.json"))
		add(user, OriginCopilotUser)
	}
	return out
}

// readCopilotLayers reports each Copilot hook file present as a layer; one
// that is not valid JSON is an unreadable layer with the reason. Absent files
// add nothing, so the Claude layer count stays stable (F-0624).
func readCopilotLayers(projDir, copilotHome string) []Layer {
	var out []Layer
	for _, f := range copilotHookFiles(projDir, copilotHome) {
		raw, err := os.ReadFile(f.path)
		if err == nil {
			var v any
			err = json.Unmarshal(raw, &v)
		}
		if err != nil {
			out = append(out, Layer{Path: f.path, Readable: false, Error: err.Error()})
			continue
		}
		out = append(out, Layer{Path: f.path, Readable: true})
	}
	return out
}
