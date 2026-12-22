package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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

var (
	tomlHeader = regexp.MustCompile(`^\s*\[([A-Za-z0-9_. -]+)\]\s*(#.*)?$`)
	tomlAssign = regexp.MustCompile(`^\s*([A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*)\s*=\s*(.*)$`)
)

// assertBuilt is what the parser cannot prove, because it accepts both: no
// header is declared twice, and none sits over a table made by dotted keys or
// an inline table.
func assertBuilt(t *testing.T, body string) {
	t.Helper()
	body = regexp.MustCompile(`(?s)""".*?"""`).ReplaceAllString(body, `""`) // a string holds no header
	section, headers := "", map[string]bool{}
	var dotted, inline []string
	for _, l := range strings.Split(body, "\n") {
		if m := tomlHeader.FindStringSubmatch(l); m != nil {
			section = strings.ReplaceAll(m[1], " ", "")
			if headers[section] {
				t.Errorf("[%s] declared twice:\n%s", section, body)
			}
			headers[section] = true
		} else if m := tomlAssign.FindStringSubmatch(l); m != nil {
			key := strings.TrimPrefix(section+"."+m[1], ".")
			if strings.HasPrefix(m[2], "{") {
				inline = append(inline, key)
			}
			for parts, i := strings.Split(m[1], "."), 1; i < len(parts); i++ {
				dotted = append(dotted, strings.TrimPrefix(section+"."+strings.Join(parts[:i], "."), "."))
			}
		}
	}
	for h := range headers {
		if slices.Contains(dotted, h) || slices.ContainsFunc(inline, func(k string) bool { return h == k || strings.HasPrefix(h, k+".") }) {
			t.Errorf("[%s] is declared over a dotted or inline table:\n%s", h, body)
		}
	}
}

// TestPasteRepairs: the command of a manual step is only what can be pasted;
// pasted as its text says, config.toml parses, is built validly and the row is
// ok. Where no paste is valid by construction there is no command, and the text
// names what must end up set.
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
		noPaste       []string // no command; the text names these
	}{
		{name: "env without the table", row: env, project: "model = \"x\"\n"},
		{name: "env table without set", row: env, project: "[shell_environment_policy]\ninherit = \"all\"\n"},
		{name: "env inline set", row: env, project: "[shell_environment_policy]\nset = { FOO = \"1\" }\n", noPaste: []string{".codex/config.toml", "shell_environment_policy.set", "CERNE_ACTOR = \"agent\"", "CERNE_PROVIDER = \"openai\"", "keep the form"}},
		{name: "env inline set with the actor", row: env, project: "[shell_environment_policy]\nset = { CERNE_ACTOR = \"agent\" }\n", noPaste: []string{".codex/config.toml", "shell_environment_policy.set", "CERNE_PROVIDER = \"openai\"", "keep the form"}},
		{name: "env set table", row: env, project: "[shell_environment_policy.set]\nFOO = \"1\"\n"},
		{name: "env dotted set", row: env, project: "[shell_environment_policy]\nset.FOO = \"1\"\n"},
		{name: "profile beside default_permissions", row: profile, project: "default_permissions = \"mine\"\n"},
		{name: "profile in a new user file", row: profile, local: true},
		{name: "profile in a user file", row: profile, local: true, user: "model = \"x\"\n[tui]\nanimations = false\n"},
		{name: "profile lines in a user profile", row: profile, local: true, user: "[permissions.cerne.filesystem]\n\"~/.cache/cerne/demo\" = \"read\"\n"},
		{name: "env dotted policy", row: env, project: "shell_environment_policy.inherit = \"all\"\n", noPaste: []string{".codex/config.toml", "shell_environment_policy.set", "CERNE_ACTOR = \"agent\"", "CERNE_PROVIDER = \"openai\"", "keep the form"}},
		{name: "env dotted set at the top", row: env, project: "shell_environment_policy.set.FOO = \"1\"\n", noPaste: []string{".codex/config.toml", "shell_environment_policy.set", "CERNE_ACTOR = \"agent\"", "CERNE_PROVIDER = \"openai\"", "keep the form"}},
		{name: "env inline policy", row: env, project: "shell_environment_policy = { inherit = \"all\" }\n", noPaste: []string{".codex/config.toml", "shell_environment_policy.set", "CERNE_ACTOR = \"agent\"", "CERNE_PROVIDER = \"openai\"", "keep the form"}},
		{name: "env commented header", row: env, project: "[shell_environment_policy]\n# [shell_environment_policy.set]\nset.FOO = \"1\"\n"},
		{name: "env set of another table", row: env, project: "[shell_environment_policy]\nset.FOO = \"1\"\n[other]\nset = { A = \"1\" }\n"},
		{name: "env header inside a string", row: env, project: "note = \"\"\"\n[shell_environment_policy.set]\n\"\"\"\n"},
		{name: "profile inline filesystem", row: profile, project: "default_permissions = \"mine\"\n[permissions.cerne]\nfilesystem = { \"/x\" = \"read\" }\n", noPaste: []string{".codex/config.toml", "permissions.cerne.filesystem", "= \"write\"", "keep the form"}},
		{name: "profile inline permissions", row: profile, project: "default_permissions = \"mine\"\npermissions = { other = {} }\n", noPaste: []string{".codex/config.toml", "permissions.cerne.filesystem", "= \"write\"", "keep the form"}},
		{name: "profile over inline permissions", row: profile, project: "permissions = {}\n", noPaste: []string{".codex/config.toml", "permissions.cerne.filesystem", "= \"write\"", "keep the form"}},
		{name: "profile over dotted permissions", row: profile, project: "permissions.other.extends = \":workspace\"\n", noPaste: []string{".codex/config.toml", "permissions.cerne.filesystem", "= \"write\"", "keep the form"}},
		{name: "profile without filesystem", row: profile, project: "default_permissions = \"mine\"\n[permissions.cerne]\nextends = \":workspace\"\n"},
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
			if c.noPaste != nil {
				if it.Fix != "" {
					t.Errorf("command %q, want none: %s", it.Fix, it.Detail)
				}
				for _, want := range c.noPaste {
					if !strings.Contains(it.Detail, want) {
						t.Errorf("text %q does not name %q", it.Detail, want)
					}
				}
				return
			}
			body, _ := os.ReadFile(target)
			out := paste(t, string(body), it.Detail, it.Fix)
			var v map[string]any
			if _, err := toml.Decode(out, &v); err != nil {
				t.Fatalf("pasted file does not parse: %v\n%s", err, out)
			}
			assertBuilt(t, out)
			set, _ := v["shell_environment_policy"].(map[string]any)
			vars, _ := set["set"].(map[string]any)
			if c.row == env && (vars["CERNE_ACTOR"] != "agent" || vars["CERNE_PROVIDER"] != "openai") {
				t.Errorf("shell_environment_policy.set is %v:\n%s", vars, out)
			}
			writeFile(t, target, out)
			if d := os.Getenv("PASTE_DUMP"); d != "" {
				writeFile(t, filepath.Join(d, strings.ReplaceAll(c.name, " ", "_")+".toml"), out)
			}
			if it := codexAsset(t, opts.ProjDir, c.row); it.State != StateOK {
				t.Errorf("%+v after pasting:\n%s", it, out)
			}
		})
	}
}
