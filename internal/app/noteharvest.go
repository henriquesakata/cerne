package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/project"
)

// ErrNoMemoryDir: the project has no agent memory folder to harvest (F-0576).
var ErrNoMemoryDir = errors.New("no agent memory folder found")

// HarvestMemoryDir is the Claude Code memory folder of the project at projDir:
// <root>/projects/<main checkout path with / and . as ->/memory under the
// first Claude root that has it. from, when set, replaces the search.
func HarvestMemoryDir(projDir, from string) (string, error) {
	if from != "" {
		if st, err := os.Stat(from); err != nil || !st.IsDir() {
			return "", fmt.Errorf("%w: %s", ErrNoMemoryDir, from)
		}
		return from, nil
	}
	slug := strings.NewReplacer("/", "-", ".", "-").Replace(project.MainCheckout(projDir))
	for _, root := range cost.ClaudeRoots() {
		dir := filepath.Join(root, "projects", slug, "memory")
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir, nil
		}
	}
	return "", fmt.Errorf("%w for %s (use --from <folder>)", ErrNoMemoryDir, projDir)
}
