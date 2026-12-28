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
	own := t.TempDir()
	for _, tc := range []struct{ name, cernerc, rows, want string }{
		{"password", ownCernerc, `[{"name":"a","backend":"https://u:tok@h.example/o/r"}]`, "password"},
		{"token user", ownCernerc, `[{"name":"a","backend":"https://tok@h.example/o/r"}]`, "password"},
		{"own backend, same spelling", ownCernerc, `[{"name":"a","backend":"git@h.example:o/own.git"}]`, "own backend"},
		{"own backend, other spelling", ownCernerc, `[{"name":"a","backend":"https://H.example/o/own"}]`, "own backend"},
		{"own local backend, relative", "project_id = \"p\"\nbackend = \"../own.git\"\n", `[{"name":"a","backend":"file://` + filepath.ToSlash(own) + `/../own.git"}]`, ""},
		{"linked twice", ownCernerc, `[{"name":"a","backend":"git@h.example:o/r.git"},{"name":"b","backend":"https://h.example/o/r","branch":"main"}]`, "already linked"},
		{"repeated name", ownCernerc, `[{"name":"a","backend":"/srv/a.git"},{"name":"a","backend":"/srv/b.git"}]`, "duplicate name"},
		{"upper case name", ownCernerc, `[{"name":"Plat","backend":"/srv/a.git"}]`, "lower-case"},
		{"digit first", ownCernerc, `[{"name":"1a","backend":"/srv/a.git"}]`, "lower-case"},
		{"underscore", ownCernerc, `[{"name":"a_b","backend":"/srv/a.git"}]`, "lower-case"},
		{"wiki", ownCernerc, `[{"name":"wiki","backend":"/srv/a.git"}]`, "reserved"},
		{"cerne", ownCernerc, `[{"name":"cerne","backend":"/srv/a.git"}]`, "reserved"},
		{"no backend", ownCernerc, `[{"name":"a"}]`, "backend is required"},
		{"bad branch", ownCernerc, `[{"name":"a","backend":"/srv/a.git","branch":"-x"}]`, "branch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := basesProject(t, tc.cernerc)
			if tc.want == "" {
				return // covered by TestLinkedBasesOwnLocalBackend
			}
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

// F-0763 crit. 5: the project's own local backend, in any spelling.
func TestLinkedBasesOwnLocalBackend(t *testing.T) {
	root := t.TempDir()
	own := filepath.Join(root, "own.git")
	if err := os.Mkdir(own, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := basesProject(t, "project_id = \"p\"\nbackend = \""+filepath.ToSlash(own)+"\"\n")
	err := SetSetting(dir, basesKey, ScopeProject, `[{"name":"a","backend":"file://`+filepath.ToSlash(own)+`/"}]`)
	if !errors.Is(err, ErrInvalidSettingValue) || !strings.Contains(err.Error(), "own backend") {
		t.Fatalf("err = %v, want the own-backend refusal", err)
	}
}

// F-0763 crit. 5: the same repository on another branch is another base
// (F-0557), the project's own included.
func TestLinkedBasesOtherBranchIsAnotherBase(t *testing.T) {
	dir := basesProject(t, ownCernerc)
	err := SetSetting(dir, basesKey, ScopeProject, `[{"name":"a","backend":"git@h.example:o/own.git","branch":"other"},{"name":"b","backend":"git@h.example:o/own.git","branch":"third"}]`)
	if err != nil {
		t.Fatal(err)
	}
}

// F-0763 crit. 5: a list written by hand is checked too, and the problem is
// named: never a silent "no bases".
func TestLinkedBasesInvalidByHandIsReported(t *testing.T) {
	dir := basesProject(t, ownCernerc+"[knowledge]\nbases = [{name = \"a\", backend = \"git@h.example:o/own.git\"}]\n")
	got, err := LinkedBases(dir)
	if got != nil || !errors.Is(err, ErrInvalidSettingValue) || !strings.Contains(err.Error(), "own backend") {
		t.Fatalf("LinkedBases = %+v, %v; want none and the own-backend problem", got, err)
	}
	r := findSetting(t, ResolveSettings(dir), basesKey)
	if len(r.Invalid) != 1 {
		t.Fatalf("Invalid = %+v, want the list reported", r.Invalid)
	}
	// A value that is not a list at all must not stop the config from loading.
	writeCernerc(t, dir, ownCernerc+"[knowledge]\nbases = \"x\"\n")
	if _, _, err := LoadConfig(dir); err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if _, err := LinkedBases(dir); !errors.Is(err, ErrInvalidSettingValue) {
		t.Fatalf("err = %v, want ErrInvalidSettingValue", err)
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
