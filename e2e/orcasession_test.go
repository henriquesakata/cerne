package e2e_test

// F-0813: in an Orca session a person answers in the chat although Claude Code
// reports CLAUDE_CODE_SESSION_ATTENDED=0. cerne reads the process tree, so the
// cases here run real processes: bash symlinks named after the programs of the
// chain, ending in cerne and in the installed SessionStart script.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
)

const (
	orcaStop = "leave no cerne feature wait running (its process would not end)"
	orcaWait = "running in the background with the longest Bash `timeout`"
)

// quoteSh quotes s as one word of a shell command.
func quoteSh(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// under runs script in a process named name, a child of the shell running the
// returned command; the trailing ":" keeps bash from exec'ing the last command.
func under(bin, name, script string) string {
	return quoteSh(filepath.Join(bin, name)) + " -c " + quoteSh(script+"\n:") + "\n:"
}

func TestOrcaSessionIsAttended(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no ps: always unattended on Windows")
	}
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	origin := filepath.Join(t.TempDir(), "origin.git")
	if err := gitback.InitBare(origin); err != nil {
		t.Fatal(err)
	}
	proj := t.TempDir()
	mustCerne(t, "init", "--name", "Demo", "--backend", origin, "--dir", proj)
	script, err := filepath.Abs(filepath.Join("..", "internal", "hooks", "assets", "cerne-register-reminder.sh"))
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	bin, noPs := t.TempDir(), t.TempDir()
	link := func(target, name string) {
		t.Helper()
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"orca-provider-exec", "claude", "node", "2.1.358"} {
		link(bashPath, filepath.Join(bin, name))
	}
	link(self, filepath.Join(bin, "cerne"))
	// What the script and the chain use, without ps.
	for _, tool := range []string{"bash", "cat", "sed", "tr", "wc", "grep", "git", "sleep"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Skip("no " + tool)
		}
		link(path, filepath.Join(noPs, tool))
	}

	// The end of every chain: the installed script, then the Go rules.
	end := "bash " + quoteSh(script) + " </dev/null\nprintf '\\n=====\\n'\ncerne hook session-context </dev/null"
	claude := func(s string) string { return under(bin, "claude", s) }
	orca := func(s string) string { return under(bin, "orca-provider-exec", claude(s)) }
	// A claude -p opened by a shell of an Orca session, and one whose shell
	// exits before cerne runs.
	child := orca(under(bin, "claude", end))
	detached := orca("bash -c " + quoteSh("parent=$$; "+quoteSh(filepath.Join(bin, "claude"))+
		" -c "+quoteSh("while kill -0 $parent 2>/dev/null; do sleep 0.05; done\n"+end+"\n:")+" &"))

	run := func(t *testing.T, chain, path, orcaVar string) string {
		t.Helper()
		cmd := exec.Command(bashPath, "-c", chain)
		cmd.Dir = proj
		cmd.Env = append(os.Environ(), "PATH="+path, "HOME="+t.TempDir(), "CERNE_TEST_RUN_CLI=1",
			"CLAUDE_PROJECT_DIR="+proj, "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ATTENDED=0", "ORCA_STRUCTURED_SESSION="+orcaVar)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return string(out)
	}
	full := bin + string(os.PathListSeparator) + "/usr/bin" + string(os.PathListSeparator) + "/bin"
	// F-0813 crit. 1, 2, 3, 4: the script and hooks.Unattended() answer alike.
	for _, tc := range []struct {
		name, chain, path, orcaVar string
		attended                   bool
	}{
		{"F-0813 crit. 1, 4: an Orca chat or worker", orca(end), full, "1", true},
		{"F-0813 crit. 3, 4: claude -p inside Orca", child, full, "1", false},
		{"F-0813 crit. 3, 4: claude -p with inherited variables, parent gone", detached, full, "1", false},
		// A child Claude that ps does not call claude.
		{"F-0813 crit. 3, 4: claude -p by its versioned name, inside Orca", orca(under(bin, "2.1.358", end)), full, "1", false},
		{"F-0813 crit. 3, 4: claude -p run by node, inside Orca", orca(under(bin, "node", end)), full, "1", false},
		{"F-0813 crit. 2, 4: claude -p with no Orca", claude(end), full, "", false},
		{"F-0813 crit. 2, 4: an Orca variable, no Orca process", claude(end), full, "1", false},
		{"F-0813 crit. 2, 4: ps missing", orca(end), bin + string(os.PathListSeparator) + noPs, "1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts := strings.Split(run(t, tc.chain, tc.path, tc.orcaVar), "\n=====\n")
			if len(parts) != 2 {
				t.Fatalf("want the script's text and Go's:\n%s", strings.Join(parts, "\n=====\n"))
			}
			for i, who := range []string{"script", "go"} {
				stop, wait := strings.Contains(parts[i], orcaStop), strings.Contains(parts[i], orcaWait)
				if stop == tc.attended || wait != tc.attended {
					t.Errorf("%s: stop=%v wait=%v, want attended=%v\n%.1500s", who, stop, wait, tc.attended, parts[i])
				}
			}
		})
	}

	// F-0813 crit. 1: the other texts that change with the answer.
	t.Run("gate texts in an Orca session", func(t *testing.T) {
		d := []string{"--dir", proj}
		at := func(args ...string) []string { return append(args, d...) }
		set := func(key, value string) {
			t.Helper()
			mustCerne(t, at("settings", "set", key, value, "--scope", "project")...)
		}
		set("gates.accept", "merge")
		// waits runs one command at the end of the chain and wants its wait.
		waits := func(command string) {
			t.Helper()
			out := run(t, orca(command+" --dir "+quoteSh(proj)), full, "1")
			if !strings.Contains(out, orcaWait) || strings.Contains(out, orcaStop) {
				t.Errorf("%s:\n%s", command, out)
			}
		}
		waits("cerne feature new 'Wait at the gate' --context ctx --facet code --origin agent")
		mustCerne(t, at("pull")...)
		writeReal(t, featureDir(t, proj), "spec.md", "Wait at the gate")
		mustCerne(t, at("push")...)
		// The review gate sends an agent's own idea to a person; the human gate
		// sends every card. The two print their own line.
		waits("cerne feature approve F-0001 --check")
		set("gates.approve", "human")
		waits("cerne feature approve F-0001 --check")
		mustCerne(t, at("feature", "approve", "F-0001")...)
		mustCerne(t, at("pull")...)
		writeReal(t, featureDir(t, proj), "plan.md", "Plan")
		mustCerne(t, at("push")...)
		mustCerne(t, at("feature", "start", "F-0001")...)
		mustCerne(t, at("pull")...)
		writeReal(t, featureDir(t, proj), "result.md", "Result")
		mustCerne(t, at("push")...)
		waits("cerne feature complete F-0001")
		mustCerne(t, at("feature", "deliver", "F-0001", "--mr", "https://github.com/o/r/pull/1")...)
		waits("cerne next F-0001")
	})
}
