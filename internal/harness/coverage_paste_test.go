package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// paste does to body what the text of a manual step says to do with cmd.
func paste(t *testing.T, body, text, cmd string) string {
	t.Helper()
	under := func(header string) string {
		if !strings.Contains(body, header+"\n") {
			t.Fatalf("no %s line in:\n%s", header, body)
		}
		return strings.Replace(body, header+"\n", header+"\n"+cmd+"\n", 1)
	}
	switch {
	case strings.Contains(text, "inside the braces of set"):
		return regexp.MustCompile(`set\s*=\s*\{`).ReplaceAllString(body, "set = { "+cmd+",")
	case strings.Contains(text, "under [shell_environment_policy.set]"):
		return under("[shell_environment_policy.set]")
	case strings.Contains(text, "under [shell_environment_policy]"):
		return under("[shell_environment_policy]")
	case strings.Contains(text, "put these lines under [permissions.cerne.filesystem]"):
		for _, l := range strings.Split(cmd, "\n") {
			folder, _, _ := strings.Cut(l, " = ")
			body = regexp.MustCompile(`(?m)^`+regexp.QuoteMeta(folder)+` = .*\n`).ReplaceAllString(body, "")
		}
		return under("[permissions.cerne.filesystem]")
	case strings.Contains(text, "put this in "):
		return cmd
	case strings.Contains(text, "at the end"):
		return body + "\n" + cmd + "\n"
	}
	t.Fatalf("the text does not say where %q goes: %q", cmd, text)
	return ""
}

// TestPasteRepairs: the command of a manual step is only what can be pasted;
// pasted as its text says, config.toml parses and the row is ok.
// F-0662 crit. 4
func TestPasteRepairs(t *testing.T) {
	const (
		env     = "codex: shell environment"
		profile = codexSandboxItemName
	)
	cases := []struct {
		name, row     string
		project, user string // the config.toml before
		local         bool
	}{
		{name: "env without the table", row: env, project: "model = \"x\"\n"},
		{name: "env table without set", row: env, project: "[shell_environment_policy]\ninherit = \"all\"\n"},
		{name: "env inline set", row: env, project: "[shell_environment_policy]\nset = { FOO = \"1\" }\n"},
		{name: "env inline set with the actor", row: env, project: "[shell_environment_policy]\nset = { CERNE_ACTOR = \"agent\" }\n"},
		{name: "env set table", row: env, project: "[shell_environment_policy.set]\nFOO = \"1\"\n"},
		{name: "env dotted set", row: env, project: "[shell_environment_policy]\nset.FOO = \"1\"\n"},
		{name: "profile beside default_permissions", row: profile, project: "default_permissions = \"mine\"\n"},
		{name: "profile in a new user file", row: profile, local: true},
		{name: "profile in a user file", row: profile, local: true, user: "model = \"x\"\n[tui]\nanimations = false\n"},
		{name: "profile lines in a user profile", row: profile, local: true, user: "[permissions.cerne.filesystem]\n\"~/.cache/cerne/demo\" = \"read\"\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opts := stateFixture(t)
			if c.local {
				backend := filepath.ToSlash(filepath.Join(t.TempDir(), "backend.git"))
				writeFile(t, filepath.Join(opts.ProjDir, ".cernerc"), "project_id = \"demo\"\nbackend = \""+backend+"\"\n")
				if out, err := exec.Command("git", "init", "-q", "--bare", backend).CombinedOutput(); err != nil {
					t.Fatalf("git init: %v\n%s", err, out)
				}
			}
			user := filepath.Join(opts.Home, ".codex", "config.toml")
			project := filepath.Join(opts.ProjDir, ".codex", "config.toml")
			if c.project != "" {
				writeFile(t, project, c.project)
			}
			if c.user != "" {
				writeFile(t, user, c.user)
			}
			it := codexAsset(t, opts.ProjDir, c.row)
			if it.State != StateBroken {
				t.Fatalf("%+v, want broken", it)
			}
			target := project
			if strings.Contains(it.Detail, "in ~/.codex/config.toml") || strings.Contains(it.Detail, "of ~/.codex/config.toml") {
				target = user
			}
			body, _ := os.ReadFile(target)
			out := paste(t, string(body), it.Detail, it.Fix)
			var v map[string]any
			if _, err := toml.Decode(out, &v); err != nil {
				t.Fatalf("pasted file does not parse: %v\n%s", err, out)
			}
			writeFile(t, target, out)
			if it := codexAsset(t, opts.ProjDir, c.row); it.State != StateOK {
				t.Errorf("%+v after pasting:\n%s", it, out)
			}
		})
	}
}
