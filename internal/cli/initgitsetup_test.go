package cli

import (
	"strings"
	"testing"
)

// F-0644 crit. 8: outside git the closing names no file init did not write and
// says what the pull installs after git init; inside git it is unchanged.
func TestInitClosingOutsideGit(t *testing.T) {
	gitignoreEnv(t)
	out, err := execInit(t, "--name", "nogit", "--dir", t.TempDir())
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	want := "This folder is not a git repository yet: after 'git init', run 'cerne pull' to ignore .docs/, write .gitattributes and register the docs.lock merge driver, then commit .cernerc, docs.lock, .gitattributes and .gitignore."
	if !strings.Contains(out, want) {
		t.Fatalf("missing the not-a-repository line:\n%s", out)
	}
	if strings.Contains(out, "to your project repository") {
		t.Fatalf("still tells to commit files init did not write:\n%s", out)
	}
	in, err := execInit(t, "--name", "ingit", "--dir", gitRepoDir(t))
	if err != nil || strings.Contains(in, "not a git repository yet") || !strings.Contains(in, "Commit .cernerc, docs.lock, .gitattributes and .gitignore to your project repository.") {
		t.Fatalf("inside git changed: %v\n%s", err, in)
	}
}

// F-0644 crit. 9: the refusal names 'cerne pull' for a repository that lacks
// the integration, and only then.
func TestInitRefusalNamesPullWhenIntegrationIsIncomplete(t *testing.T) {
	gitignoreEnv(t)
	projDir := lateGitProject(t)
	_, err := execInit(t, "--name", "demo", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "run 'cerne pull'") {
		t.Fatalf("incomplete: err = %v", err)
	}
	pullSplit(t, projDir)
	_, err = execInit(t, "--name", "demo", "--dir", projDir)
	if err == nil || strings.Contains(err.Error(), "cerne pull") {
		t.Fatalf("complete: err = %v", err)
	}
	// outside git: nothing to install
	plain, _, _ := setupProject(t)
	if _, err = execInit(t, "--name", "demo", "--dir", plain); err == nil || strings.Contains(err.Error(), "cerne pull") {
		t.Fatalf("outside git: err = %v", err)
	}
}
