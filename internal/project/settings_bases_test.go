package project

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const basesKey = "knowledge.bases"

// ownCernerc is a project whose own backend is git@h.example:o/own.git.
const ownCernerc = "project_id = \"p\"\nbackend = \"git@h.example:o/own.git\"\n"

func basesProject(t *testing.T, cernerc string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	writeCernerc(t, dir, cernerc)
	return dir
}

// F-0763 crit. 1: the key is a list of records, in order of priority.
func TestLinkedBasesSettingKeepsOrderAndSaveConfig(t *testing.T) {
	dir := basesProject(t, ownCernerc)
	raw := `[{"name":"plat","backend":"https://h.example/o/plat","components":"infra, ci"},{"name":"b-2","backend":"/srv/b.git","branch":"feature/cerne"}]`
	if err := SetSetting(dir, basesKey, ScopeProject, raw); err != nil {
		t.Fatal(err)
	}
	want := []LinkedBase{
		{Name: "plat", Backend: "https://h.example/o/plat", Branch: "main", Components: []string{"infra", "ci"}},
		{Name: "b-2", Backend: "/srv/b.git", Branch: "feature/cerne"},
	}
	got, err := LinkedBases(dir)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("LinkedBases = %+v, %v; want %+v", got, err, want)
	}
	cfg, _, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	if got, err := LinkedBases(dir); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("after SaveConfig: %+v, %v; want %+v", got, err, want)
	}
	// Still one line the editor rewrites, not [[knowledge.bases]].
	if err := SetSetting(dir, basesKey, ScopeProject, `[{"name":"plat","backend":"/srv/c.git"}]`); err != nil {
		t.Fatalf("set after SaveConfig: %v", err)
	}
}

// F-0763 crit. 1: without the key there are no bases.
func TestLinkedBasesNone(t *testing.T) {
	dir := basesProject(t, ownCernerc)
	if got, err := LinkedBases(dir); err != nil || got != nil {
		t.Fatalf("LinkedBases = %+v, %v; want none", got, err)
	}
}

// F-0763 crit. 4: a base puts outside text in front of the agent.
func TestLinkedBasesIsHumanOnly(t *testing.T) {
	if !SettingHumanOnly(basesKey) {
		t.Fatal("knowledge.bases must be HumanOnly")
	}
}

// F-0763 crit. 5: the same refusals on every write path of the registry.
func TestLinkedBasesRefusals(t *testing.T) {
	for _, tc := range []struct{ name, cernerc, rows, want string }{
		{"password", ownCernerc, `[{"name":"a","backend":"https://u:tok@h.example/o/r"}]`, "password"},
		{"token user", ownCernerc, `[{"name":"a","backend":"https://tok@h.example/o/r"}]`, "password"},
		{"own backend, same spelling", ownCernerc, `[{"name":"a","backend":"git@h.example:o/own.git"}]`, "own backend"},
		{"own backend, other spelling", ownCernerc, `[{"name":"a","backend":"https://H.example/o/own"}]`, "own backend"},
		{"linked twice", ownCernerc, `[{"name":"a","backend":"git@h.example:o/r.git"},{"name":"b","backend":"https://h.example/o/r","branch":"main"}]`, "already linked"},
		{"repeated name", ownCernerc, `[{"name":"a","backend":"/srv/a.git"},{"name":"a","backend":"/srv/b.git"}]`, "duplicate name"},
		{"upper case name", ownCernerc, `[{"name":"Plat","backend":"/srv/a.git"}]`, "lower-case"},
		{"digit first", ownCernerc, `[{"name":"1a","backend":"/srv/a.git"}]`, "lower-case"},
		{"underscore", ownCernerc, `[{"name":"a_b","backend":"/srv/a.git"}]`, "lower-case"},
		{"wiki", ownCernerc, `[{"name":"wiki","backend":"/srv/a.git"}]`, "reserved"},
		{"cerne", ownCernerc, `[{"name":"cerne","backend":"/srv/a.git"}]`, "reserved"},
		{"card", ownCernerc, `[{"name":"card","backend":"/srv/a.git"}]`, "reserved"},
		{"link", ownCernerc, `[{"name":"link","backend":"/srv/a.git"}]`, "reserved"},
		{"tighten", ownCernerc, `[{"name":"tighten","backend":"/srv/a.git"}]`, "reserved"},
		{"no backend", ownCernerc, `[{"name":"a"}]`, "backend is required"},
		{"bad branch", ownCernerc, `[{"name":"a","backend":"/srv/a.git","branch":"-x"}]`, "branch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := basesProject(t, tc.cernerc)
			err := SetSetting(dir, basesKey, ScopeProject, tc.rows)
			if !errors.Is(err, ErrInvalidSettingValue) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want ErrInvalidSettingValue naming %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "tok") && strings.Contains(err.Error(), "u:tok") {
				t.Fatalf("the refusal echoes the secret: %v", err)
			}
			if got, _ := os.ReadFile(filepath.Join(dir, ".cernerc")); string(got) != tc.cernerc {
				t.Fatalf("a refusal wrote .cernerc:\n%s", got)
			}
		})
	}
}

// F-0763 crit. 5: the project's own local backend, in any spelling, a path
// relative to the .cernerc folder on either side included.
func TestLinkedBasesOwnLocalBackend(t *testing.T) {
	root := t.TempDir()
	own := filepath.ToSlash(filepath.Join(root, "own.git"))
	if err := os.Mkdir(own, 0o755); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(root, "proj")
	if err := os.Mkdir(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ backend, linked string }{
		{own, "file://" + own + "/"},
		{"../own.git", own},
		{"../own.git", "file://" + own},
		{own, "../own.git"},
		{"../own.git", "../proj/../own.git"},
	} {
		writeCernerc(t, proj, "project_id = \"p\"\nbackend = \""+tc.backend+"\"\n")
		t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
		err := SetSetting(proj, basesKey, ScopeProject, `[{"name":"a","backend":"`+tc.linked+`"}]`)
		if !errors.Is(err, ErrInvalidSettingValue) || !strings.Contains(err.Error(), "own backend") {
			t.Errorf("backend %s, base %s: err = %v, want the own-backend refusal", tc.backend, tc.linked, err)
		}
	}
}

// F-0763 crit. 1: writing another key never loses what a person wrote in this
// one: a list SaveConfig cannot write back refuses the write.
func TestSaveConfigKeepsAHandWrittenList(t *testing.T) {
	for _, knowledge := range []string{
		"[knowledge]\nbases = [{name = \"a\", backend = \"/srv/a.git\", components = [\"x\", \"y\"]}]\n",
		"[knowledge]\nbases = \"x\"\n",
		"[knowledge]\nbases = [\"x\"]\n",
		"[knowledge]\nbases = [{name = \"a\", backend = \"/srv/a.git\", extra = \"y\"}]\n",
	} {
		dir := basesProject(t, ownCernerc+knowledge)
		cfg, _, err := LoadConfig(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := SaveConfig(dir, cfg); !errors.Is(err, ErrInvalidSettingValue) {
			t.Errorf("SaveConfig over %q = %v, want ErrInvalidSettingValue", knowledge, err)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, ".cernerc")); string(got) != ownCernerc+knowledge {
			t.Errorf("the file changed:\n%s", got)
		}
	}
}

// F-0768 crit. 9: a name that is itself an address is refused without being
// repeated: it may carry a password.
func TestBaseNameThatIsAnAddressIsNotRepeated(t *testing.T) {
	for _, name := range []string{"https://someone:hunter2@host.example/x.git", "someone:hunter2@host.example", "file://hunter2"} {
		err := checkBase(map[string]string{"name": name, "backend": "/srv/x.git"})
		if err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("checkBase(name %q) = %v", name, err)
		}
	}
	err := checkBase(map[string]string{"name": "Bad", "backend": "/srv/x.git"})
	if want := `name "Bad": want lower-case letters, digits and hyphens, starting with a letter`; err == nil || err.Error() != want {
		t.Errorf("checkBase(name Bad) = %v, want %q", err, want)
	}
}
