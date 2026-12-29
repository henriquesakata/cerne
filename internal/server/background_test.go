package server

import (
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0781 crit. 4: the compile cerne ui starts is nobody's waited-for command.
func TestWikiCompileCmdIsMarkedBackground(t *testing.T) {
	if c := wikiCompileCmd("/x/cerne", "/p"); !slices.Contains(c.Env, project.BackgroundEnv+"=1") {
		t.Fatalf("env = %v, want the background mark", c.Env)
	}
}
