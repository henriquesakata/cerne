package project

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const baseCernerc = "project_id = \"p\"\nbackend = \"b\"\ndefault_scope = \"\"\n"

// settingsFixture writes a project (.cernerc = baseCernerc + project, or no
// .cernerc at all when noProject) and a host settings.toml (absent when host
// is empty) under a private CERNE_CONFIG_DIR, returning both dirs.
func settingsFixture(t *testing.T, project, host string, noProject bool) (projDir, hostDir string) {
	t.Helper()
	projDir, hostDir = t.TempDir(), t.TempDir()
	t.Setenv("CERNE_CONFIG_DIR", hostDir)
	if !noProject {
		writeCernerc(t, projDir, baseCernerc+project)
	}
	if host != "" {
		if err := os.WriteFile(filepath.Join(hostDir, "settings.toml"), []byte(host), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return projDir, hostDir
}

func findSetting(t *testing.T, v SettingsView, id string) ResolvedSetting {
	t.Helper()
	for _, s := range v.Settings {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("setting %s not in view %+v", id, v.Settings)
	return ResolvedSetting{}
}

// TestSettingsRegistryDeclaresCapabilities pins F-0314 criterion 9: the
// registry declares the wiki, graph and mindmap capability keys.
func TestSettingsRegistryDeclaresCapabilities(t *testing.T) {
	byID := map[string]Setting{}
	for _, s := range settingsRegistry {
		byID[s.ID] = s
	}
	for _, id := range []string{"graph.enabled", "mindmap.enabled", "wiki.enabled"} {
		s, ok := byID[id]
		if !ok {
			t.Errorf("registry lacks %s", id)
			continue
		}
		if s.Type != "bool" || s.Default != true || !slices.Equal(s.Scopes, []string{ScopeProject, ScopeHost}) || s.Title == "" || s.Description == "" {
			t.Errorf("%s = %+v, want bool, default true, scopes [project host], a title and a description", id, s)
		}
	}
	// F-0325: the channel's human display name is the person's, not the
	// project's — host scope only — and is resolved at use when empty.
	if s := byID["channel.human_name"]; s.Type != "string" || s.Default != "" || !slices.Equal(s.Scopes, []string{ScopeHost}) || s.Title == "" || s.Description == "" {
		t.Errorf("channel.human_name = %+v, want string, default \"\", scopes [host], a title and a description", s)
	}
	// Critic C9: a key nothing consumes yet must not claim an effect. Every
	// capability key is wired now (F-0315 graph, F-0316 wiki); a new unwired
	// key, its description and this list change together.
	unwired := map[string]bool{}
	for id, s := range byID {
		if got := strings.HasPrefix(s.Description, "Not wired yet"); got != unwired[id] {
			t.Errorf("%s description %q: says not wired = %v, want %v", id, s.Description, got, unwired[id])
		}
	}
}

// TestChannelHumanNameLabel pins F-0333 criteria 1, 2 and 4: the label says
// the name is yours, on every project, not the project's, with its fallback —
// in that order — and the key's id, scope, type and default stay as stored.
func TestChannelHumanNameLabel(t *testing.T) {
	var s Setting
	for _, r := range settingsRegistry {
		if r.ID == "channel.human_name" {
			s = r
		}
	}
	if s.Title != "Your name in the channel" {
		t.Errorf("title = %q, want %q", s.Title, "Your name in the channel")
	}
	at := -1
	for _, part := range []string{"you send", "every project", "not the project's name", "“Project name”", "OS user"} {
		i := strings.Index(s.Description, part)
		if i <= at {
			t.Errorf("description %q: %q missing or out of order", s.Description, part)
		}
		at = i
	}
	// Critic C5: the CLI prints this text too, so it names no screen of its own.
	if strings.Contains(s.Description, "this screen") {
		t.Errorf("description %q points at \"this screen\"; the CLI shares it", s.Description)
	}
	if s.ID != "channel.human_name" || !slices.Equal(s.Scopes, []string{ScopeHost}) || s.Type != "string" || s.Default != "" {
		t.Errorf("channel.human_name = %+v, want id, scopes [host], string and default \"\" unchanged", s)
	}
}

// TestWikiEnabled pins the one read of wiki.enabled every F-0316 consumer
// shares: project > host > default, an invalid value or an unreadable scope
// file falling through — and never silently: the warning names the scope, the
// file and the value used instead.
func TestWikiEnabled(t *testing.T) {
	cases := []struct {
		name, project, host string
		want                bool
		warn                string // "" = none; %p = the project .cernerc, %h = the host settings.toml
	}{
		{"nothing set", "", "", true, ""},
		{"project off", "[wiki]\nenabled = false\n", "", false, ""},
		{"host off", "", "[wiki]\nenabled = false\n", false, ""},
		{"project on over host off", "[wiki]\nenabled = true\n", "[wiki]\nenabled = false\n", true, ""},
		{"invalid project over host off", "[wiki]\nenabled = \"talvez\"\n", "[wiki]\nenabled = false\n", false,
			"warning: wiki.enabled invalid in project scope (%p); using host false"},
		{"malformed host file", "", "[wiki]\nenabled = false\n[graph\n", true,
			"warning: wiki.enabled unreadable in host scope (%h); using default true"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projDir, hostDir := settingsFixture(t, tc.project, tc.host, false)
			want := strings.NewReplacer("%p", filepath.Join(projDir, ".cernerc"), "%h", filepath.Join(hostDir, "settings.toml")).Replace(tc.warn)
			got, warn := WikiEnabled(projDir)
			if got != tc.want || warn != want {
				t.Errorf("WikiEnabled = %v, %q; want %v, %q", got, warn, tc.want, want)
			}
		})
	}
}

// TestResolveSettings pins F-0314 criteria 2 and 3: project > host > default,
// with the winning scope reported, for a key set in zero, one and two scopes.
func TestResolveSettings(t *testing.T) {
	cases := []struct {
		name       string
		project    string
		host       string
		noProject  bool
		wantValue  bool
		wantOrigin string
	}{
		{"no scope", "", "", false, true, OriginDefault},
		{"host only", "", "[mindmap]\nenabled = false\n", false, false, ScopeHost},
		{"project only", "[mindmap]\nenabled = false\n", "", false, false, ScopeProject},
		{"project over host", "[mindmap]\nenabled = true\n", "[mindmap]\nenabled = false\n", false, true, ScopeProject},
		{"no .cernerc", "", "[mindmap]\nenabled = false\n", true, false, ScopeHost},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projDir, hostDir := settingsFixture(t, tc.project, tc.host, tc.noProject)
			view := ResolveSettings(projDir)
			got := findSetting(t, view, "mindmap.enabled")
			if got.Value != tc.wantValue || got.Origin != tc.wantOrigin {
				t.Errorf("mindmap.enabled = %v from %s, want %v from %s", got.Value, got.Origin, tc.wantValue, tc.wantOrigin)
			}
			if other := findSetting(t, view, "graph.enabled"); other.Value != true || other.Origin != OriginDefault {
				t.Errorf("graph.enabled = %v from %s, want the default", other.Value, other.Origin)
			}
			if got := view.Files[ScopeHost]; got != filepath.Join(hostDir, "settings.toml") {
				t.Errorf("files[host] = %q", got)
			}
			wantProj := filepath.Join(projDir, ".cernerc")
			if tc.noProject {
				wantProj = ""
			}
			if got := view.Files[ScopeProject]; got != wantProj {
				t.Errorf("files[project] = %q, want %q", got, wantProj)
			}
		})
	}
}

// TestResolveSettingsIsolatesBadValues (critic C3): a stored value outside
// the key's type affects that key only. It is reported on the key, with its
// scope, file and raw text, and the key falls through to the next valid
// scope, then the default; every other key resolves as usual. A bad value in
// a scope the winner outranks is still reported, never masked.
func TestResolveSettingsIsolatesBadValues(t *testing.T) {
	cases := []struct {
		name, project, host  string
		key                  string
		wantValue            bool
		wantOrigin, badScope string
	}{
		{"bad host value, default wins", "", "[wiki]\nenabled = \"no\"\n", "wiki.enabled", true, OriginDefault, ScopeHost},
		{"bad project value, host wins", "[wiki]\nenabled = \"no\"\n", "[wiki]\nenabled = false\n", "wiki.enabled", false, ScopeHost, ScopeProject},
		{"bad host value under a project value", "[wiki]\nenabled = true\n", "[wiki]\nenabled = 1\n", "wiki.enabled", true, ScopeProject, ScopeHost},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projDir, hostDir := settingsFixture(t, "[mindmap]\nenabled = false\n"+tc.project, tc.host, false)
			view := ResolveSettings(projDir)
			got := findSetting(t, view, tc.key)
			if got.Value != tc.wantValue || got.Origin != tc.wantOrigin {
				t.Errorf("%s = %v from %s, want %v from %s", tc.key, got.Value, got.Origin, tc.wantValue, tc.wantOrigin)
			}
			files := map[string]string{ScopeProject: filepath.Join(projDir, ".cernerc"), ScopeHost: filepath.Join(hostDir, "settings.toml")}
			if len(got.Invalid) != 1 || got.Invalid[0].Scope != tc.badScope || got.Invalid[0].File != files[tc.badScope] ||
				got.Invalid[0].Raw == "" || !strings.Contains(got.Invalid[0].Error, ErrInvalidSettingValue.Error()) {
				t.Errorf("%s invalid = %+v, want one %s problem with file, raw and error", tc.key, got.Invalid, tc.badScope)
			}
			if m := findSetting(t, view, "mindmap.enabled"); m.Value != false || m.Origin != ScopeProject || len(m.Invalid) != 0 {
				t.Errorf("unrelated mindmap.enabled = %+v, want false from project, clean", m)
			}
			if len(view.Errors) != 0 {
				t.Errorf("file-level errors = %+v, want none", view.Errors)
			}
		})
	}
}

// TestResolveSettingsIgnoresUndeclaredScope (F-0333, critic C2): a value
// stored in a scope the key does not declare — a committed .cernerc naming
// the host-only channel.human_name — is never applied: it is reported as
// invalid with the scope refusal, and the key resolves from its own scopes.
func TestResolveSettingsIgnoresUndeclaredScope(t *testing.T) {
	projDir, _ := settingsFixture(t, "[channel]\nhuman_name = \"Bob\"\n", "[channel]\nhuman_name = \"Ana\"\n", false)
	got := findSetting(t, ResolveSettings(projDir), "channel.human_name")
	if got.Value != "Ana" || got.Origin != ScopeHost || !maps.Equal(got.Stored, map[string]any{ScopeHost: "Ana"}) {
		t.Errorf("channel.human_name = %v from %s, stored %v; want Ana from host, only host stored", got.Value, got.Origin, got.Stored)
	}
	want := []SettingProblem{{Scope: ScopeProject, File: filepath.Join(projDir, ".cernerc"), Raw: `"Bob"`, Error: `unknown scope "project" (allowed: host)`}}
	if !slices.Equal(got.Invalid, want) {
		t.Errorf("invalid = %+v, want %+v", got.Invalid, want)
	}
}

// TestResolveSettingsSkipsUnreadableFile (critic C2/C3): a malformed file
// empties its scope for every key and is reported once, file-level; the other
// scope still resolves. A .cernerc that is valid TOML but does not fit the
// Config struct is no settings problem at all.
func TestResolveSettingsSkipsUnreadableFile(t *testing.T) {
	cases := []struct {
		name, project, host string
		badScope            string
		wantMindmap         bool
		wantOrigin          string
	}{
		{"malformed host", "[mindmap]\nenabled = false\n", "[x", ScopeHost, false, ScopeProject},
		{"malformed project", "[mindmap\n", "[mindmap]\nenabled = false\n", ScopeProject, false, ScopeHost},
		{"typed-invalid .cernerc", "okf = \"yes\"\n[mindmap]\nenabled = false\n", "", "", false, ScopeProject},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _ := settingsFixture(t, tc.project, tc.host, false)
			view := ResolveSettings(projDir)
			if m := findSetting(t, view, "mindmap.enabled"); m.Value != tc.wantMindmap || m.Origin != tc.wantOrigin {
				t.Errorf("mindmap.enabled = %v from %s, want %v from %s", m.Value, m.Origin, tc.wantMindmap, tc.wantOrigin)
			}
			if tc.badScope == "" {
				if len(view.Errors) != 0 {
					t.Errorf("errors = %+v, want none", view.Errors)
				}
				return
			}
			if len(view.Errors) != 1 || view.Errors[0].Scope != tc.badScope || view.Errors[0].File != view.Files[tc.badScope] || view.Errors[0].Error == "" {
				t.Errorf("errors = %+v, want one %s file-level problem", view.Errors, tc.badScope)
			}
		})
	}
}

// TestSetSettingProjectMinimalDiff pins F-0314 criterion 4: a project write
// lands in .cernerc as one changed line; order, comments, indentation and
// every other key come out byte-identical, and the host file is not created.
func TestSetSettingProjectMinimalDiff(t *testing.T) {
	projDir, hostDir := settingsFixture(t, "", "", true)
	writeCernerc(t, projDir, editFixture)

	if err := SetSetting(projDir, "mindmap.enabled", ScopeProject, "false"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	removed, added := changedLines(editFixture, string(got))
	if len(removed) != 1 || len(added) != 1 || added[0] != "    enabled = false   # keep me\n" {
		t.Errorf("diff = -%q +%q, want exactly the enabled line changed", removed, added)
	}
	if _, err := os.Stat(filepath.Join(hostDir, "settings.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("project write touched the host file: %v", err)
	}
}

// TestSetSettingHostLeavesRepoUntouched pins F-0314 criterion 5: a host write
// goes to <CERNE_CONFIG_DIR>/settings.toml (creating the dir) and changes
// nothing in the project directory.
func TestSetSettingHostLeavesRepoUntouched(t *testing.T) {
	projDir, _ := settingsFixture(t, "", "", true)
	writeCernerc(t, projDir, editFixture)
	hostDir := filepath.Join(t.TempDir(), "absent", "cerne")
	t.Setenv("CERNE_CONFIG_DIR", hostDir)
	before := snapshotDir(t, projDir)

	if err := SetSetting(projDir, "wiki.enabled", ScopeHost, "false"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if after := snapshotDir(t, projDir); !maps.Equal(before, after) {
		t.Errorf("project dir changed: before %v, after %v", before, after)
	}
	host, err := os.ReadFile(filepath.Join(hostDir, "settings.toml"))
	if err != nil || string(host) != "[wiki]\nenabled = false\n" {
		t.Errorf("host settings.toml = %q (%v), want [wiki] enabled = false", host, err)
	}
	view := ResolveSettings(projDir)
	if got := findSetting(t, view, "wiki.enabled"); got.Value != false || got.Origin != ScopeHost {
		t.Errorf("wiki.enabled = %v from %s, want false from host", got.Value, got.Origin)
	}
}

// TestSetSettingRefusesInvalid pins F-0314 criterion 6: an unknown key, a
// value outside the type, a scope outside the declared ones or a layout the
// editor cannot rewrite is a named sentinel, and neither file changes.
func TestSetSettingRefusesInvalid(t *testing.T) {
	cases := []struct {
		name, project, id, scope, raw string
		noProject                     bool
		want                          error
	}{
		{"unknown key", "", "nope.enabled", ScopeProject, "false", false, ErrUnknownSetting},
		{"yes", "", "wiki.enabled", ScopeProject, "yes", false, ErrInvalidSettingValue},
		{"1", "", "wiki.enabled", ScopeHost, "1", false, ErrInvalidSettingValue},
		{"quoted JSON string", "", "wiki.enabled", ScopeHost, `"false"`, false, ErrInvalidSettingValue},
		{"undeclared scope", "", "wiki.enabled", "global", "false", false, ErrSettingScope},
		{"dotted layout", "wiki.enabled = true\n", "wiki.enabled", ScopeProject, "false", false, ErrConfigLayout},
		{"no project", "", "wiki.enabled", ScopeProject, "false", true, ErrNoProject},
		{"malformed project file", "[x\n", "wiki.enabled", ScopeProject, "false", false, ErrConfigParse},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := "[graph]\nenabled = true # mine\n"
			projDir, hostDir := settingsFixture(t, tc.project, host, tc.noProject)
			before := snapshotDir(t, projDir)

			err := SetSetting(projDir, tc.id, tc.scope, tc.raw)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if after := snapshotDir(t, projDir); !maps.Equal(before, after) {
				t.Errorf("project dir changed on refusal")
			}
			if got, _ := os.ReadFile(filepath.Join(hostDir, "settings.toml")); string(got) != host {
				t.Errorf("host file changed on refusal: %q", got)
			}
		})
	}
}

// snapshotDir maps each regular file name in dir to its content.
func snapshotDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	snap := map[string]string{}
	for _, e := range entries {
		data, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		snap[e.Name()] = string(data)
	}
	return snap
}

// TestUnsetSettingRestoresLowerScope: removing the project value hands the key
// back to the host scope as one removed line; the host file is untouched.
func TestUnsetSettingRestoresLowerScope(t *testing.T) {
	host := "[mindmap]\nenabled = false\n"
	projDir, hostDir := settingsFixture(t, "[mindmap]\n# team choice\nenabled = true\n", host, false)
	before, _ := os.ReadFile(filepath.Join(projDir, ".cernerc"))

	if err := UnsetSetting(projDir, "mindmap.enabled", ScopeProject); err != nil {
		t.Fatalf("UnsetSetting: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if removed, added := changedLines(string(before), string(after)); len(removed) != 1 || len(added) != 0 || removed[0] != "enabled = true\n" {
		t.Errorf("diff = -%q +%q, want exactly the enabled line removed", removed, added)
	}
	if got, _ := os.ReadFile(filepath.Join(hostDir, "settings.toml")); string(got) != host {
		t.Errorf("host file changed: %q", got)
	}
	view := ResolveSettings(projDir)
	if got := findSetting(t, view, "mindmap.enabled"); got.Value != false || got.Origin != ScopeHost {
		t.Errorf("mindmap.enabled = %v from %s, want false from host", got.Value, got.Origin)
	}
}

// TestUnsetSettingAbsentIsNoop (critic C11): unsetting a key a scope does
// not hold is ErrSettingNotSet and writes nothing (no host file or dir
// appears), in a missing file and in one that lacks the key; unknown keys
// and scopes are refused.
func TestUnsetSettingAbsentIsNoop(t *testing.T) {
	projDir, _ := settingsFixture(t, "", "", false)
	hostDir := filepath.Join(t.TempDir(), "absent")
	t.Setenv("CERNE_CONFIG_DIR", hostDir)
	before := snapshotDir(t, projDir)

	for _, scope := range []string{ScopeProject, ScopeHost} {
		if err := UnsetSetting(projDir, "wiki.enabled", scope); !errors.Is(err, ErrSettingNotSet) {
			t.Fatalf("UnsetSetting %s: err = %v, want ErrSettingNotSet", scope, err)
		}
	}
	if after := snapshotDir(t, projDir); !maps.Equal(before, after) {
		t.Errorf("project dir changed by a no-op unset")
	}
	if _, err := os.Stat(hostDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no-op host unset created %s (%v)", hostDir, err)
	}
	if err := UnsetSetting(projDir, "nope.enabled", ScopeHost); !errors.Is(err, ErrUnknownSetting) {
		t.Errorf("unknown key: err = %v, want ErrUnknownSetting", err)
	}
	if err := UnsetSetting(projDir, "wiki.enabled", "global"); !errors.Is(err, ErrSettingScope) || err.Error() != `unknown scope "global" (allowed: project, host)` {
		t.Errorf("undeclared scope: err = %v, want ErrSettingScope reading unknown scope", err)
	}
}

// TestSetSettingConcurrentWritersAllLand pins git's lockfile discipline on
// settings writes (C1): concurrent writers of distinct keys of one file, as
// the ui fires them back to back, serialize instead of losing updates.
func TestSetSettingConcurrentWritersAllLand(t *testing.T) {
	projDir, hostDir := settingsFixture(t, "", "", false)
	files := map[string]string{
		ScopeProject: filepath.Join(projDir, ".cernerc"),
		ScopeHost:    filepath.Join(hostDir, "settings.toml"),
	}
	ids := []string{"graph.enabled", "mindmap.enabled", "wiki.enabled"}
	for round := range 20 {
		want := round%2 == 1
		var wg sync.WaitGroup
		errs := make(chan error, len(ids)*len(files))
		for _, id := range ids {
			for scope := range files {
				wg.Add(1)
				go func() {
					defer wg.Done()
					errs <- SetSetting(projDir, id, scope, strconv.FormatBool(want))
				}()
			}
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("round %d: SetSetting: %v", round, err)
			}
		}
		for scope, path := range files {
			m, err := readTOMLFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range ids {
				table, key, _ := strings.Cut(id, ".")
				tbl, _ := m[table].(map[string]any)
				if got := tbl[key]; got != want {
					t.Fatalf("round %d: %s %s = %v, want %v (a concurrent write was lost)", round, scope, id, got, want)
				}
			}
		}
	}
	for _, path := range files {
		if _, err := os.Stat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s.lock left behind (%v)", path, err)
		}
	}
}

// TestConfigWritersRefuseAHeldLock: a lock another writer holds past the wait
// is ErrConfigBusy for every writer (set, unset, llm mode); the file stays
// as it was and the foreign lock is left alone. A writer's own failure
// removes its lock.
func TestConfigWritersRefuseAHeldLock(t *testing.T) {
	prev := configLockTimeout
	configLockTimeout = 50 * time.Millisecond
	t.Cleanup(func() { configLockTimeout = prev })
	projDir, hostDir := settingsFixture(t, "[graph]\nenabled = true\n", "[graph]\nenabled = true\n", false)
	host, cernerc := filepath.Join(hostDir, "settings.toml"), filepath.Join(projDir, ".cernerc")
	before := map[string]string{}
	for _, p := range []string{host, cernerc} {
		data, _ := os.ReadFile(p)
		before[p] = string(data)
		if err := os.WriteFile(p+".lock", []byte("held"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, write := range map[string]func() error{
		"set":      func() error { return SetSetting(projDir, "graph.enabled", ScopeHost, "false") },
		"unset":    func() error { return UnsetSetting(projDir, "graph.enabled", ScopeProject) },
		"llm mode": func() error { return SetLLMMode(projDir, "claude-cli") },
	} {
		if err := write(); !errors.Is(err, ErrConfigBusy) || !strings.HasPrefix(err.Error(), filepath.Dir(host)) && !strings.HasPrefix(err.Error(), projDir) {
			t.Errorf("%s under a held lock: err = %v, want ErrConfigBusy naming the given path", name, err)
		}
	}
	for p, want := range before {
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Errorf("%s changed under a held lock: %q", p, got)
		}
		if lock, _ := os.ReadFile(p + ".lock"); string(lock) != "held" {
			t.Errorf("%s.lock = %q, want the foreign lock untouched", p, lock)
		}
		os.Remove(p + ".lock")
	}

	if err := os.WriteFile(host, []byte("graph.enabled = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Messages name the path the user knows, not its symlink-resolved form
	// (t.TempDir sits under /var -> /private/var on macOS).
	if err := SetSetting(projDir, "graph.enabled", ScopeHost, "false"); !errors.Is(err, ErrConfigLayout) || !strings.HasPrefix(err.Error(), host+": ") {
		t.Fatalf("err = %v, want ErrConfigLayout naming %s", err, host)
	}
	if _, err := os.Stat(host + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("refused write left its lock behind (%v)", err)
	}
}

// TestSetThenUnsetRestoresFile (critic C6): set then unset of a key the file
// did not hold gives the file back byte for byte, like git config --unset.
func TestSetThenUnsetRestoresFile(t *testing.T) {
	for name, content := range map[string]string{"plain": baseCernerc, "commented": editFixture, "CRLF": crlf(editFixture)} {
		for _, scope := range []string{ScopeProject, ScopeHost} {
			t.Run(name+"/"+scope, func(t *testing.T) {
				projDir, hostDir := settingsFixture(t, "", "", true)
				writeCernerc(t, projDir, content)
				path := map[string]string{ScopeProject: filepath.Join(projDir, ".cernerc"), ScopeHost: filepath.Join(hostDir, "settings.toml")}[scope]
				if scope == ScopeHost {
					if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				for _, id := range []string{"wiki.enabled", "graph.enabled"} {
					if err := SetSetting(projDir, id, scope, "false"); err != nil {
						t.Fatalf("set %s: %v", id, err)
					}
				}
				for _, id := range []string{"graph.enabled", "wiki.enabled"} {
					if err := UnsetSetting(projDir, id, scope); err != nil {
						t.Fatalf("unset %s: %v", id, err)
					}
				}
				if got, _ := os.ReadFile(path); string(got) != content {
					removed, added := changedLines(content, string(got))
					t.Errorf("file after set+unset differs: -%q +%q", removed, added)
				}
			})
		}
	}
}

// TestConfigWritesKeepModeAndFollowSymlinks (critic C7): a rewrite keeps the
// file's mode bits (a new file gets 0644, as git checks one out) and writes
// through a symlink to its target, keeping the link: true of the settings
// writers and of WriteFileAtomic (SaveConfig, docs.lock).
func TestConfigWritesKeepModeAndFollowSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX mode bits and symlinks")
	}
	modeOf := func(p string) os.FileMode {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return fi.Mode().Perm()
	}
	for _, mode := range []os.FileMode{0o644, 0o640} {
		projDir, _ := settingsFixture(t, "", "", false)
		cernerc := filepath.Join(projDir, ".cernerc")
		if err := os.Chmod(cernerc, mode); err != nil {
			t.Fatal(err)
		}
		if err := SetSetting(projDir, "wiki.enabled", ScopeProject, "false"); err != nil {
			t.Fatal(err)
		}
		if got := modeOf(cernerc); got != mode {
			t.Errorf("SetSetting: .cernerc mode %v, want %v kept", got, mode)
		}
		if err := SetLLMMode(projDir, "claude-cli"); err != nil {
			t.Fatal(err)
		}
		if err := SaveConfig(projDir, Config{ProjectID: "p", Backend: "b"}); err != nil {
			t.Fatal(err)
		}
		if got := modeOf(cernerc); got != mode {
			t.Errorf("SetLLMMode+SaveConfig: .cernerc mode %v, want %v kept", got, mode)
		}
	}

	projDir, hostDir := t.TempDir(), t.TempDir()
	t.Setenv("CERNE_CONFIG_DIR", hostDir)
	if err := SaveConfig(projDir, Config{ProjectID: "p", Backend: "b"}); err != nil {
		t.Fatal(err)
	}
	if err := SetSetting(projDir, "wiki.enabled", ScopeHost, "false"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(projDir, ".cernerc"), filepath.Join(hostDir, "settings.toml")} {
		if got := modeOf(p); got != 0o644 {
			t.Errorf("new %s mode %v, want 0644", filepath.Base(p), got)
		}
	}

	dotfiles := t.TempDir()
	target := filepath.Join(dotfiles, "settings.toml")
	if err := os.WriteFile(target, []byte("[graph]\nenabled = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(hostDir, "settings.toml")
	os.Remove(link)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := SetSetting(projDir, "graph.enabled", ScopeHost, "false"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("host settings.toml is no longer a symlink (%v)", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "[graph]\nenabled = false\n" {
		t.Errorf("symlink target = %q, want the write to land there", got)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dotfiles, "*.lock")); len(leftovers) != 0 {
		t.Errorf("lock left behind: %v", leftovers)
	}

	cernercTarget := filepath.Join(dotfiles, "cernerc")
	if err := os.Rename(filepath.Join(projDir, ".cernerc"), cernercTarget); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(cernercTarget, filepath.Join(projDir, ".cernerc")); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(projDir, Config{ProjectID: "q", Backend: "b"}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(filepath.Join(projDir, ".cernerc")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("SaveConfig replaced the .cernerc symlink (%v)", err)
	}
	if got, _ := os.ReadFile(cernercTarget); !strings.Contains(string(got), `project_id = "q"`) {
		t.Errorf("SaveConfig did not write through the symlink: %q", got)
	}
}

// TestResolveSettingsReportsEveryScopeValue: the view carries the valid value
// each scope stores for a key, so the value a higher scope overrides stays
// visible (git config --list --show-scope; F-0315's scope switch). Invalid
// values stay out of it, in Invalid.
func TestResolveSettingsReportsEveryScopeValue(t *testing.T) {
	cases := []struct {
		name, project, host string
		want                map[string]any
		wantValue           bool
		wantOrigin          string
	}{
		{"both scopes", "[mindmap]\nenabled = true\n", "[mindmap]\nenabled = false\n", map[string]any{ScopeProject: true, ScopeHost: false}, true, ScopeProject},
		{"host only", "", "[mindmap]\nenabled = false\n", map[string]any{ScopeHost: false}, false, ScopeHost},
		{"invalid host left out", "[mindmap]\nenabled = true\n", "[mindmap]\nenabled = \"no\"\n", map[string]any{ScopeProject: true}, true, ScopeProject},
		{"no scope", "", "", nil, true, OriginDefault},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _ := settingsFixture(t, tc.project, tc.host, false)
			got := findSetting(t, ResolveSettings(projDir), "mindmap.enabled")
			if !maps.Equal(got.Stored, tc.want) || got.Value != tc.wantValue || got.Origin != tc.wantOrigin {
				t.Errorf("mindmap.enabled = %v from %s, stored %v; want %v from %s, stored %v", got.Value, got.Origin, got.Stored, tc.wantValue, tc.wantOrigin, tc.want)
			}
		})
	}
}

// withStringSetting adds a string-typed test key to the registry for one test.
func withStringSetting(t *testing.T) {
	t.Helper()
	saved := settingsRegistry
	settingsRegistry = append(slices.Clone(saved), Setting{
		ID: "test.name", Title: "Name", Type: "string", Default: "",
		Scopes: []string{ScopeProject, ScopeHost}, Description: "test key",
	})
	t.Cleanup(func() { settingsRegistry = saved })
}

// TestResolveSettingsStringType (F-0325): a string key takes a stored string;
// a bool stored under it is skipped as invalid, like a string under a bool.
func TestResolveSettingsStringType(t *testing.T) {
	withStringSetting(t)
	projDir, _ := settingsFixture(t, "[test]\nname = true\n", "[test]\nname = \"Henrique\"\n", false)
	r := findSetting(t, ResolveSettings(projDir), "test.name")
	if r.Value != "Henrique" || r.Origin != ScopeHost {
		t.Fatalf("test.name = %v from %s, want Henrique from host", r.Value, r.Origin)
	}
	if len(r.Invalid) != 1 || r.Invalid[0].Scope != ScopeProject || r.Invalid[0].Raw != "true" {
		t.Fatalf("invalid = %+v, want the project bool", r.Invalid)
	}
}

// TestSetSettingStringValue: a string round-trips through both write paths;
// empty, multi-line, over-64-rune or non-string values are refused and write
// nothing.
func TestSetSettingStringValue(t *testing.T) {
	withStringSetting(t)
	projDir, hostDir := settingsFixture(t, "", "", false)
	if err := SetSetting(projDir, "test.name", ScopeHost, "Henrique Sakata"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if r := findSetting(t, ResolveSettings(projDir), "test.name"); r.Value != "Henrique Sakata" {
		t.Fatalf("value = %v", r.Value)
	}
	if err := SetSettingValue(projDir, "test.name", ScopeHost, "Ana"); err != nil {
		t.Fatalf("SetSettingValue: %v", err)
	}
	before, _ := os.ReadFile(filepath.Join(hostDir, "settings.toml"))
	for name, v := range map[string]any{
		"empty":    "",
		"blank":    "   ",
		"newline":  "a\nb",
		"65 runes": strings.Repeat("ã", 65),
		"bool":     true,
		"number":   float64(3),
	} {
		if err := SetSettingValue(projDir, "test.name", ScopeHost, v); !errors.Is(err, ErrInvalidSettingValue) {
			t.Errorf("%s: err = %v, want ErrInvalidSettingValue", name, err)
		}
	}
	if err := SetSettingValue(projDir, "wiki.enabled", ScopeHost, "false"); !errors.Is(err, ErrInvalidSettingValue) {
		t.Errorf("string under a bool key: err = %v", err)
	}
	if err := SetSettingValue(projDir, "test.name", ScopeHost, strings.Repeat("ã", 64)); err != nil {
		t.Errorf("64 runes refused: %v", err)
	}
	if err := SetSettingValue(projDir, "test.name", ScopeHost, "Ana"); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(filepath.Join(hostDir, "settings.toml")); string(after) != string(before) {
		t.Errorf("host file = %q, want %q", after, before)
	}
}

// TestSettingsRegistryHasPtBRCatalog (F-0315, critic C12): the settings
// screen translates a key's title and description through a pt-BR catalog
// keyed by the English source text (ui/src/i18n.tsx, settings.text). A
// registry text with no entry there silently falls back to English in the
// pt-BR UI, so a registry change and its translation land together.
func TestSettingsRegistryHasPtBRCatalog(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "ui", "src", "i18n.tsx"))
	if err != nil {
		t.Fatal(err)
	}
	pt, _, ok := strings.Cut(string(src), "export type Messages")
	if !ok {
		t.Fatal("i18n.tsx: no `export type Messages` after the pt-BR dictionary")
	}
	_, catalog, ok := strings.Cut(pt, "    text: {")
	if !ok {
		t.Fatal("i18n.tsx: no settings `text: {` catalog in the pt-BR dictionary")
	}
	catalog, _, _ = strings.Cut(catalog, "} as Record<string, string>")
	for _, s := range settingsRegistry {
		for _, text := range []string{s.Title, s.Description} {
			if !strings.Contains(catalog, "'"+text+"':") && !strings.Contains(catalog, `"`+text+`":`) {
				t.Errorf("%s: no pt-BR entry for %q in ui/src/i18n.tsx settings.text (quote the key)", s.ID, text)
			}
		}
	}
}

// TestNotesOnEdit (F-0366 crit. 8): hooks.notes_on_edit defaults on and the
// project scope wins over the host.
func TestNotesOnEdit(t *testing.T) {
	for _, tc := range []struct {
		name, project, host string
		want                bool
	}{
		{"default", "", "", true},
		{"project off", "[hooks]\nnotes_on_edit = false\n", "", false},
		{"host off", "", "[hooks]\nnotes_on_edit = false\n", false},
		{"project on over host off", "[hooks]\nnotes_on_edit = true\n", "[hooks]\nnotes_on_edit = false\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _ := settingsFixture(t, tc.project, tc.host, false)
			if got := NotesOnEdit(projDir); got != tc.want {
				t.Errorf("NotesOnEdit = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestUnreviewedMark: notes.unreviewed_mark is an integrations key, default on.
func TestUnreviewedMark(t *testing.T) {
	for _, tc := range []struct {
		name, project string
		want          bool
	}{
		{"default", "", true},
		{"project off", "[notes]\nunreviewed_mark = false\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _ := settingsFixture(t, tc.project, "", false)
			if got := UnreviewedMark(projDir); got != tc.want {
				t.Errorf("UnreviewedMark = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestNotesOnBash (F-0457 crit. 7): hooks.notes_on_bash defaults on and the
// project scope wins over the host.
func TestNotesOnBash(t *testing.T) {
	for _, tc := range []struct {
		name, project, host string
		want                bool
	}{
		{"default", "", "", true},
		{"project off", "[hooks]\nnotes_on_bash = false\n", "", false},
		{"host off", "", "[hooks]\nnotes_on_bash = false\n", false},
		{"project on over host off", "[hooks]\nnotes_on_bash = true\n", "[hooks]\nnotes_on_bash = false\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _ := settingsFixture(t, tc.project, tc.host, false)
			if got := NotesOnBash(projDir); got != tc.want {
				t.Errorf("NotesOnBash = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestPromptNotes (B-0020): hooks.prompt_notes defaults on and the project
// scope wins over the host.
func TestPromptNotes(t *testing.T) {
	for _, tc := range []struct {
		name, project, host string
		want                bool
	}{
		{"default", "", "", true},
		{"project off", "[hooks]\nprompt_notes = false\n", "", false},
		{"host off", "", "[hooks]\nprompt_notes = false\n", false},
		{"project on over host off", "[hooks]\nprompt_notes = true\n", "[hooks]\nprompt_notes = false\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _ := settingsFixture(t, tc.project, tc.host, false)
			if got := PromptNotes(projDir); got != tc.want {
				t.Errorf("PromptNotes = %v, want %v", got, tc.want)
			}
		})
	}
}

// F-0548 crit. 15: hooks.research_reminder defaults on, the project scope
// wins over the host, and the registry declares it as a bool of the
// integrations group in both scopes.
func TestResearchReminder(t *testing.T) {
	for _, tc := range []struct {
		name, project, host string
		want                bool
	}{
		{"default", "", "", true},
		{"project off", "[hooks]\nresearch_reminder = false\n", "", false},
		{"host off", "", "[hooks]\nresearch_reminder = false\n", false},
		{"project on over host off", "[hooks]\nresearch_reminder = true\n", "[hooks]\nresearch_reminder = false\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _ := settingsFixture(t, tc.project, tc.host, false)
			if got := ResearchReminder(projDir); got != tc.want {
				t.Errorf("ResearchReminder = %v, want %v", got, tc.want)
			}
		})
	}
	for _, s := range settingsRegistry {
		if s.ID != "hooks.research_reminder" {
			continue
		}
		if s.Type != "bool" || s.Default != true || s.Group != "integrations" || !slices.Equal(s.Scopes, []string{ScopeProject, ScopeHost}) || s.Title != "Research reminder" {
			t.Errorf("registry entry = %+v", s)
		}
		return
	}
	t.Error("hooks.research_reminder is not in the registry")
}

// F-0614 crit. 10: hooks.work_reminder defaults on, the project scope wins over
// the host, and the registry declares it as a bool of the integrations group in
// both scopes, saying that it costs a turn continuation.
func TestWorkReminder(t *testing.T) {
	for _, tc := range []struct {
		name, project, host string
		want                bool
	}{
		{"default", "", "", true},
		{"project off", "[hooks]\nwork_reminder = false\n", "", false},
		{"host off", "", "[hooks]\nwork_reminder = false\n", false},
		{"project on over host off", "[hooks]\nwork_reminder = true\n", "[hooks]\nwork_reminder = false\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _ := settingsFixture(t, tc.project, tc.host, false)
			if got := WorkReminder(projDir); got != tc.want {
				t.Errorf("WorkReminder = %v, want %v", got, tc.want)
			}
		})
	}
	for _, s := range settingsRegistry {
		if s.ID != "hooks.work_reminder" {
			continue
		}
		if s.Type != "bool" || s.Default != true || s.Group != "integrations" || !slices.Equal(s.Scopes, []string{ScopeProject, ScopeHost}) || s.Title != "Work reminder" ||
			!strings.Contains(s.Description, "turn continuation") ||
			!strings.Contains(s.Description, "more than two tool calls or with a file edit") { // F-0646 crit. 7
			t.Errorf("registry entry = %+v", s)
		}
		return
	}
	t.Error("hooks.work_reminder is not in the registry")
}

func TestSettingsRegistryGroups(t *testing.T) {
	want := map[string]string{
		"channel.human_name":       "general",
		"gates.gauntlet":           "process",
		"lint.stale_decision_days": "process",
		"lint.cli_output_language": "process",
		"graph.enabled":            "interface",
		"mindmap.enabled":          "interface",
		"wiki.enabled":             "interface",
		"hooks.notes_on_edit":      "integrations",
		"hooks.prompt_notes":       "integrations",
	}
	for _, s := range settingsRegistry {
		if !slices.Contains(settingGroups, s.Group) {
			t.Errorf("%s: group %q is not in settingGroups", s.ID, s.Group)
		}
		if w, ok := want[s.ID]; ok && s.Group != w {
			t.Errorf("%s: group %q, want %q", s.ID, s.Group, w)
		}
		delete(want, s.ID)
	}
	for id := range want {
		t.Errorf("registry lacks %s", id)
	}
}

// TestUpdateCheckSetting (F-0480 criterion 1): ui.update_check is a host
// setting, on by default; turned off in the host's settings.toml, the
// panel's release check is off for every project of the machine.
func TestUpdateCheckSetting(t *testing.T) {
	projDir, _ := settingsFixture(t, "", "", true)
	writeCernerc(t, projDir, editFixture)
	t.Setenv("CERNE_CONFIG_DIR", filepath.Join(t.TempDir(), "cerne"))
	s := findSetting(t, ResolveSettings(projDir), "ui.update_check")
	if s.Type != "bool" || s.Default != true || !slices.Equal(s.Scopes, []string{ScopeHost}) {
		t.Fatalf("ui.update_check = %+v, want a host-only bool on by default", s.Setting)
	}
	if !UpdateCheck(projDir) {
		t.Fatal("UpdateCheck is off with nothing stored")
	}
	if err := SetSetting(projDir, "ui.update_check", ScopeHost, "false"); err != nil {
		t.Fatal(err)
	}
	if UpdateCheck(projDir) {
		t.Fatal("UpdateCheck still on after ui.update_check = false on the host")
	}
	if err := SetSetting(projDir, "ui.update_check", ScopeProject, "false"); err == nil {
		t.Fatal("ui.update_check accepted the project scope")
	}
}

// TestUpdateNotifySetting (B-0158, F-0479 criterion 8): update.notify is a host bool in
// integrations, off by default; on in the host's settings, the session-start
// notice may ask for the latest release.
func TestUpdateNotifySetting(t *testing.T) {
	projDir, _ := settingsFixture(t, "", "", true)
	writeCernerc(t, projDir, editFixture)
	t.Setenv("CERNE_CONFIG_DIR", filepath.Join(t.TempDir(), "cerne"))
	s := findSetting(t, ResolveSettings(projDir), "update.notify")
	if s.Type != "bool" || s.Default != false || s.Group != "integrations" || !slices.Equal(s.Scopes, []string{ScopeHost}) {
		t.Fatalf("update.notify = %+v, want a host-only bool in integrations, off by default", s.Setting)
	}
	if UpdateNotify(projDir) {
		t.Fatal("UpdateNotify is on with nothing stored")
	}
	if err := SetSetting(projDir, "update.notify", ScopeHost, "true"); err != nil {
		t.Fatal(err)
	}
	if !UpdateNotify(projDir) {
		t.Fatal("UpdateNotify still off after update.notify = true on the host")
	}
	if err := SetSetting(projDir, "update.notify", ScopeProject, "true"); err == nil {
		t.Fatal("update.notify accepted the project scope")
	}
}

// TestAutoRefreshSetting (F-0477 crits. 6 and 12): hooks.auto_refresh is a bool
// in the integrations group, on by default, in both scopes, and the project
// scope wins over the host.
func TestAutoRefreshSetting(t *testing.T) {
	projDir, _ := settingsFixture(t, "", "", false)
	s := findSetting(t, ResolveSettings(projDir), "hooks.auto_refresh")
	if s.Type != "bool" || s.Default != true || s.Group != "integrations" || !slices.Equal(s.Scopes, []string{ScopeProject, ScopeHost}) {
		t.Fatalf("hooks.auto_refresh = %+v, want a bool on by default, in integrations, with both scopes", s.Setting)
	}
	for _, tc := range []struct {
		name, project, host string
		want                bool
	}{
		{"default", "", "", true},
		{"project off", "[hooks]\nauto_refresh = false\n", "", false},
		{"host off", "", "[hooks]\nauto_refresh = false\n", false},
		{"project on over host off", "[hooks]\nauto_refresh = true\n", "[hooks]\nauto_refresh = false\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _ := settingsFixture(t, tc.project, tc.host, false)
			if got := AutoRefresh(projDir); got != tc.want {
				t.Errorf("AutoRefresh = %v, want %v", got, tc.want)
			}
		})
	}
}
