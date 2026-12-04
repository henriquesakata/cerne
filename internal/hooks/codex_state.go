package hooks

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/BurntSushi/toml"
)

// CodexSandboxState checks the folders cerne needs (sandboxPaths, portable and
// machine-specific) against what the cerne profile of Codex's sandbox opens
// for writing: the union of the project's .codex/config.toml and the user's
// $CODEX_HOME/config.toml (~/.codex by default). With a machine-specific
// folder the install writes nothing to the project and prints the profile for
// the user file, so the user file counts too (F-0563, the rule of
// CursorSandboxState). default_permissions is not checked: the profile may be
// turned on in either layer, or by codex --add-dir, which cerne cannot see.
//   - FileOK: nothing is needed (no .cernerc) or the union holds every folder;
//   - FileDivergent: the project file is not TOML, or the union lacks a needed
//     folder;
//   - FileMissing: a folder is needed and neither file has the cerne profile.
//
// An unreadable file fails open (FileOK), as CursorSandboxState does.
func CodexSandboxState(projDir string) string {
	portable, machine, _, err := sandboxPaths(projDir)
	need := slices.Concat(portable, machine)
	if err != nil || len(need) == 0 {
		return FileOK
	}
	inProject, pState := codexProfileFolders(filepath.Join(projDir, ".codex", "config.toml"))
	if pState == "" {
		return FileOK
	}
	if pState == FileDivergent {
		return FileDivergent
	}
	inUser, uState := codexProfileFolders(filepath.Join(codexHome(), "config.toml"))
	if uState == "" {
		return FileOK
	}
	have := slices.Concat(inProject, inUser)
	switch {
	case !slices.ContainsFunc(need, func(f string) bool { return !slices.Contains(have, f) }):
		return FileOK
	case pState == FileMissing && uState == FileMissing:
		return FileMissing
	}
	return FileDivergent
}

// SandboxNeeded reports whether cerne needs any folder opened in an agent
// sandbox for this project (sandboxPaths finds one).
func SandboxNeeded(projDir string) bool {
	portable, machine, _, err := sandboxPaths(projDir)
	return err == nil && len(portable)+len(machine) > 0
}

// codexHome is where Codex reads the user's config.toml: $CODEX_HOME, else
// ~/.codex.
func codexHome() string {
	if h := os.Getenv("CODEX_HOME"); h != "" {
		return h
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex")
}

// codexProfileFolders reads the folders the cerne profile of one config.toml
// opens for writing: FileMissing when the file or the profile is absent,
// FileDivergent when it is not TOML, "" when unreadable (the caller fails
// open), FileOK otherwise.
func codexProfileFolders(path string) ([]string, string) {
	raw, err := os.ReadFile(path)
	switch {
	case os.IsNotExist(err):
		return nil, FileMissing
	case err != nil:
		return nil, ""
	}
	return codexProfile(string(raw))
}

// codexProfile is codexProfileFolders on the file's content.
func codexProfile(raw string) ([]string, string) {
	fs, st := codexFilesystem(raw)
	var folders []string
	for f, mode := range fs {
		if mode == "write" {
			folders = append(folders, f)
		}
	}
	return folders, st
}

// codexFilesystem returns the cerne profile's filesystem table, folder to
// mode: FileMissing when the profile is absent, FileDivergent when raw is not
// TOML, FileOK otherwise.
func codexFilesystem(raw string) (map[string]any, string) {
	var c struct {
		Permissions map[string]struct {
			Filesystem map[string]any `toml:"filesystem"`
		} `toml:"permissions"`
	}
	if _, err := toml.Decode(raw, &c); err != nil {
		return nil, FileDivergent
	}
	p, ok := c.Permissions["cerne"]
	if !ok {
		return nil, FileMissing
	}
	return p.Filesystem, FileOK
}
