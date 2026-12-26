package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// stepBash is the bash the scripts run under: /bin/bash when present (bash 3.2
// on macOS, the oldest the scripts must support), else the one on PATH.
func stepBash(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the setup steps run on a Linux runner")
	}
	if _, err := os.Stat("/bin/bash"); err == nil {
		return "/bin/bash"
	}
	p, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	return p
}

type stepRun struct {
	out, log, ghEnv, root, runnerTmp string
	code                             int
}

// fakes are the commands a step calls; each logs its argv (and the variables
// the step is meant to set) to $FAKE_LOG and touches nothing outside the
// test's temp dirs.
var fakes = map[string]string{
	"curl": `#!/bin/sh
echo "curl $*" >> "$FAKE_LOG"
while [ $# -gt 0 ]; do [ "$1" = -o ] && out=$2; shift; done
cat > "$out" <<'EOS'
echo "install.sh CERNE_VERSION=${CERNE_VERSION-unset} INSTALL_DIR=$CERNE_INSTALL_DIR BASE_URL=${CERNE_BASE_URL-unset}" >> "$FAKE_LOG"
mkdir -p "$CERNE_INSTALL_DIR"
: > "$CERNE_INSTALL_DIR/cerne"
EOS
`,
	"sudo": `#!/bin/sh
echo "sudo $*" >> "$FAKE_LOG"
`,
	"ssh-keyscan": `#!/bin/sh
echo "ssh-keyscan $*" >> "$FAKE_LOG"
echo "scanned-host-key-line"
`,
	"cerne": `#!/bin/sh
echo "cerne $* CACHE=${CERNE_CACHE_DIR-unset} DATA=${CERNE_DATA_DIR-unset} SSH=${CERNE_SSH_DIR-unset}" >> "$FAKE_LOG"
if [ "$1" = pull ]; then
  echo dirty >> docs.lock
  mkdir -p .docs && : > .docs/x
fi
if [ "$1 $2" = "skill install" ]; then
  skills=${FAKE_SKILLS_DIR:-.github/skills}
  mkdir -p "$skills/cerne-authoring/reference" .github/instructions
  : > "$skills/cerne-authoring/SKILL.md"
  : > "$skills/cerne-authoring/reference/ação.md"
  echo renewed > .github/instructions/cerne.instructions.md
fi
`,
}

// runStep runs script the way the Actions runner does for `shell: bash`, with
// fake commands first on PATH and every path under a temp dir. dir is the
// working directory; env is the step's env: block.
func runStep(t *testing.T, script, dir string, env map[string]string) stepRun {
	t.Helper()
	bash := stepBash(t)
	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, "fakebin")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range fakes {
		if err := os.WriteFile(filepath.Join(fakeBin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r := stepRun{
		log:       filepath.Join(tmp, "fake.log"),
		ghEnv:     filepath.Join(tmp, "github_env"),
		root:      filepath.Join(tmp, "root"),
		runnerTmp: filepath.Join(tmp, "runner"),
	}
	for _, p := range []string{r.root, r.runnerTmp} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if dir == "" {
		dir = tmp
	}
	file := filepath.Join(tmp, "step.sh")
	if err := os.WriteFile(file, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bash, "--noprofile", "--norc", "-eo", "pipefail", file)
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=" + fakeBin + ":/usr/bin:/bin",
		"HOME=" + filepath.Join(tmp, "home"),
		"RUNNER_TEMP=" + r.runnerTmp,
		"GITHUB_ENV=" + r.ghEnv,
		"CERNE_CLOUD_ROOT=" + r.root,
		"FAKE_LOG=" + r.log,
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.Output()
	r.out = string(out)
	if ee, ok := err.(*exec.ExitError); ok {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return r
}

func readOrEmpty(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// F-0627 crit. 5
func TestCloudInstallStep(t *testing.T) {
	pinned := runStep(t, cloudInstallScript, "", map[string]string{"CERNE_VERSION": "v0.9.0"})
	if pinned.code != 0 {
		t.Fatalf("exit %d:\n%s", pinned.code, pinned.out)
	}
	log := readOrEmpty(t, pinned.log)
	for _, want := range []string{
		"raw.githubusercontent.com/henriquesakata/cerne/v0.9.0/install.sh",
		"install.sh CERNE_VERSION=v0.9.0 INSTALL_DIR=" + pinned.runnerTmp,
		"BASE_URL=unset",
		"sudo install -m 0755 " + pinned.runnerTmp,
		"/bin/cerne /usr/local/bin/cerne",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}

	latest := runStep(t, cloudInstallScript, "", nil)
	log = readOrEmpty(t, latest.log)
	if !strings.Contains(log, "/cerne/main/install.sh") || !strings.Contains(log, "CERNE_VERSION=unset") {
		t.Errorf("unpinned run must fetch main and leave CERNE_VERSION unset:\n%s", log)
	}

	for _, bad := range []string{"CERNE_BASE_URL", " -k", "--insecure"} {
		if strings.Contains(cloudInstallScript, bad) {
			t.Errorf("install script contains %q", bad)
		}
	}
}

const (
	// A fake key with no PEM header (N-0298).
	fakeKey = "not-a-real-key-body"
)

// F-0627 crit. 6
func TestCloudCredentialStep(t *testing.T) {
	cases := []struct {
		name, host, port string
		wantKnown        string
		wantScan         string
	}{
		{"github", "github.com", "22", cloudGitHubHostKey, ""},
		{"own host", "git.example.com", "2222", "scanned-host-key-line", "ssh-keyscan -p 2222 git.example.com"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := runStep(t, cloudCredentialScript, "", map[string]string{
				"CERNE_BACKEND_AUTH": "ssh", "CERNE_BACKEND_HOST": c.host, "CERNE_BACKEND_PORT": c.port,
				"CERNE_DOCS_DEPLOY_KEY": fakeKey,
			})
			if r.code != 0 {
				t.Fatalf("exit %d:\n%s", r.code, r.out)
			}
			key := filepath.Join(r.root, "ssh", "id_ed25519")
			fi, err := os.Stat(key)
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode().Perm() != 0o600 {
				t.Errorf("key mode = %v, want 0600", fi.Mode().Perm())
			}
			if got := readOrEmpty(t, key); strings.TrimSpace(got) != fakeKey {
				t.Errorf("key = %q", got)
			}
			if got := readOrEmpty(t, filepath.Join(r.root, "ssh", "known_hosts")); !strings.Contains(got, c.wantKnown) {
				t.Errorf("known_hosts = %q, want %q", got, c.wantKnown)
			}
			if c.wantScan != "" && !strings.Contains(readOrEmpty(t, r.log), c.wantScan) {
				t.Errorf("log lacks %q:\n%s", c.wantScan, readOrEmpty(t, r.log))
			}
			if c.wantScan == "" && strings.Contains(readOrEmpty(t, r.log), "ssh-keyscan") {
				t.Errorf("github.com must not be scanned")
			}
			if got := readOrEmpty(t, r.ghEnv); !strings.Contains(got, "CERNE_SSH_DIR="+filepath.Join(r.root, "ssh")) {
				t.Errorf("GITHUB_ENV = %q", got)
			}
		})
	}

	t.Run("https", func(t *testing.T) {
		r := runStep(t, cloudCredentialScript, "", map[string]string{
			"CERNE_BACKEND_AUTH": "https", "CERNE_BACKEND_HOST": "git.example.com", "CERNE_BACKEND_PORT": "443",
			"CERNE_GIT_TOKEN": "tok",
		})
		if r.code != 0 {
			t.Fatalf("exit %d:\n%s", r.code, r.out)
		}
		if _, err := os.Stat(filepath.Join(r.root, "ssh")); err == nil {
			t.Error("https must write nothing under ssh/")
		}
		if strings.Contains(r.out, "::notice::") {
			t.Errorf("token present, no notice expected:\n%s", r.out)
		}
	})
}

// F-0627 crit. 6
func TestCloudGitHubHostKeyMatchesPin(t *testing.T) {
	raw, err := os.ReadFile("../../.github/workflows/pin.yml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`echo '(github\.com ssh-ed25519 [^']+)' >> ~/\.ssh/known_hosts`).FindSubmatch(raw)
	if m == nil {
		t.Fatal("no known_hosts line in pin.yml")
	}
	if cloudGitHubHostKey != string(m[1]) {
		t.Errorf("cloudGitHubHostKey = %q, pin.yml has %q", cloudGitHubHostKey, m[1])
	}
}

// F-0627 crit. 7
func TestCloudMissingSecretSkips(t *testing.T) {
	cases := []struct{ name, auth, secret string }{
		{"ssh", "ssh", "CERNE_DOCS_DEPLOY_KEY"},
		{"https", "https", "CERNE_GIT_TOKEN"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := runStep(t, cloudCredentialScript, "", map[string]string{
				"CERNE_BACKEND_AUTH": c.auth, "CERNE_BACKEND_HOST": "github.com", "CERNE_BACKEND_PORT": "22",
			})
			want := "::notice::" + c.secret + " is not set: add it under Settings → Secrets and variables → Agents; .docs/ stays empty"
			if r.code != 0 || !strings.Contains(r.out, want) {
				t.Fatalf("exit %d, want notice %q:\n%s", r.code, want, r.out)
			}
			ghEnv := readOrEmpty(t, r.ghEnv)
			if strings.Contains(ghEnv, "CERNE_SSH_DIR") {
				t.Errorf("GITHUB_ENV carries CERNE_SSH_DIR: %q", ghEnv)
			}
			// The next step sees only what GITHUB_ENV produced: nothing.
			p := runStep(t, cloudPullScript, "", nil)
			if p.code != 0 {
				t.Errorf("pull step exit %d:\n%s", p.code, p.out)
			}
			if got := readOrEmpty(t, p.log); got != "" {
				t.Errorf("cerne ran without a credential:\n%s", got)
			}
		})
	}
}

// F-0627 crit. 8
// F-0630 crit. 4
func TestCloudPullStep(t *testing.T) {
	// F-0630 crit. 4: the guide lands where the project's agents read it.
	for _, tc := range []struct{ name, skills string }{
		{"claude settings committed", ".claude/skills"},
		{"copilot only", ".github/skills"},
	} {
		t.Run(tc.name, func(t *testing.T) { cloudPullStep(t, tc.skills) })
	}
}

func cloudPullStep(t *testing.T, skillsDir string) {
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "docs.lock"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".docs/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The project committed an older copy of the guide: the renewal must not
	// reach the agent's commits.
	if err := os.MkdirAll(filepath.Join(repo, ".github", "instructions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".github", "instructions", "cerne.instructions.md"), []byte("committed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if skillsDir == ".claude/skills" {
		if err := os.MkdirAll(filepath.Join(repo, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".claude", "settings.json"), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	git("commit", "-q", "-m", "seed")

	r := runStep(t, cloudPullScript, repo, map[string]string{"CERNE_SSH_DIR": "/somewhere/ssh", "FAKE_SKILLS_DIR": skillsDir})
	if r.code != 0 {
		t.Fatalf("exit %d:\n%s", r.code, r.out)
	}
	log := readOrEmpty(t, r.log)
	want := "cerne pull CACHE=" + filepath.Join(r.root, "cache") + " DATA=" + filepath.Join(r.root, "data")
	if !strings.Contains(log, want) {
		t.Errorf("log lacks %q:\n%s", want, log)
	}
	ghEnv := readOrEmpty(t, r.ghEnv)
	for _, w := range []string{"CERNE_CACHE_DIR=" + filepath.Join(r.root, "cache"), "CERNE_DATA_DIR=" + filepath.Join(r.root, "data")} {
		if !strings.Contains(ghEnv, w) {
			t.Errorf("GITHUB_ENV lacks %q: %q", w, ghEnv)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".docs", "x")); err != nil {
		t.Errorf(".docs/x missing: %v", err)
	}
	// The guide the skill install writes stays on disk for the agent's first
	// turn, and out of the agent's commits.
	if !strings.Contains(log, "cerne skill install CACHE="+filepath.Join(r.root, "cache")) {
		t.Errorf("skill install not run with the clone's env:\n%s", log)
	}
	for _, f := range []string{skillsDir + "/cerne-authoring/SKILL.md", skillsDir + "/cerne-authoring/reference/ação.md", ".github/instructions/cerne.instructions.md"} {
		if _, err := os.Stat(filepath.Join(repo, f)); err != nil {
			t.Errorf("%s missing: %v", f, err)
		}
	}
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = repo
	out, _ := cmd.Output()
	if strings.TrimSpace(string(out)) != "" {
		t.Errorf("git status not clean after the pull step:\n%s", out)
	}
}
