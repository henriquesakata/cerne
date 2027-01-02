package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// settingsProject writes a backendless .cernerc (plus extra) and points the
// host scope at a private CERNE_CONFIG_DIR.
func settingsProject(t *testing.T, extra string) (projDir, hostDir string) {
	t.Helper()
	projDir, hostDir = t.TempDir(), t.TempDir()
	t.Setenv("CERNE_CONFIG_DIR", hostDir)
	cernerc := "project_id = \"p\"\nbackend = \"b\"\ndefault_scope = \"\"\n" + extra
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	return projDir, hostDir
}

func settingsJSON(t *testing.T, projDir string) map[string]project.ResolvedSetting {
	t.Helper()
	out, err := execCerne(t, "settings", "list", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("settings list --json: %v\n%s", err, out)
	}
	var view project.SettingsView
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("decode %q: %v", out, err)
	}
	byID := map[string]project.ResolvedSetting{}
	for _, s := range view.Settings {
		byID[s.ID] = s
	}
	return byID
}

// TestSettingsList pins F-0314 criterion 1: one row per declared key with id,
// type, effective value, default and origin, then the file behind each scope.
func TestSettingsList(t *testing.T) {
	projDir, hostDir := settingsProject(t, "[mindmap]\nenabled = false\n")
	out, err := execCerne(t, "settings", "list", "--dir", projDir)
	if err != nil {
		t.Fatalf("settings list: %v\n%s", err, out)
	}
	lines := strings.Split(out, "\n")
	if got := strings.Fields(lines[0]); !slices.Equal(got, []string{"KEY", "TYPE", "VALUE", "DEFAULT", "ORIGIN"}) {
		t.Errorf("header = %q", lines[0])
	}
	rows := map[string]bool{}
	for _, l := range lines[1:] {
		rows[strings.Join(strings.Fields(l), " ")] = true
	}
	for _, want := range []string{
		"graph.enabled bool true true default",
		"mindmap.enabled bool false true project",
		"wiki.enabled bool true true default",
		"project: " + filepath.Join(projDir, ".cernerc"),
		"host: " + filepath.Join(hostDir, "settings.toml"),
	} {
		if !rows[want] {
			t.Errorf("list lacks row %q:\n%s", want, out)
		}
	}
}

// TestSettingsListJSON: --json is the endpoint's SettingsView shape.
func TestSettingsListJSON(t *testing.T) {
	projDir, _ := settingsProject(t, "[mindmap]\nenabled = false\n")
	byID := settingsJSON(t, projDir)
	if want := len(project.ResolveSettings(projDir).Settings); len(byID) != want {
		t.Fatalf("settings = %v, want the %d declared keys", byID, want)
	}
	if n := byID["hooks.notes_on_edit"]; n.Value != true || n.Origin != project.OriginDefault || n.Type != "bool" ||
		!slices.Equal(n.Scopes, []string{project.ScopeProject, project.ScopeHost}) {
		t.Errorf("hooks.notes_on_edit = %+v, want default true, bool, scopes [project host]", n)
	}
	if m := byID["mindmap.enabled"]; m.Value != false || m.Origin != project.ScopeProject || m.Title == "" || m.Description == "" {
		t.Errorf("mindmap.enabled = %+v", m)
	}
}

// TestSettingsSetProjectOverridesHost pins criterion 2 through the CLI.
func TestSettingsSetProjectOverridesHost(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	for _, args := range [][]string{
		{"settings", "set", "mindmap.enabled", "false", "--scope", "host", "--dir", projDir},
		{"settings", "set", "mindmap.enabled", "true", "--scope", "project", "--dir", projDir},
	} {
		if out, err := execCerne(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	if m := settingsJSON(t, projDir)["mindmap.enabled"]; m.Value != true || m.Origin != project.ScopeProject {
		t.Errorf("mindmap.enabled = %v from %s, want true from project", m.Value, m.Origin)
	}
}

// TestSettingsSetWarnsWhenShadowed: a host write the project scope overrides
// says so, so the user knows why the value "did not take".
func TestSettingsSetWarnsWhenShadowed(t *testing.T) {
	projDir, _ := settingsProject(t, "[mindmap]\nenabled = true\n")
	out, err := execCerne(t, "settings", "set", "mindmap.enabled", "false", "--scope", "host", "--dir", projDir)
	if err != nil {
		t.Fatalf("set: %v\n%s", err, out)
	}
	if !strings.Contains(out, "note: overridden by project scope (effective: true)") {
		t.Errorf("output lacks the shadowed note:\n%s", out)
	}
}

// TestSettingsSetHostKeepsWorktreeClean pins criterion 5: a host write leaves
// the project's git worktree clean.
func TestSettingsSetHostKeepsWorktreeClean(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	runGit(t, projDir, "init", "-q")
	runGit(t, projDir, "add", ".cernerc")
	runGit(t, projDir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init")

	if out, err := execCerne(t, "settings", "set", "wiki.enabled", "false", "--scope", "host", "--dir", projDir); err != nil {
		t.Fatalf("set: %v\n%s", err, out)
	}
	if st := runGit(t, projDir, "status", "--porcelain"); st != "" {
		t.Errorf("worktree dirty after a host write:\n%s", st)
	}
	if w := settingsJSON(t, projDir)["wiki.enabled"]; w.Value != false || w.Origin != project.ScopeHost {
		t.Errorf("wiki.enabled = %v from %s, want false from host", w.Value, w.Origin)
	}
}

// TestSettingsSetRejectsInvalid pins criterion 6 through the CLI: the named
// sentinel, an English message naming the key and the accepted values, and
// the file untouched. --scope is required.
func TestSettingsSetRejectsInvalid(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	path := filepath.Join(projDir, ".cernerc")
	before, _ := os.ReadFile(path)

	_, err := execCerne(t, "settings", "set", "wiki.enabled", "yes", "--scope", "project", "--dir", projDir)
	if !errors.Is(err, project.ErrInvalidSettingValue) {
		t.Fatalf("err = %v, want ErrInvalidSettingValue", err)
	}
	if !strings.Contains(err.Error(), "wiki.enabled") || !strings.Contains(err.Error(), "true or false") {
		t.Errorf("err = %q, want the key and the accepted values", err)
	}
	if _, err := execCerne(t, "settings", "set", "wiki.enabled", "false", "--scope", "global", "--dir", projDir); err == nil ||
		err.Error() != `unknown scope "global" (allowed: project, host)` {
		t.Errorf("--scope global: err = %v, want the unknown-scope message", err)
	}
	if _, err := execCerne(t, "settings", "set", "wiki.enabled", "false", "--dir", projDir); err == nil {
		t.Errorf("set without --scope succeeded, want it required")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf(".cernerc changed on refusal:\n%s", after)
	}
}

// TestSettingsGet: the bare value; --show-origin prefixes "file:<path>" (or
// "default"), --show-scope the scope, both "<scope>\t<origin>", as git config
// --show-scope --show-origin does. An unknown key is a named error.
func TestSettingsGet(t *testing.T) {
	projDir, _ := settingsProject(t, "[mindmap]\nenabled = false\n")
	file := "file:" + filepath.Join(projDir, ".cernerc")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"mindmap.enabled"}, "false\n"},
		{[]string{"mindmap.enabled", "--show-origin"}, file + "\tfalse\n"},
		{[]string{"mindmap.enabled", "--show-scope"}, "project\tfalse\n"},
		{[]string{"mindmap.enabled", "--show-scope", "--show-origin"}, "project\t" + file + "\tfalse\n"},
		{[]string{"graph.enabled", "--show-origin"}, "default\ttrue\n"},
		{[]string{"graph.enabled", "--show-scope"}, "default\ttrue\n"},
		{[]string{"graph.enabled", "--show-scope", "--show-origin"}, "default\tdefault\ttrue\n"},
	} {
		out, err := execCerne(t, append([]string{"settings", "get", "--dir", projDir}, tc.args...)...)
		if err != nil || out != tc.want {
			t.Errorf("get %v = %q (%v), want %q", tc.args, out, err, tc.want)
		}
	}
	if _, err := execCerne(t, "settings", "get", "nope.enabled", "--dir", projDir); !errors.Is(err, project.ErrUnknownSetting) ||
		!strings.Contains(err.Error(), "known: ask.embed_model, ask.embed_url, ask.model, ask.semantic, delivery.commit_url, delivery.forge, delivery.pr_url, dream.enabled, dream.focus, dream.delivered_cards, dream.interval_days, dream.review_feedback, dream.share_digests, features.enabled, gates.accept, gates.approve, gates.bug_check, gates.gauntlet, gates.plan, gates.spec_review, gates.risk_calibration, gates.risk_human_facets, gates.risk_human_paths, gates.risk_relax_after, git.backend_branch, git.commit_as, git.local_backend_ok, graph.enabled, knowledge.bases, lint.cli_output_language, lint.criterion_tests, lint.stale_decision_days, llm.base_url, llm.mode, llm.model, llm.provider, mindmap.enabled, mirror.close_on, mirror.enabled, mirror.trackers, pin_branch, push_pin, project.knowledge, references.archive, skills.superpowers, skills.learned, ui.update_check, update.notify, usage.card_record, wiki.enabled") {
		t.Errorf("unknown key: err = %v, want ErrUnknownSetting listing the known keys", err)
	}
}

// TestSettingsUnset: removing the project value hands the key back to the
// host scope; --scope is required.
func TestSettingsUnset(t *testing.T) {
	projDir, hostDir := settingsProject(t, "[mindmap]\nenabled = true\n")
	if err := os.WriteFile(filepath.Join(hostDir, "settings.toml"), []byte("[mindmap]\nenabled = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := execCerne(t, "settings", "unset", "mindmap.enabled", "--dir", projDir); err == nil {
		t.Errorf("unset without --scope succeeded, want it required")
	}
	if out, err := execCerne(t, "settings", "unset", "mindmap.enabled", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("unset: %v\n%s", err, out)
	}
	if m := settingsJSON(t, projDir)["mindmap.enabled"]; m.Value != false || m.Origin != project.ScopeHost {
		t.Errorf("mindmap.enabled = %v from %s, want false from host", m.Value, m.Origin)
	}
}

// TestSettingsListSurvivesBadHostFile (critic C3): a bad stored value or a
// malformed host file prints the table plus one warning per problem, exit 0.
func TestSettingsListSurvivesBadHostFile(t *testing.T) {
	for _, tc := range []struct{ name, host, warn string }{
		{"bad value", "[wiki]\nenabled = \"no\"\n", `wiki.enabled = "no"`},
		{"malformed", "[x", "host scope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, hostDir := settingsProject(t, "[mindmap]\nenabled = false\n")
			if err := os.WriteFile(filepath.Join(hostDir, "settings.toml"), []byte(tc.host), 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := execCerne(t, "settings", "list", "--dir", projDir)
			if err != nil {
				t.Fatalf("list: %v\n%s", err, out)
			}
			var warnings []string
			for _, l := range strings.Split(out, "\n") {
				if strings.HasPrefix(l, "warning: ") {
					warnings = append(warnings, l)
				}
			}
			if !strings.Contains(out, "mindmap.enabled") || len(warnings) != 1 || !strings.Contains(warnings[0], tc.warn) ||
				!strings.Contains(warnings[0], filepath.Join(hostDir, "settings.toml")) {
				t.Errorf("want the table and one warning naming %q and the file:\n%s", tc.warn, out)
			}
		})
	}
}

// TestSettingsGetFailsOnlyForItsOwnBadValue: get exits non-zero only when the
// key's own value is invalid in the scope that would win, naming the file
// and the raw value; any other key (or a bad value the winner outranks) reads.
func TestSettingsGetFailsOnlyForItsOwnBadValue(t *testing.T) {
	projDir, hostDir := settingsProject(t, "[mindmap]\nenabled = \"no\"\n[wiki]\nenabled = true\n")
	if err := os.WriteFile(filepath.Join(hostDir, "settings.toml"), []byte("[mindmap]\nenabled = false\n[wiki]\nenabled = \"off\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := execCerne(t, "settings", "get", "mindmap.enabled", "--dir", projDir)
	if !errors.Is(err, project.ErrInvalidSettingValue) || !strings.Contains(err.Error(), filepath.Join(projDir, ".cernerc")) || !strings.Contains(err.Error(), `"no"`) {
		t.Errorf("get mindmap.enabled: err = %v, want ErrInvalidSettingValue naming .cernerc and \"no\"", err)
	}
	for key, want := range map[string]string{"graph.enabled": "true", "wiki.enabled": "true"} {
		out, err := execCerne(t, "settings", "get", key, "--dir", projDir)
		if err != nil || !strings.HasPrefix(out, want+"\n") {
			t.Errorf("get %s = %q (%v), want %s", key, out, err, want)
		}
	}
}

// TestSettingsGetRefusesUndeclaredScopeValue (F-0333, critic C2): a value in a
// scope the key does not take did not take; get says so with the scope
// refusal, not a type mismatch.
func TestSettingsGetRefusesUndeclaredScopeValue(t *testing.T) {
	projDir, _ := settingsProject(t, "[ask]\nembed_url = \"http://bob\"\n")
	_, err := execCerne(t, "settings", "get", "ask.embed_url", "--dir", projDir)
	if !errors.Is(err, project.ErrSettingScope) || !strings.Contains(err.Error(), `"http://bob"`) || !strings.Contains(err.Error(), filepath.Join(projDir, ".cernerc")) ||
		!strings.Contains(err.Error(), `(allowed: host)`) || strings.Contains(err.Error(), "want string") {
		t.Errorf("get ask.embed_url: err = %v, want ErrSettingScope naming .cernerc, the value and the allowed scope", err)
	}
}

// F-0769 crit. 8: channel.human_name is gone; a value left in the project or
// the host file is ignored, without error or warning.
func TestSettingsIgnoreStoredHumanName(t *testing.T) {
	projDir, hostDir := settingsProject(t, "[channel]\nhuman_name = \"Bob\"\n")
	if err := os.WriteFile(filepath.Join(hostDir, "settings.toml"), []byte("[channel]\nhuman_name = \"Ana\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"settings", "list"}, {"settings", "list", "--json"}} {
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil || strings.Contains(out, "human_name") || strings.Contains(out, "warning: ") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	if _, err := execCerne(t, "settings", "get", "channel.human_name", "--dir", projDir); !errors.Is(err, project.ErrUnknownSetting) {
		t.Errorf("get channel.human_name: err = %v, want ErrUnknownSetting", err)
	}
}

// TestSettingsWriteReportsItsOwnResult (critic C4): a write that landed
// reports success even when the re-read finds problems elsewhere; a scope
// file the re-read could not read becomes a warning, never the write's error.
func TestSettingsWriteReportsItsOwnResult(t *testing.T) {
	for _, tc := range []struct{ name, host, warn string }{
		{"bad host value", "[wiki]\nenabled = \"no\"\n", ""},
		{"malformed host file", "[x", "warning: host scope ignored"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, hostDir := settingsProject(t, "")
			if err := os.WriteFile(filepath.Join(hostDir, "settings.toml"), []byte(tc.host), 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := execCerne(t, "settings", "set", "mindmap.enabled", "false", "--scope", "project", "--dir", projDir)
			if err != nil || !strings.Contains(out, "set mindmap.enabled = false in project scope") || !strings.Contains(out, tc.warn) {
				t.Errorf("set = %q (%v), want success plus %q", out, err, tc.warn)
			}
			if data, _ := os.ReadFile(filepath.Join(projDir, ".cernerc")); !strings.Contains(string(data), "enabled = false") {
				t.Errorf(".cernerc lacks the write:\n%s", data)
			}
			out, err = execCerne(t, "settings", "unset", "mindmap.enabled", "--scope", "project", "--dir", projDir)
			if err != nil || !strings.Contains(out, "unset mindmap.enabled from project scope") || !strings.Contains(out, tc.warn) {
				t.Errorf("unset = %q (%v), want success plus %q", out, err, tc.warn)
			}
		})
	}
}

// TestSettingsSetUnsetLeavesNoDiff (critic C6): on a committed .cernerc, set
// then unset leaves git diff empty.
func TestSettingsSetUnsetLeavesNoDiff(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	runGit(t, projDir, "init", "-q")
	runGit(t, projDir, "add", ".cernerc")
	runGit(t, projDir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init")
	for _, args := range [][]string{
		{"settings", "set", "wiki.enabled", "false", "--scope", "project", "--dir", projDir},
		{"settings", "unset", "wiki.enabled", "--scope", "project", "--dir", projDir},
	} {
		if out, err := execCerne(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	if diff := runGit(t, projDir, "diff"); diff != "" {
		t.Errorf("git diff after set+unset:\n%s", diff)
	}
}

// TestSettingsUnsetAbsentFails (critic C11): unset of a key the scope does
// not hold exits non-zero and says so, like git config --unset; nothing is
// written.
func TestSettingsUnsetAbsentFails(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	before, _ := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	_, err := execCerne(t, "settings", "unset", "wiki.enabled", "--scope", "project", "--dir", projDir)
	if !errors.Is(err, project.ErrSettingNotSet) || err.Error() != "nothing to unset: wiki.enabled is not set in project scope" {
		t.Errorf("err = %v, want the nothing-to-unset refusal", err)
	}
	if after, _ := os.ReadFile(filepath.Join(projDir, ".cernerc")); string(after) != string(before) {
		t.Errorf(".cernerc changed:\n%s", after)
	}
}

// TestSettingsListShowsOverridden: after the table, one line per value a
// higher scope overrides; --json carries the same through "stored".
func TestSettingsListShowsOverridden(t *testing.T) {
	projDir, hostDir := settingsProject(t, "[mindmap]\nenabled = true\n")
	host := filepath.Join(hostDir, "settings.toml")
	if err := os.WriteFile(host, []byte("[mindmap]\nenabled = false\n[wiki]\nenabled = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "settings", "list", "--dir", projDir)
	if err != nil {
		t.Fatalf("list: %v\n%s", err, out)
	}
	var overridden []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "overridden: ") {
			overridden = append(overridden, l)
		}
	}
	want := "overridden: mindmap.enabled = false in host scope (" + host + ") — project wins"
	if len(overridden) != 1 || overridden[0] != want {
		t.Errorf("overridden lines = %q, want only %q", overridden, want)
	}
	if m := settingsJSON(t, projDir)["mindmap.enabled"]; m.Stored[project.ScopeProject] != true || m.Stored[project.ScopeHost] != false {
		t.Errorf("--json stored = %v, want project true and host false", m.Stored)
	}
}

// TestSettingsGetAll: --all prints every scope's value in precedence order,
// like git config --get-all --show-scope; a key no scope sets prints its
// default.
func TestSettingsGetAll(t *testing.T) {
	projDir, hostDir := settingsProject(t, "[mindmap]\nenabled = true\n")
	host := filepath.Join(hostDir, "settings.toml")
	if err := os.WriteFile(host, []byte("[mindmap]\nenabled = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"mindmap.enabled", "--all"}, "true\nfalse\n"},
		{[]string{"mindmap.enabled", "--all", "--show-scope"}, "project\ttrue\nhost\tfalse\n"},
		{[]string{"mindmap.enabled", "--all", "--show-scope", "--show-origin"},
			"project\tfile:" + filepath.Join(projDir, ".cernerc") + "\ttrue\nhost\tfile:" + host + "\tfalse\n"},
		{[]string{"graph.enabled", "--all", "--show-scope"}, "default\ttrue\n"},
	} {
		out, err := execCerne(t, append([]string{"settings", "get", "--dir", projDir}, tc.args...)...)
		if err != nil || out != tc.want {
			t.Errorf("get %v = %q (%v), want %q", tc.args, out, err, tc.want)
		}
	}
}

// TestSettingsStaleDecisionDays (F-0385 criterion 8): the int key is listed
// with its 180 default, reads a top-level stale_decision_days, and set writes
// [lint] stale_decision_days, which then wins.
func TestSettingsStaleDecisionDays(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	if s := settingsJSON(t, projDir)["lint.stale_decision_days"]; s.Type != "int" || s.Value != float64(180) || s.Origin != project.OriginDefault {
		t.Fatalf("lint.stale_decision_days = %+v, want int 180 from default", s)
	}
	rc := filepath.Join(projDir, ".cernerc")
	data, _ := os.ReadFile(rc)
	if err := os.WriteFile(rc, append([]byte("stale_decision_days = 30\n"), data...), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "settings", "get", "lint.stale_decision_days", "--dir", projDir); err != nil || out != "30\n" {
		t.Fatalf("get = %q (%v), want 30 from the top-level key", out, err)
	}
	if out, err := execCerne(t, "settings", "set", "lint.stale_decision_days", "45", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("set: %v\n%s", err, out)
	}
	if out, _ := execCerne(t, "settings", "get", "lint.stale_decision_days", "--dir", projDir); out != "45\n" {
		t.Fatalf("get after set = %q, want 45 ([lint] wins)", out)
	}
	if _, err := execCerne(t, "settings", "set", "lint.stale_decision_days", "soon", "--scope", "project", "--dir", projDir); !errors.Is(err, project.ErrInvalidSettingValue) {
		t.Fatalf("set soon: err = %v, want ErrInvalidSettingValue", err)
	}
}

// TestSettingsGauntletRefusesAgent pins F-0392 criterion 4: set and unset of
// gates.gauntlet refuse CERNE_ACTOR=agent and leave .cernerc byte for byte;
// without the actor they write.
func TestSettingsGauntletRefusesAgent(t *testing.T) {
	projDir, _ := settingsProject(t, "[gates]\ngauntlet = \"off\"\n")
	rc := filepath.Join(projDir, ".cernerc")
	before, _ := os.ReadFile(rc)
	t.Setenv("CERNE_ACTOR", "agent")
	for _, args := range [][]string{
		{"settings", "set", "gates.gauntlet", "on", "--scope", "project", "--dir", projDir},
		{"settings", "unset", "gates.gauntlet", "--scope", "project", "--dir", projDir},
	} {
		out, err := execCerne(t, args...)
		if !errors.Is(err, app.ErrHumanGate) {
			t.Errorf("%v: err = %v (%s), want ErrHumanGate", args[1], err, out)
		}
		if after, _ := os.ReadFile(rc); string(after) != string(before) {
			t.Errorf("%v changed .cernerc:\n%s", args[1], after)
		}
	}
	if _, err := execCerne(t, "settings", "set", "graph.enabled", "false", "--scope", "project", "--dir", projDir); err != nil {
		t.Errorf("agent on an ordinary key: %v", err)
	}
	t.Setenv("CERNE_ACTOR", "")
	if out, err := execCerne(t, "settings", "set", "gates.gauntlet", "on", "--scope", "project", "--dir", projDir); err != nil {
		t.Errorf("human set: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "settings", "unset", "gates.gauntlet", "--scope", "project", "--dir", projDir); err != nil {
		t.Errorf("human unset: %v\n%s", err, out)
	}
}

// TestSettingsSetGatesRefusesAgent: an agent's set or unset of gates.approve
// or gates.accept is ErrHumanGate and leaves .cernerc byte for byte; a human's
// write lands.
// F-0515 crit. 3
func TestSettingsSetGatesRefusesAgent(t *testing.T) {
	projDir, _ := settingsProject(t, "[gates]\ngauntlet = \"off\"\napprove = \"auto\"\naccept = \"merge\"\n")
	rc := filepath.Join(projDir, ".cernerc")
	before, _ := os.ReadFile(rc)
	for _, actor := range []string{"agent", "agent:m-1"} {
		t.Setenv("CERNE_ACTOR", actor)
		for _, args := range [][]string{
			{"settings", "set", "gates.approve", "human", "--scope", "project", "--dir", projDir},
			{"settings", "set", "gates.accept", "auto", "--scope", "project", "--dir", projDir},
			{"settings", "unset", "gates.approve", "--scope", "project", "--dir", projDir},
			{"settings", "unset", "gates.accept", "--scope", "project", "--dir", projDir},
		} {
			out, err := execCerne(t, args...)
			if !errors.Is(err, app.ErrHumanGate) {
				t.Errorf("%s %v: err = %v (%s), want ErrHumanGate", actor, args[1:3], err, out)
			}
			if after, _ := os.ReadFile(rc); string(after) != string(before) {
				t.Errorf("%s %v changed .cernerc:\n%s", actor, args[1:3], after)
			}
		}
	}
	for _, k := range []string{"CERNE_ACTOR", "CLAUDECODE", "CURSOR_AGENT", "COPILOT_CLI", "CODEX_THREAD_ID"} {
		t.Setenv(k, "")
	}
	if out, err := execCerne(t, "settings", "set", "gates.accept", "auto", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("human set: %v\n%s", err, out)
	}
	if out, _ := execCerne(t, "settings", "get", "gates.accept", "--dir", projDir); out != "auto\n" {
		t.Errorf("get after the human set = %q, want auto", out)
	}
	if out, err := execCerne(t, "settings", "unset", "gates.approve", "--scope", "project", "--dir", projDir); err != nil {
		t.Errorf("human unset: %v\n%s", err, out)
	}
}

// TestSettingsLLMModeHostScopeAndDetected: llm.mode set in the host scope
// reaches a project with no [llm] (criterion 10); unset, get shows the CLI
// found on PATH with the origin "detected" (criterion 2).
func TestSettingsLLMModeHostScopeAndDetected(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	orig := project.DetectSubscriptionCLI
	t.Cleanup(func() { project.DetectSubscriptionCLI = orig })
	project.DetectSubscriptionCLI = func() string { return "codex" }

	out, err := execCerne(t, "settings", "get", "llm.mode", "--show-origin", "--dir", projDir)
	if err != nil || out != "detected\tcodex-cli\n" {
		t.Fatalf("get without a stored value = %q (%v), want detected\\tcodex-cli", out, err)
	}
	if _, err := execCerne(t, "settings", "set", "llm.mode", "gemini-cli", "--scope", "host", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil || cfg.LLM.Mode != "gemini-cli" {
		t.Fatalf("LoadConfig after set --scope host: mode %q (%v)", cfg.LLM.Mode, err)
	}
	if out, _ := execCerne(t, "settings", "get", "llm.mode", "--show-scope", "--dir", projDir); out != "host\tgemini-cli\n" {
		t.Errorf("get = %q", out)
	}
}

// TestSettingsLinksSuggestRefusesAgent pins F-0502 crit. 1: set and unset of
// links.suggest refuse CERNE_ACTOR=agent and leave .cernerc byte for byte.
func TestSettingsLinksSuggestRefusesAgent(t *testing.T) { // F-0502 crit. 1
	projDir, _ := settingsProject(t, "")
	rc := filepath.Join(projDir, ".cernerc")
	before, _ := os.ReadFile(rc)
	t.Setenv("CERNE_ACTOR", "agent")
	for _, args := range [][]string{
		{"settings", "set", "links.suggest", "true", "--scope", "project", "--dir", projDir},
		{"settings", "unset", "links.suggest", "--scope", "project", "--dir", projDir},
	} {
		out, err := execCerne(t, args...)
		if !errors.Is(err, app.ErrHumanGate) {
			t.Errorf("%v: err = %v (%s), want ErrHumanGate", args[1], err, out)
		}
		if after, _ := os.ReadFile(rc); string(after) != string(before) {
			t.Errorf("%v changed .cernerc:\n%s", args[1], after)
		}
	}
	t.Setenv("CERNE_ACTOR", "")
	if out, err := execCerne(t, "settings", "set", "links.suggest", "true", "--scope", "project", "--dir", projDir); err != nil {
		t.Errorf("human set: %v\n%s", err, out)
	}
	if on, _ := project.LinksSuggest(projDir); !on {
		t.Error("human set did not turn links.suggest on")
	}
}

// TestSettingsSetRiskListsRefusesAgent: an agent's set or unset of either
// risk list is ErrHumanGate and leaves .cernerc byte for byte; a person's
// write lands, and get prints the list as the JSON set takes.
// F-0516 crit. 14
func TestSettingsSetRiskListsRefusesAgent(t *testing.T) {
	projDir, _ := settingsProject(t, "[gates]\naccept = \"risk\"\n")
	rc := filepath.Join(projDir, ".cernerc")
	before, _ := os.ReadFile(rc)
	t.Setenv("CERNE_ACTOR", "agent")
	for _, args := range [][]string{
		{"settings", "set", "gates.risk_human_paths", `["src/**"]`, "--scope", "project", "--dir", projDir},
		{"settings", "set", "gates.risk_human_facets", `[]`, "--scope", "project", "--dir", projDir},
		{"settings", "unset", "gates.risk_human_paths", "--scope", "project", "--dir", projDir},
		{"settings", "unset", "gates.risk_human_facets", "--scope", "project", "--dir", projDir},
	} {
		out, err := execCerne(t, args...)
		if !errors.Is(err, app.ErrHumanGate) {
			t.Errorf("%v: err = %v (%s), want ErrHumanGate", args[1:3], err, out)
		}
		if after, _ := os.ReadFile(rc); string(after) != string(before) {
			t.Errorf("%v changed .cernerc:\n%s", args[1:3], after)
		}
	}
	for _, k := range []string{"CERNE_ACTOR", "CLAUDECODE", "CURSOR_AGENT", "COPILOT_CLI", "CODEX_THREAD_ID"} {
		t.Setenv(k, "")
	}
	if out, err := execCerne(t, "settings", "set", "gates.risk_human_facets", `["auth","billing"]`, "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("human set: %v\n%s", err, out)
	}
	if out, _ := execCerne(t, "settings", "get", "gates.risk_human_facets", "--dir", projDir); out != `["auth","billing"]`+"\n" {
		t.Errorf("get after the human set = %q", out)
	}
}

// F-0785 crit. 9: an agent does not turn the spec review off or on.
func TestSettingsSpecReviewRefusesAgent(t *testing.T) {
	projDir, _ := settingsProject(t, "[gates]\nspec_review = \"required\"\n")
	rc := filepath.Join(projDir, ".cernerc")
	before, _ := os.ReadFile(rc)
	t.Setenv("CERNE_ACTOR", "agent")
	for _, args := range [][]string{
		{"settings", "set", "gates.spec_review", "off", "--scope", "project", "--dir", projDir},
		{"settings", "unset", "gates.spec_review", "--scope", "project", "--dir", projDir},
	} {
		if out, err := execCerne(t, args...); !errors.Is(err, app.ErrHumanGate) {
			t.Errorf("%v: err = %v (%s), want ErrHumanGate", args[1], err, out)
		}
		if after, _ := os.ReadFile(rc); string(after) != string(before) {
			t.Errorf("%v changed .cernerc:\n%s", args[1], after)
		}
	}
}
