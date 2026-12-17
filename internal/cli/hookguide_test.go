package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
)

// freshWorktree makes the project look like a new git worktree for agent p:
// its hooks are there, every gitignored skill folder is not.
func freshWorktree(t *testing.T, p hooks.Provider) string {
	t.Helper()
	projDir, _, _ := setupProject(t)
	if _, err := hooks.Install(projDir, p); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{".claude/skills", ".github/skills", ".cursor/skills", ".agents/skills", ".gemini/skills"} {
		if err := os.RemoveAll(filepath.Join(projDir, filepath.FromSlash(d))); err != nil {
			t.Fatal(err)
		}
	}
	return projDir
}

func sessionPayloadFor(t *testing.T, p hooks.Provider, projDir string) string {
	t.Helper()
	if p == hooks.ProviderCopilot {
		return `{"sessionId":"sess-guide","cwd":` + jsonString(projDir) + `,"source":"new"}`
	}
	return sessionStartJSON(t, "sess-guide", projDir)
}

func guideAt(projDir string, p hooks.Provider) string {
	return filepath.Join(projDir, filepath.FromSlash(skills.GuidePath(projDir, p)))
}

func installedLine(rel string) string { return "is now installed at " + rel }
func readGuideLine(rel string) string { return "Read " + rel + " before you create or change any card" }

// F-0630 crit. 8
func TestSessionContextInstallsMissingGuide(t *testing.T) {
	for _, p := range []hooks.Provider{hooks.ProviderCopilot, hooks.ProviderClaude, hooks.ProviderCursor, hooks.ProviderCodex, hooks.ProviderGemini, hooks.ProviderDroid} {
		for _, sync := range []bool{true, false} {
			t.Run(string(p)+"/sync_skills="+map[bool]string{true: "on", false: "off"}[sync], func(t *testing.T) {
				projDir := freshWorktree(t, p)
				setSyncSkills(t, projDir, sync)
				rel := skills.GuidePath(projDir, p)
				payload := sessionPayloadFor(t, p, projDir)

				out := runHook(t, payload, "hook", "session-context", "--format", string(p))
				if _, err := os.Stat(guideAt(projDir, p)); err != nil {
					t.Fatalf("guide not installed at %s: %v", rel, err)
				}
				for _, want := range []string{installedLine(rel), readGuideLine(rel)} {
					if !strings.Contains(out, want) {
						t.Fatalf("context missing %q:\n%s", want, out)
					}
				}
				before, _ := os.Stat(guideAt(projDir, p))

				out = runHook(t, payload, "hook", "session-context", "--format", string(p))
				if strings.Contains(out, installedLine(rel)) || strings.Contains(out, "authoring guide is missing") {
					t.Errorf("second call still talks about the guide:\n%s", out)
				}
				after, _ := os.Stat(guideAt(projDir, p))
				if !after.ModTime().Equal(before.ModTime()) {
					t.Error("second call rewrote the guide")
				}
			})
		}
	}
}

// F-0630 crit. 8: hooks.auto_refresh = false switches off renewing present
// files, not putting back a missing guide.
func TestSessionContextInstallsMissingGuideWithoutAutoRefresh(t *testing.T) {
	projDir := freshWorktree(t, hooks.ProviderCopilot)
	if err := project.SetSettingValue(projDir, "hooks.auto_refresh", project.ScopeProject, false); err != nil {
		t.Fatal(err)
	}
	rel := skills.GuidePath(projDir, hooks.ProviderCopilot)
	out := runHook(t, sessionPayloadFor(t, hooks.ProviderCopilot, projDir), "hook", "session-context", "--format", "copilot")
	if !strings.Contains(out, installedLine(rel)) {
		t.Fatalf("guide not announced:\n%s", out)
	}
}

// F-0630 crit. 8: a folder that cannot be written is a warning, never a failure.
func TestSessionContextGuideFailureExitsZero(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permission bits do not bind here")
	}
	projDir := freshWorktree(t, hooks.ProviderClaude)
	if err := os.Chmod(filepath.Join(projDir, ".claude"), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(projDir, ".claude"), 0o755) })
	rel := skills.GuidePath(projDir, hooks.ProviderClaude)
	out := runHook(t, sessionStartJSON(t, "sess-guide", projDir), "hook", "session-context")
	for _, want := range []string{"authoring guide is missing at " + rel + " and could not be installed", "cerne skill install"} {
		if !strings.Contains(out, want) {
			t.Fatalf("context missing %q:\n%s", want, out)
		}
	}
}

// F-0630 crit. 8
func TestHookChannelInstallsMissingGuide(t *testing.T) {
	projDir := freshWorktree(t, hooks.ProviderClaude)
	rel := skills.GuidePath(projDir, hooks.ProviderClaude)
	out, err := execCerneStdin(t, sessionStartJSON(t, "sess-guide", projDir), "hook", "channel", "--point", "session-start")
	if err != nil {
		t.Fatalf("hook channel: %v\n%s", err, out)
	}
	if _, err := os.Stat(guideAt(projDir, hooks.ProviderClaude)); err != nil {
		t.Fatalf("guide not installed: %v", err)
	}
	for _, want := range []string{installedLine(rel), readGuideLine(rel)} {
		if !strings.Contains(out, want) {
			t.Fatalf("channel output missing %q:\n%s", want, out)
		}
	}
	out, _ = execCerneStdin(t, sessionStartJSON(t, "sess-guide", projDir), "hook", "channel", "--point", "session-start")
	if strings.Contains(out, installedLine(rel)) {
		t.Errorf("second call announces the guide again:\n%s", out)
	}
}

// F-0630 crit. 8: two sessions that start together install once, and both
// are told.
func TestEnsureGuideInstallsOnce(t *testing.T) {
	projDir := freshWorktree(t, hooks.ProviderClaude)
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	calls := 0
	old := installGuide
	t.Cleanup(func() { installGuide = old })
	installGuide = func(dir string, p hooks.Provider) (string, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		time.Sleep(200 * time.Millisecond)
		return old(dir, p)
	}
	lines := make([]string, 2)
	var wg sync.WaitGroup
	for i := range lines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lines[i] = ensureGuide(cfg, projDir, "claude")
		}()
	}
	wg.Wait()
	rel := skills.GuidePath(projDir, hooks.ProviderClaude)
	if calls != 1 {
		t.Errorf("install ran %d times, want 1", calls)
	}
	for i, l := range lines {
		if !strings.Contains(l, installedLine(rel)) {
			t.Errorf("session %d got %q", i, l)
		}
	}
}

// F-0630 crit. 9: under a plugin that delivers the guide, no project copy and
// no talk of a missing guide.
func TestSessionGuideUnderPlugin(t *testing.T) {
	tests := []struct {
		name, env string
		p         hooks.Provider
		channel   bool
	}{
		{"claude plugin, session-context", "1", hooks.ProviderClaude, false},
		{"claude plugin, channel", "1", hooks.ProviderClaude, true},
		{"copilot plugin, session-context", "copilot", hooks.ProviderCopilot, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			projDir := freshWorktree(t, tt.p)
			if tt.p == hooks.ProviderCopilot { // the plugin case: the project has no hooks file of its own
				if err := os.RemoveAll(filepath.Join(projDir, ".github", "hooks")); err != nil {
					t.Fatal(err)
				}
			}
			// The automatic refresh renews the Claude Code files of every
			// connected agent; off, only the guide line is under test.
			if err := project.SetSettingValue(projDir, "hooks.auto_refresh", project.ScopeProject, false); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CERNE_PLUGIN", tt.env)
			var out string
			if tt.channel {
				out, _ = execCerneStdin(t, sessionStartJSON(t, "sess-guide", projDir), "hook", "channel", "--point", "session-start")
			} else {
				out = runHook(t, sessionPayloadFor(t, tt.p, projDir), "hook", "session-context", "--format", string(tt.p))
			}
			for _, d := range []string{".claude/skills", ".github/skills", ".agents/skills"} {
				if _, err := os.Stat(filepath.Join(projDir, filepath.FromSlash(d))); err == nil {
					t.Errorf("%s was created under the plugin", d)
				}
			}
			if strings.Contains(out, "authoring guide") && strings.Contains(out, "missing") {
				t.Errorf("the plugin run talks about a missing guide:\n%s", out)
			}
		})
	}
}

// F-0630 crit. 8: a clone that is not the project's own (F-0434) gets no
// guide written, from either session-start hook.
func TestSessionGuideSkipsForeignClone(t *testing.T) {
	_, _, projB := foreignPair(t)
	for _, d := range []string{".claude/skills", ".github/skills"} {
		_ = os.RemoveAll(filepath.Join(projB, filepath.FromSlash(d)))
	}
	// The renewals own other paths into .claude/skills; only the guide line is under test.
	setSyncSkills(t, projB, false)
	if err := project.SetSettingValue(projB, "hooks.auto_refresh", project.ScopeProject, false); err != nil {
		t.Fatal(err)
	}
	runHook(t, sessionStartJSON(t, "sess-guide", projB), "hook", "session-context")
	if _, err := os.Stat(filepath.Join(projB, ".claude", "skills")); err == nil {
		t.Fatal("session-context wrote the guide in a foreign clone")
	}
	_, _ = execCerneStdin(t, sessionStartJSON(t, "sess-guide", projB), "hook", "channel", "--point", "session-start")
	if _, err := os.Stat(filepath.Join(projB, ".claude", "skills")); err == nil {
		t.Fatal("the guide was written in a foreign clone's project")
	}
}
