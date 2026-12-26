package skills

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

const (
	oldClaude = ".claude/skills/cerne-self-learning"
	oldCursor = ".cursor/skills/cerne-self-learning"
	oldGithub = ".github/skills/cerne-self-learning"
)

// published is a SKILL.md cerne shipped as cerne-self-learning.
func published(t *testing.T) string {
	t.Helper()
	return read(t, "testdata/skill-before-f0758.md")
}

func oldResult(rs []Result, path string) (Result, bool) {
	for _, r := range rs {
		if r.Path == path {
			return r, true
		}
	}
	return Result{}, false
}

// F-0758 crit. 5
func TestRetiredFolderRemoved(t *testing.T) {
	for _, tt := range []struct {
		name  string
		path  string
		agent hooks.Provider
		git   bool
	}{
		{"claude outside git", oldClaude, hooks.ProviderClaude, false},
		{"cursor outside git", oldCursor, hooks.ProviderCursor, false},
		{"copilot outside git", oldGithub, hooks.ProviderCopilot, false},
		{"claude untracked in git", oldClaude, hooks.ProviderClaude, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.git {
				dir = gitRepo(t)
			}
			writeAt(t, dir, tt.path+"/SKILL.md", published(t))
			rs, err := InstallAgents(dir, tt.agent)
			if err != nil {
				t.Fatal(err)
			}
			if exists(dir, tt.path) {
				t.Errorf("%s was not removed", tt.path)
			}
			r, ok := oldResult(rs, tt.path)
			if !ok || r.Status != StatusRemoved || !strings.Contains(r.Note, "merged into cerne-authoring") {
				t.Errorf("result = %+v, %v", r, ok)
			}
		})
	}
}

// F-0758 crit. 5: Copilot reads .claude/skills, so that guide is the one that
// frees the .github copy, and only Copilot's folder is touched.
func TestRetiredCopilotReadingClaudeSkills(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, dir, ".claude/settings.json", wiredSettings)
	writeAt(t, dir, oldClaude+"/SKILL.md", published(t))
	writeAt(t, dir, oldGithub+"/SKILL.md", published(t))
	if _, err := InstallAgents(dir, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	if exists(dir, oldGithub) {
		t.Error("the .github copy stayed")
	}
	if !exists(dir, oldClaude+"/SKILL.md") {
		t.Error("a Copilot renewal removed Claude Code's folder")
	}
}

// F-0758 crit. 5: a renewal touches only the folders of the agents it got.
func TestRetiredOnlyTheAgentsAsked(t *testing.T) {
	plant := func(t *testing.T) string {
		dir := t.TempDir()
		for _, p := range []string{oldClaude, oldCursor, oldGithub} {
			writeAt(t, dir, p+"/SKILL.md", published(t))
		}
		return dir
	}
	left := func(dir string) (out []string) {
		for _, p := range []string{oldClaude, oldCursor, oldGithub} {
			if exists(dir, p) {
				out = append(out, p)
			}
		}
		return out
	}
	t.Run("cursor only", func(t *testing.T) {
		dir := plant(t)
		if _, err := InstallAgents(dir, hooks.ProviderCursor); err != nil {
			t.Fatal(err)
		}
		if got := left(dir); !slices.Equal(got, []string{oldClaude, oldGithub}) {
			t.Errorf("left %v", got)
		}
	})
	t.Run("codex touches none", func(t *testing.T) {
		dir := plant(t)
		if _, err := InstallProviders(dir, hooks.ProviderCodex); err != nil {
			t.Fatal(err)
		}
		if got := left(dir); len(got) != 3 {
			t.Errorf("left %v", got)
		}
	})
	t.Run("every agent", func(t *testing.T) {
		dir := plant(t)
		if _, err := Install(dir, hooks.ProviderCursor, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		if got := left(dir); len(got) != 0 {
			t.Errorf("left %v", got)
		}
	})
}

// F-0758 crit. 6: each reason keeps the folder and names the manual command.
func TestRetiredFolderKept(t *testing.T) {
	symlink := func(t *testing.T, target, link string) {
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Skip("symlinks unavailable")
		}
	}
	at := func(dir, rel string) string { return filepath.Join(dir, filepath.FromSlash(rel)) }
	for _, tt := range []struct {
		name, reason, command string
		git                   bool
		setup                 func(t *testing.T, dir string)
	}{
		{"edited", "not a version cerne published", "rm -r ", false, func(t *testing.T, dir string) {
			writeAt(t, dir, oldClaude+"/SKILL.md", published(t)+"mine\n")
		}},
		{"extra file", "holds more than SKILL.md", "rm -r ", false, func(t *testing.T, dir string) {
			writeAt(t, dir, oldClaude+"/SKILL.md", published(t))
			writeAt(t, dir, oldClaude+"/notes.txt", "mine")
		}},
		{"empty folder", "holds more than SKILL.md", "rm -r ", false, func(t *testing.T, dir string) {
			if err := os.MkdirAll(at(dir, oldClaude), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{"a file, not a folder", "not a folder", "rm -r ", false, func(t *testing.T, dir string) {
			writeAt(t, dir, oldClaude, "mine")
		}},
		{"directory as SKILL.md", "not a regular file", "rm -r ", false, func(t *testing.T, dir string) {
			writeAt(t, dir, oldClaude+"/SKILL.md/x", "mine")
		}},
		{"unreadable", "cannot read", "rm -r ", false, func(t *testing.T, dir string) {
			if runtime.GOOS == "windows" || os.Getuid() == 0 {
				t.Skip("permissions not enforced")
			}
			writeAt(t, dir, oldClaude+"/SKILL.md", published(t))
			if err := os.Chmod(at(dir, oldClaude+"/SKILL.md"), 0); err != nil {
				t.Fatal(err)
			}
		}},
		{"tracked", "tracked by git", "git rm -r ", true, func(t *testing.T, dir string) {
			writeAt(t, dir, oldClaude+"/SKILL.md", published(t))
			gitCommitAll(t, dir, oldClaude)
		}},
		{"git cannot answer", "cannot tell whether git tracks", "rm -r ", false, func(t *testing.T, dir string) {
			writeAt(t, dir, oldClaude+"/SKILL.md", published(t))
			writeAt(t, dir, ".git", "not a git dir")
		}},
		{"repository without HEAD", "cannot tell whether git tracks", "rm -r ", true, func(t *testing.T, dir string) {
			writeAt(t, dir, oldClaude+"/SKILL.md", published(t))
			gitCommitAll(t, dir, oldClaude)
			if err := os.Remove(at(dir, ".git/HEAD")); err != nil {
				t.Fatal(err)
			}
		}},
		{"worktree of a moved repository", "cannot tell whether git tracks", "rm -r ", false, func(t *testing.T, dir string) {
			writeAt(t, dir, oldClaude+"/SKILL.md", published(t))
			writeAt(t, dir, ".git", "gitdir: "+at(dir, "gone/.git/worktrees/x")+"\n")
		}},
		{"nested repository", "another git repository", "rm -r ", false, func(t *testing.T, dir string) {
			writeAt(t, dir, oldClaude+"/SKILL.md", published(t))
			writeAt(t, dir, ".claude/.git/HEAD", "ref: refs/heads/main\n")
		}},
		{"read-only folder", "read-only", "chmod u+w "+oldClaude+" && rm -r ", false, func(t *testing.T, dir string) {
			if runtime.GOOS == "windows" {
				t.Skip("no folder permissions")
			}
			writeAt(t, dir, oldClaude+"/SKILL.md", published(t))
			if err := os.Chmod(at(dir, oldClaude), 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(at(dir, oldClaude), 0o755) })
		}},
		{"SKILL.md is a symlink", "symlink", "rm -r ", false, func(t *testing.T, dir string) {
			writeAt(t, dir, "elsewhere.md", published(t))
			symlink(t, at(dir, "elsewhere.md"), at(dir, oldClaude+"/SKILL.md"))
		}},
		{"folder is a symlink", "symlink", "rm -r ", false, func(t *testing.T, dir string) {
			writeAt(t, dir, "elsewhere/SKILL.md", published(t))
			symlink(t, at(dir, "elsewhere"), at(dir, oldClaude))
		}},
		{"skills folder is a symlink", "symlink", "rm -r ", false, func(t *testing.T, dir string) {
			writeAt(t, dir, "elsewhere/cerne-self-learning/SKILL.md", published(t))
			symlink(t, at(dir, "elsewhere"), at(dir, ".claude/skills"))
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.git {
				dir = gitRepo(t)
			}
			tt.setup(t, dir)
			// The guide is current, so only the case under test keeps the folder.
			writeGuide(t, dir, ".claude/skills")
			fs := Retired(dir)
			if len(fs) != 1 || fs[0].Path != oldClaude || !strings.Contains(fs[0].Reason, tt.reason) ||
				fs[0].Command != tt.command+oldClaude {
				t.Fatalf("Retired = %+v", fs)
			}
			rs, err := Install(dir)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(at(dir, oldClaude)); err != nil {
				t.Fatalf("the folder is gone: %v", err)
			}
			r, ok := oldResult(rs, oldClaude)
			if !ok || r.Status != StatusKept || !strings.Contains(r.Note, tt.reason) || !strings.Contains(r.Note, tt.command+oldClaude) {
				t.Errorf("result = %+v, %v", r, ok)
			}
		})
	}
}

func writeGuide(t *testing.T, dir, root string) {
	t.Helper()
	s := authoringSkill()
	if _, err := writeSkillFiles(filepath.Join(dir, filepath.FromSlash(root), filepath.FromSlash(s.RelPath)), s); err != nil {
		t.Skipf("cannot write the guide here: %v", err)
	}
}

// F-0758 crit. 6: the git lookup works from a relative or symlinked project
// path in a subfolder of the repository.
func TestRetiredTrackedFromARelativeOrLinkedPath(t *testing.T) {
	repo := gitRepo(t)
	writeAt(t, repo, "sub/"+oldClaude+"/SKILL.md", published(t))
	gitCommitAll(t, repo, "sub")
	writeGuide(t, filepath.Join(repo, "sub"), ".claude/skills")
	check := func(t *testing.T, dir string) {
		t.Helper()
		fs := Retired(dir)
		if len(fs) != 1 || !strings.Contains(fs[0].Reason, "tracked by git") {
			t.Errorf("Retired(%s) = %+v", dir, fs)
		}
	}
	t.Run("relative", func(t *testing.T) {
		t.Chdir(filepath.Join(repo, "sub"))
		check(t, ".")
	})
	t.Run("linked", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(filepath.Join(repo, "sub"), link); err != nil {
			t.Skip("symlinks unavailable")
		}
		check(t, link)
	})
}

// F-0758 crit. 6: without the current guide, references included, the old
// folder holds the rules and stays.
func TestRetiredKeptWithoutTheCurrentGuide(t *testing.T) {
	ref := ".claude/skills/cerne-authoring/reference/capturing-knowledge.md"
	for name, damage := range map[string]func(t *testing.T, dir string){
		"no guide": func(t *testing.T, dir string) {
			os.RemoveAll(filepath.Join(dir, ".claude/skills/cerne-authoring"))
		},
		"old SKILL.md":  func(t *testing.T, dir string) { writeAt(t, dir, ".claude/skills/cerne-authoring/SKILL.md", "old") },
		"old reference": func(t *testing.T, dir string) { writeAt(t, dir, ref, "old") },
		"unreadable reference": func(t *testing.T, dir string) {
			if runtime.GOOS == "windows" || os.Getuid() == 0 {
				t.Skip("permissions not enforced")
			}
			if err := os.Chmod(filepath.Join(dir, ref), 0); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeAt(t, dir, oldClaude+"/SKILL.md", published(t))
			writeGuide(t, dir, ".claude/skills")
			damage(t, dir)
			fs := Retired(dir)
			if len(fs) != 1 || !strings.Contains(fs[0].Reason, "cerne-authoring") {
				t.Errorf("Retired = %+v", fs)
			}
		})
	}
}

// F-0758 crit. 6: a guide the renewal had to skip keeps the old folder, and
// the install does not fail.
func TestRetiredKeptWhenTheGuideIsSkipped(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, dir, oldCursor+"/SKILL.md", published(t))
	empty := t.TempDir()
	if err := os.Symlink(empty, filepath.Join(dir, ".cursor/skills/cerne-authoring")); err != nil {
		t.Skip("symlinks unavailable")
	}
	rs, err := InstallAgents(dir, hooks.ProviderCursor)
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := oldResult(rs, oldCursor); !ok || r.Status != StatusKept || !exists(dir, oldCursor+"/SKILL.md") {
		t.Errorf("result = %+v, %v", r, ok)
	}
}

// F-0758 crit. 6: a kept folder never reads as an agent without the guide.
func TestKeptIsNotSkipped(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, dir, oldCursor+"/SKILL.md", "mine")
	agents := []hooks.Provider{hooks.ProviderCursor}
	rs, err := InstallAgents(dir, agents...)
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := oldResult(rs, oldCursor); !ok || r.Status != StatusKept {
		t.Fatalf("result = %+v, %v", r, ok)
	}
	if connected, _ := AgentSummary(rs, agents); !slices.Contains(connected, "cursor") {
		t.Errorf("connected = %v", connected)
	}
	if lines := strings.Join(AgentLines(dir, rs, agents), "\n"); !strings.Contains(lines, "cursor: guide delivered") {
		t.Errorf("lines:\n%s", lines)
	}
}

// F-0758 crit. 6: what changed between the reading and the removal survives.
func TestRetiredRechecksBeforeDeleting(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, dir, oldClaude+"/SKILL.md", published(t))
	writeGuide(t, dir, ".claude/skills")
	fs := Retired(dir)
	if len(fs) != 1 || fs[0].Reason != "" {
		t.Fatalf("Retired = %+v", fs)
	}
	writeAt(t, dir, oldClaude+"/SKILL.md", "edited meanwhile")
	if r := removeRetiredFolder(dir, fs[0]); r.Status != StatusKept {
		t.Errorf("result = %+v", r)
	}
	if got := read(t, filepath.Join(dir, oldClaude, "SKILL.md")); got != "edited meanwhile" {
		t.Errorf("content = %q", got)
	}
}

// F-0758 crit. 6: a file that appears during the removal is not swept away.
func TestDeleteSkillOnlyLeavesOtherFiles(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, dir, "old/SKILL.md", "x")
	writeAt(t, dir, "old/late.txt", "mine")
	if err := deleteSkillOnly(filepath.Join(dir, "old")); err == nil {
		t.Error("want the non-empty folder reported")
	}
	if !exists(dir, "old/late.txt") {
		t.Error("the late file was removed")
	}
}
