package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// TestSettingsGitCommitAsRefusesAgent: an agent's set or unset of
// git.commit_as is ErrHumanGate and leaves .cernerc byte for byte, while
// git.backend_branch stays open to it; a human's write lands under [git].
// F-0557 crit. 10, 11
func TestSettingsGitCommitAsRefusesAgent(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	rc := filepath.Join(projDir, ".cernerc")
	before, _ := os.ReadFile(rc)
	t.Setenv("CERNE_ACTOR", "agent")
	for _, args := range [][]string{
		{"settings", "set", "git.commit_as", "user", "--scope", "project", "--dir", projDir},
		{"settings", "unset", "git.commit_as", "--scope", "project", "--dir", projDir},
	} {
		out, err := execCerne(t, args...)
		if !errors.Is(err, app.ErrHumanGate) {
			t.Errorf("%v: err = %v (%s), want ErrHumanGate", args[1], err, out)
		}
		if after, _ := os.ReadFile(rc); string(after) != string(before) {
			t.Errorf("%v changed .cernerc:\n%s", args[1], after)
		}
	}
	if out, err := execCerne(t, "settings", "set", "git.backend_branch", "feature/cerne", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("agent on git.backend_branch: %v\n%s", err, out)
	}
	t.Setenv("CERNE_ACTOR", "")
	if out, err := execCerne(t, "settings", "set", "git.commit_as", "user", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("human set: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(rc)
	if s := string(got); !strings.Contains(s, "[git]") || !strings.Contains(s, `commit_as = "user"`) || !strings.Contains(s, `backend_branch = "feature/cerne"`) {
		t.Errorf(".cernerc:\n%s", s)
	}
	out, err := execCerne(t, "settings", "list", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"git.backend_branch", "git.commit_as"} {
		if !strings.Contains(out, id) {
			t.Errorf("settings list lacks %s:\n%s", id, out)
		}
	}
}
