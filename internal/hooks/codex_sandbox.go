package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// F-0474: Codex runs tool commands in a sandbox whose default profile
// (:workspace) writes only the project, /tmp and $TMPDIR. cerne keeps its
// cache and local backend in the user's home, so every cerne command fails
// there. A project .codex/config.toml (read only in a trusted project) can
// widen the sandbox with a profile that extends :workspace, probed on
// codex-cli 0.169.0 (plan.md of F-0474). Paths use ~/ so the versioned file
// is valid on every machine of the team.

const (
	codexSandboxAsset  = "codex: config.toml (sandbox)"
	codexSandboxMarker = "# cerne (F-0474): sandbox"
)

// sandboxPaths returns the folders an agent sandbox must open for cerne
// (shared by the Codex and Cursor adapters, F-0512): portable ones (~/… forms,
// safe to commit) and machine-specific ones (env overrides, a backend outside
// the home), which are printed instead of written.
//
// .cernerc is writable from inside the sandbox, so its values are checked
// before they widen it (F-0512 review): a project_id that is not one folder
// name opens no cache folder, and a local backend opens only when it is a git
// repository that is neither the home nor holds it. What is left out comes
// back in notes.
func sandboxPaths(projDir string) (portable, machine, notes []string, err error) {
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		return nil, nil, nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, nil, err
	}
	tilde := func(p string) (string, bool) {
		rel, err := filepath.Rel(home, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", false
		}
		return "~/" + filepath.ToSlash(rel), true
	}

	switch id := cfg.ProjectID; {
	case !safeSegment(id):
		notes = append(notes, fmt.Sprintf("project_id %q is not a single folder name, so no cache folder is opened", id))
	case os.Getenv("CERNE_CACHE_DIR") != "" || os.Getenv("XDG_CACHE_HOME") != "":
		cache, cErr := project.CacheDir(id)
		if cErr != nil {
			return nil, nil, nil, cErr
		}
		machine = append(machine, cache)
	default:
		portable = append(portable,
			"~/Library/Caches/cerne/"+cfg.ProjectID, // macOS os.UserCacheDir
			"~/.cache/cerne/"+cfg.ProjectID,         // Linux os.UserCacheDir
		)
	}
	if cfg.Backend != "" && gitback.IsLocalPath(cfg.Backend) {
		b := cfg.Backend
		if !filepath.IsAbs(b) {
			b = filepath.Join(projDir, b)
		}
		b = filepath.Clean(b)
		if within(projDir, b) {
			return portable, machine, notes, nil // inside the project: already writable
		}
		rb := resolved(b)
		switch t, ok := tilde(b); {
		case within(rb, resolved(home)):
			notes = append(notes, "the local backend "+b+" is your home or holds it, so it is not opened")
		case !isGitRepo(rb):
			notes = append(notes, "the local backend "+b+" is not a git repository, so it is not opened")
		case ok:
			portable = append(portable, t)
		default:
			machine = append(machine, b)
		}
	}
	return portable, machine, notes, nil
}

// withPathNotes adds what sandboxPaths left out to the adapter's result for
// asset, or reports it alone when there is none.
func withPathNotes(rs []Result, asset string, notes []string) []Result {
	if len(notes) == 0 {
		return rs
	}
	n := strings.Join(notes, "; ")
	for i := range rs {
		if rs[i].Asset == asset {
			if rs[i].Note != "" {
				n = rs[i].Note + "; " + n
			}
			rs[i].Note = n
			return rs
		}
	}
	return append(rs, Result{Asset: asset, Status: StatusSkipped, Note: n})
}

// safeSegment: one folder name, nothing that climbs or roots the path.
func safeSegment(id string) bool {
	return id != "" && id != "." && !strings.Contains(id, "..") && !strings.ContainsAny(id, `/\`) && !filepath.IsAbs(id)
}

// within reports whether p is dir or lies inside it.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolved follows symlinks when it can (macOS /var -> /private/var).
func resolved(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// isGitRepo: a working copy (.git) or a bare repository (HEAD and objects/).
func isGitRepo(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return true
	}
	head, hErr := os.Stat(filepath.Join(dir, "HEAD"))
	objs, oErr := os.Stat(filepath.Join(dir, "objects"))
	return hErr == nil && !head.IsDir() && oErr == nil && objs.IsDir()
}

// codexNetworkTable (F-0484): codex-cli 0.169.0 has no domain list for the
// profile's network, only this switch.
const codexNetworkTable = "[permissions.cerne.network]\nenabled = true\n"

// codexNetworkState parses a config.toml: is permissions.cerne.network present,
// and is its enabled key true? An unparsable file reads as absent.
func codexNetworkState(raw string) (enabled, present bool) {
	var c struct {
		Permissions map[string]struct {
			Network map[string]any `toml:"network"`
		} `toml:"permissions"`
	}
	if _, err := toml.Decode(raw, &c); err != nil {
		return false, false
	}
	n := c.Permissions["cerne"].Network
	if n == nil {
		return false, false
	}
	e, _ := n["enabled"].(bool)
	return e, true
}

// CodexNetworkOpen reports whether the project's .codex/config.toml opens the
// network in the cerne profile.
func CodexNetworkOpen(projDir string) bool {
	raw, err := os.ReadFile(filepath.Join(projDir, ".codex", "config.toml"))
	if err != nil {
		return false
	}
	en, _ := codexNetworkState(string(raw))
	return en
}

// codexFilesystemHeader is the table the install writes the folders under.
const codexFilesystemHeader = "[permissions.cerne.filesystem]\n"

// updateCodexBlock brings a file that already has the F-0474 block up to what
// the explicit install wants (F-0563): it adds the folders the cerne profile
// lacks under its filesystem table, keeping every folder and user line there,
// and the network table when asked (F-0484). The result is validated before
// writing; a profile without the table header is left for a manual edit.
func updateCodexBlock(path, body string, portable []string, network, dry bool) Result {
	modes, _ := codexFilesystem(body)
	var missing, other []string
	for _, p := range portable {
		switch m, ok := modes[p]; {
		case !ok:
			missing = append(missing, p)
		case m != "write":
			other = append(other, fmt.Sprintf("%s is %q", p, m))
		}
	}
	if len(other) > 0 { // the user's mode: named, never rewritten
		return Result{Asset: codexSandboxAsset, Status: StatusSkipped, Note: "in the cerne profile " + strings.Join(other, ", ") + " — set it to \"write\" for cerne to work in the sandbox"}
	}
	out := body
	var said []string
	if len(missing) > 0 {
		var add strings.Builder
		for _, p := range missing {
			add.WriteString(strconv.Quote(p) + " = \"write\"\n")
		}
		i := -1
		if strings.HasPrefix(out, codexFilesystemHeader) {
			i = 0
		} else if j := strings.Index(out, "\n"+codexFilesystemHeader); j >= 0 {
			i = j + 1
		}
		if i < 0 {
			return Result{Asset: codexSandboxAsset, Status: StatusSkipped, Note: "found no line " + strings.TrimSpace(codexFilesystemHeader) + " to add under — add these folders to the cerne profile with = \"write\": " + strings.Join(missing, ", ")}
		}
		i += len(codexFilesystemHeader)
		out = out[:i] + add.String() + out[i:]
		said = append(said, "added to "+strings.TrimSpace(codexFilesystemHeader)+": "+strings.Join(missing, ", "))
	}
	if network {
		switch enabled, present := codexNetworkState(out); {
		case present && !enabled:
			said = append(said, "[permissions.cerne.network] has enabled = false — not changed; set it to true to open the network")
			if len(missing) == 0 {
				return Result{Asset: codexSandboxAsset, Status: StatusSkipped, Note: said[0]}
			}
		case !present:
			if !strings.HasSuffix(out, "\n") {
				out += "\n"
			}
			out += "\n" + codexNetworkTable
		}
	}
	if out == body {
		return Result{Asset: codexSandboxAsset, Status: StatusUnchanged}
	}
	if got, st := codexProfile(out); st != FileOK || slices.ContainsFunc(portable, func(p string) bool { return !slices.Contains(got, p) }) {
		return Result{Asset: codexSandboxAsset, Status: StatusSkipped, Note: "the edit would not leave a valid cerne profile with every folder — add it manually: " + codexSandboxSnippet(portable, network)}
	}
	if dry {
		return Result{Asset: codexSandboxAsset, Status: StatusUpdated}
	}
	if err := writeFileAtomic(path, []byte(out), 0o644); err != nil {
		return Result{Asset: codexSandboxAsset, Status: StatusSkipped, Note: "cannot write: " + err.Error()}
	}
	return Result{Asset: codexSandboxAsset, Status: StatusUpdated, Note: strings.Join(said, "; ")}
}

func codexProfileTables(paths []string, network bool) string {
	sorted := append([]string(nil), paths...)
	sort.Strings(sorted)
	var b strings.Builder
	b.WriteString("[permissions.cerne]\nextends = \":workspace\"\n\n[permissions.cerne.filesystem]\n")
	for _, p := range sorted {
		b.WriteString(strconv.Quote(p) + " = \"write\"\n")
	}
	if network {
		b.WriteString("\n" + codexNetworkTable)
	}
	return b.String()
}

// codexSandboxSnippet is what the user pastes into ~/.codex/config.toml when
// the install cannot (or must not) write it into the project.
func codexSandboxSnippet(paths []string, network bool) string {
	var b strings.Builder
	home, _ := os.UserHomeDir()
	b.WriteString("start Codex with: codex")
	for _, p := range paths {
		if strings.HasPrefix(p, "~/") && home != "" {
			p = filepath.Join(home, p[2:])
		}
		b.WriteString(" --add-dir " + strconv.Quote(p))
	}
	b.WriteString("\nor add to your ~/.codex/config.toml:\ndefault_permissions = \"cerne\"\n\n")
	b.WriteString(codexProfileTables(paths, network))
	return b.String()
}

// CodexSandboxByHand is why `cerne hook install --provider codex` leaves the
// sandbox profile to the person, and what to paste where why says: both empty
// when the install writes it. The install's own rules, run without writing
// (F-0662).
func CodexSandboxByHand(projDir string) (why, paste string) {
	skipped := ""
	for _, r := range installCodexSandbox(projDir, false, true) {
		if r.Status == StatusSkipped {
			skipped = r.Note
			break
		}
	}
	if skipped == "" {
		return "", ""
	}
	// The install's note without the snippet it prints after it.
	skipped, _, _ = strings.Cut(skipped, "start Codex with")
	skipped, _, _ = strings.Cut(skipped, " — add ")
	skipped, _, _ = strings.Cut(skipped, " (toml: ") // a line of the file it would write, not of the person's
	skipped = strings.TrimRight(skipped, " ;:—")

	portable, machine, _, err := sandboxPaths(projDir)
	if err != nil {
		return skipped, ""
	}
	// A folder of this machine goes to the user's file, never the versioned one.
	target, name := filepath.Join(projDir, ".codex", "config.toml"), ".codex/config.toml"
	if len(machine) > 0 {
		target, name = filepath.Join(codexHome(), "config.toml"), "~/.codex/config.toml"
	}
	raw, _ := os.ReadFile(target)
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return skipped + ": " + name + " is not valid TOML — repair the file", ""
	}
	modes, _ := codexFilesystem(string(raw))
	need := slices.Concat(portable, machine)
	var lines []string
	nested := false
	for _, p := range need {
		if modes[p] != "write" {
			lines = append(lines, strconv.Quote(p)+" = \"write\"")
			_, table := modes[p].(map[string]any)
			nested = nested || table
		}
	}
	sections := tomlSections(string(raw))
	profile := tomlTablePlace(doc, sections, "permissions", "cerne")
	filesystem := tomlTablePlace(doc, sections, "permissions", "cerne", "filesystem")
	const use = `; the profile is used with default_permissions = "cerne", above the first table`
	switch {
	case nested: // a folder written as a table takes no line of the same name
	case filesystem == tableHeaded:
		return skipped + ": in " + name + ", put these lines under " + strings.TrimSpace(codexFilesystemHeader) + ", in place of a line of the same folder", strings.Join(lines, "\n")
	case strings.TrimSpace(string(raw)) == "":
		return skipped + ": put this in " + name, "default_permissions = \"cerne\"\n\n" + codexProfileTables(need, false)
	case profile == tableAbsent:
		return skipped + ": add this at the end of " + name + use, codexProfileTables(need, false)
	case filesystem == tableAbsent:
		return skipped + ": add this at the end of " + name + use, codexFilesystemHeader + strings.Join(lines, "\n") + "\n"
	}
	extends := ""
	if profile == tableAbsent {
		extends = `permissions.cerne.extends must be ":workspace" and `
	}
	return skipped + ": in " + name + ", " + extends + "permissions.cerne.filesystem must end up with " + strings.Join(lines, ", ") + "; keep the form the file already uses" + use, ""
}

// CodexEnvByHand is what a .codex/config.toml the install leaves alone needs for
// CERNE_PROVIDER: why says where the pasted lines go, and paste is empty when no
// line can be added without changing what is there (F-0662).
func CodexEnvByHand(projDir string) (why, paste string) {
	const (
		lead   = "the install does not edit an existing .codex/config.toml: "
		policy = "shell_environment_policy"
	)
	raw, err := os.ReadFile(filepath.Join(projDir, ".codex", "config.toml"))
	if err != nil {
		return lead + "it cannot be read", ""
	}
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return lead + "it is not valid TOML — repair the file", ""
	}
	table, _ := doc[policy].(map[string]any)
	set, _ := table["set"].(map[string]any)
	var keys []string
	for _, kv := range [][2]string{{"CERNE_ACTOR", "agent"}, {"CERNE_PROVIDER", "openai"}} {
		if _, has := set[kv[0]]; !has {
			keys = append(keys, kv[0]+" = "+strconv.Quote(kv[1]))
		}
	}
	inline := "set = { " + strings.Join(keys, ", ") + " }"
	sections := tomlSections(string(raw))
	own := tomlTablePlace(doc, sections, policy)
	switch place := tomlTablePlace(doc, sections, policy, "set"); {
	case place == tableHeaded:
		return lead + "add these lines under [shell_environment_policy.set]", strings.Join(keys, "\n")
	case place == tableAbsent && own == tableAbsent:
		return lead + "add this table at the end of the file", "[shell_environment_policy]\n" + inline
	case place == tableAbsent && own == tableHeaded:
		return lead + "add this line under [shell_environment_policy]", inline
	case own == tableHeaded && dottedKey(sections[policy], "set"):
		return lead + "add these lines under [shell_environment_policy]", "set." + strings.Join(keys, "\nset.")
	}
	return lead + "in .codex/config.toml, shell_environment_policy.set must end up with " + strings.Join(keys, " and ") + "; keep the form the file already uses", ""
}

// permissionsKey is permissions assigned as a value or as the start of a dotted
// key, not as a header.
var permissionsKey = regexp.MustCompile(`(?m)^[ \t]*permissions[ \t]*[.=]`)

// installCodexSandbox writes the managed sandbox block into the project's
// .codex/config.toml, preserving the user's lines. Fail-closed: a file that is
// not valid TOML, or would not be after the edit, is left untouched.
func installCodexSandbox(projDir string, network, dry bool) (rs []Result) {
	portable, machine, notes, err := sandboxPaths(projDir)
	defer func() { rs = withPathNotes(rs, codexSandboxAsset, notes) }()
	if err != nil {
		return []Result{{Asset: codexSandboxAsset, Status: StatusSkipped, Note: "cannot resolve cerne's folders (" + err.Error() + ") — run from a project with a .cernerc"}}
	}
	if len(machine) > 0 {
		// Any machine-specific folder: write nothing to the versioned file and
		// print ONE snippet with every folder (two layers defining the same
		// profile is unverified).
		return []Result{{Asset: codexSandboxAsset, Status: StatusSkipped,
			Note: "some of cerne's folders are specific to this machine, so nothing is written to the project file; " + codexSandboxSnippet(append(append([]string(nil), portable...), machine...), network)}}
	}
	var results []Result
	if len(portable) == 0 {
		return results
	}

	path := filepath.Join(projDir, ".codex", "config.toml")
	raw, rErr := os.ReadFile(path)
	exists := rErr == nil
	if exists {
		if strings.Contains(string(raw), codexSandboxMarker) {
			return []Result{updateCodexBlock(path, string(raw), portable, network, dry)}
		}
		var top map[string]any
		if _, dErr := toml.Decode(string(raw), &top); dErr != nil {
			return append([]Result{{Asset: codexSandboxAsset, Status: StatusSkipped, Note: "existing file is not valid TOML — add the sandbox profile manually: " + codexSandboxSnippet(portable, network)}}, results...)
		}
		if _, has := top["default_permissions"]; has {
			return append([]Result{{Asset: codexSandboxAsset, Status: StatusSkipped, Note: "default_permissions is already set — not overwritten; " + codexSandboxSnippet(portable, network)}}, results...)
		}
		// The decoder below accepts a table over these forms; Codex does not.
		if permissionsKey.Match(raw) && tomlTablePlace(top, tomlSections(string(raw)), "permissions", "cerne") == tableClosed {
			return append([]Result{{Asset: codexSandboxAsset, Status: StatusSkipped, Note: "permissions is written as an inline table or with dotted keys, which takes no profile table — add it manually: " + codexSandboxSnippet(portable, network)}}, results...)
		}
	}

	body := string(raw)
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	// default_permissions must come before any table header: a top-level key
	// after [table] would fall inside that table.
	out := codexSandboxMarker + "\ndefault_permissions = \"cerne\"\n\n" + body
	if body != "" {
		out += "\n"
	}
	out += codexProfileTables(portable, network)
	var check map[string]any
	if _, dErr := toml.Decode(out, &check); dErr != nil {
		return append([]Result{{Asset: codexSandboxAsset, Status: StatusSkipped, Note: "adding the profile would make the file invalid (" + dErr.Error() + ") — add it manually: " + codexSandboxSnippet(portable, network)}}, results...)
	}
	if dry {
		return results
	}
	if mErr := os.MkdirAll(filepath.Dir(path), 0o755); mErr != nil {
		return append([]Result{{Asset: codexSandboxAsset, Status: StatusSkipped, Note: "cannot create directory: " + mErr.Error()}}, results...)
	}
	if wErr := writeFileAtomic(path, []byte(out), 0o644); wErr != nil {
		return append([]Result{{Asset: codexSandboxAsset, Status: StatusSkipped, Note: "cannot write: " + wErr.Error()}}, results...)
	}
	st := StatusUpdated
	if !exists {
		st = StatusCreated
	}
	return append([]Result{{Asset: codexSandboxAsset, Status: st, Note: "added to " + strings.TrimSpace(codexFilesystemHeader) + ": " + strings.Join(portable, ", ")}}, results...)
}
