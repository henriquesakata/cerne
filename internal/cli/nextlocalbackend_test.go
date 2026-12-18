package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// localBackendProject is a project whose backend is a bare folder with no
// remote and which does not carry git.local_backend_ok.
func localBackendProject(t *testing.T) (projDir, origin string) {
	t.Helper()
	projDir, origin, _ = setupProject(t)
	if err := project.UnsetSetting(projDir, "git.local_backend_ok", project.ScopeProject); err != nil && !strings.Contains(err.Error(), "not set") {
		t.Fatal(err)
	}
	return projDir, origin
}

func setBackendForm(t *testing.T, projDir, backend string) {
	t.Helper()
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Backend = backend
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
}

// F-0643 crit. 1
func TestNextWarnsOfALocalBackendInFourPathForms(t *testing.T) {
	for _, form := range []string{"absolute", "relative", "home", "fileurl"} {
		t.Run(form, func(t *testing.T) {
			projDir, origin := localBackendProject(t)
			switch form {
			case "relative":
				rel, err := filepath.Rel(projDir, origin)
				if err != nil {
					t.Fatal(err)
				}
				setBackendForm(t, projDir, rel)
			case "home":
				t.Setenv("HOME", filepath.Dir(origin))
				setBackendForm(t, projDir, "~/"+filepath.Base(origin))
			case "fileurl":
				setBackendForm(t, projDir, "file://"+origin)
			}
			out, err := execCerne(t, "next", "--dir", projDir)
			if err != nil {
				t.Fatalf("next: %v\n%s", err, out)
			}
			for _, want := range []string{"The backend is a local folder with no remote", filepath.Base(origin), "only on this machine", "cerne backend move <url>", "git.local_backend_ok"} {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q:\n%s", want, out)
				}
			}
			if strings.Contains(out, "a person's act") {
				t.Errorf("the line must not call the move a person's act (the agent may run it):\n%s", out)
			}
		})
	}
}

// F-0643 crit. 2
func TestNextStaysQuietForARemoteBackend(t *testing.T) {
	projDir, origin := localBackendProject(t)
	// a local bare WITH a remote (an unreachable host): no warning, no network
	gitRun(t, origin, "remote", "add", "origin", "ssh://host.invalid/x.git")
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	if strings.Contains(out, "local folder with no remote") {
		t.Errorf("a backend with a remote warned:\n%s", out)
	}
}

// F-0643 crit. 3
func TestNextLocalBackendOKSilencesTheLine(t *testing.T) {
	projDir, _ := localBackendProject(t)
	if err := project.SetSetting(projDir, "git.local_backend_ok", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	if strings.Contains(out, "local folder with no remote") {
		t.Errorf("git.local_backend_ok did not silence the line:\n%s", out)
	}
}

// F-0643 crit. 4
func TestNextJSONCarriesTheLocalBackend(t *testing.T) {
	projDir, origin := localBackendProject(t)
	out, err := execCerne(t, "next", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("next --json: %v\n%s", err, out)
	}
	var got struct {
		LocalBackend *struct {
			Path    string `json:"path"`
			Command string `json:"command"`
		} `json:"local_backend"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if got.LocalBackend == nil || !strings.HasSuffix(got.LocalBackend.Path, filepath.Base(origin)) || !strings.HasPrefix(got.LocalBackend.Command, "cerne backend move") {
		t.Fatalf("local_backend = %+v", got.LocalBackend)
	}
	if err := project.SetSetting(projDir, "git.local_backend_ok", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	out, _ = execCerne(t, "next", "--json", "--dir", projDir)
	if strings.Contains(out, "local_backend") {
		t.Errorf("the field appeared without the condition:\n%s", out)
	}
}

// F-0643 crit. 5
func TestDemoProjectGetsNoLocalBackendLine(t *testing.T) {
	demoEnv(t)
	if out, err := runDemoCmd(t, "cerne-demo"); err != nil {
		t.Fatalf("cerne demo: %v\n%s", err, out)
	}
	abs, _ := filepath.Abs("cerne-demo")
	t.Setenv("CERNE_ROOT", "")
	proj := filepath.Join(abs, "taskflow")
	rc, err := os.ReadFile(filepath.Join(proj, ".cernerc"))
	if err != nil || !strings.Contains(string(rc), "local_backend_ok = true") {
		t.Fatalf(".cernerc lacks the key (%v):\n%s", err, rc)
	}
	out, err := execCerne(t, "next", "--dir", proj)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	if strings.Contains(out, "local folder with no remote") {
		t.Errorf("the demo warned:\n%s", out)
	}
}

// F-0643 crit. 7
func TestDoctorWithoutFlagsPointsAtNext(t *testing.T) {
	_, err := execCerne(t, "doctor")
	if err == nil || !strings.Contains(err.Error(), "cerne next") || !strings.Contains(err.Error(), "--timings") {
		t.Fatalf("doctor error = %v, want it to name 'cerne next' and --timings", err)
	}
}

// F-0643 crit. 8
func TestMissingLocalBackendNamesAnotherMachine(t *testing.T) {
	projDir, origin, repoDir := setupProject(t)
	if err := os.RemoveAll(repoDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(origin, origin+".gone"); err != nil {
		t.Fatal(err)
	}
	_, err := execCerne(t, "brief", "--dir", projDir)
	if err == nil {
		t.Fatal("brief succeeded without a backend")
	}
	for _, want := range []string{origin, "another machine", `cerne guide "move a local backend to a remote"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}
