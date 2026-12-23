package skills

import (
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

// ManagedDirs is the skill folders under projDir that cerne installs and
// rewrites itself, as slash paths: the ones it ships, by name, and the learned
// ones that carry its mark. A project's own skill is not listed, whatever its
// prefix (F-0725).
func ManagedDirs(projDir string) []string {
	var shipped []string
	for _, s := range append(All(), Optional()...) {
		shipped = append(shipped, s.Name)
	}
	dirs, _ := fs.Glob(os.DirFS(projDir), ".*/skills/*") // the pattern is well formed
	return slices.DeleteFunc(dirs, func(dir string) bool {
		name := path.Base(dir)
		if slices.Contains(shipped, name) {
			return false
		}
		raw, err := fs.ReadFile(os.DirFS(projDir), dir+"/SKILL.md")
		return !strings.HasPrefix(name, learnedPrefix) || err != nil || !strings.Contains(string(raw), managedMarker)
	})
}
