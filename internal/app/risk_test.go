package app

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// riskGit runs git in dir with a fixed identity.
func riskGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func riskWrite(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// riskRepo makes dir a git repository whose default branch main holds
// base.txt plus base, and checks out a delivery branch that commits change
// (a path → its content; "" removes it, "->new" renames it to new). An empty
// change leaves HEAD on main.
func riskRepo(t *testing.T, dir string, base, change map[string]string) {
	t.Helper()
	riskGit(t, dir, "init", "-q", "-b", "main")
	riskWrite(t, dir, "base.txt", "base\n")
	for rel, body := range base {
		riskWrite(t, dir, rel, body)
	}
	riskGit(t, dir, "add", "-A")
	riskGit(t, dir, "commit", "-q", "-m", "base")
	if len(change) == 0 {
		return
	}
	riskGit(t, dir, "checkout", "-q", "-b", "feat/x")
	for rel, body := range change {
		switch {
		case body == "":
			riskGit(t, dir, "rm", "-q", rel)
		case strings.HasPrefix(body, "->"):
			riskGit(t, dir, "mv", rel, strings.TrimPrefix(body, "->"))
		default:
			riskWrite(t, dir, rel, body)
		}
	}
	riskGit(t, dir, "add", "-A")
	riskGit(t, dir, "commit", "-q", "-m", "feat: the delivery (F-0001)")
}

// TestRiskSensitiveArea: the first condition holds only when no changed file
// matches a sensitive path and no facet of the card is sensitive; a card with
// no facet, or a diff that cannot be read, never holds; the diff's size does
// not count.
// F-0516 crit. 3
func TestRiskSensitiveArea(t *testing.T) {
	big := map[string]string{}
	for i := range 300 {
		big[fmt.Sprintf("internal/big/f%03d.go", i)] = "package big\n"
	}
	for _, tc := range []struct {
		name         string
		setup        func(t *testing.T, dir string)
		facets       []string
		holds        bool
		paths, found []string // found: what the line must say
	}{
		{"nothing sensitive", func(t *testing.T, d string) {
			riskRepo(t, d, nil, map[string]string{"internal/x/x.go": "package x\n", "internal/x/x_test.go": "package x\n"})
		}, []string{"code"}, true, nil, []string{"no sensitive path or facet"}},
		{"one sensitive path among many", func(t *testing.T, d string) {
			riskRepo(t, d, nil, map[string]string{"a.go": "a", "b.go": "b", ".github/workflows/ci.yml": "on: push\n", "c.go": "c"})
		}, []string{"code"}, false, []string{".github/workflows/ci.yml"}, []string{"sensitive path", ".github/workflows/ci.yml"}},
		{"a manifest and a migration deep in the tree", func(t *testing.T, d string) {
			riskRepo(t, d, nil, map[string]string{"ui/package.json": "{}", "db/migrations/001.sql": "x", "src/requirements-dev.txt": "x", "docs/x.md": "x"})
		}, []string{"code"}, false, []string{"db/migrations/001.sql", "src/requirements-dev.txt", "ui/package.json"}, []string{"ui/package.json"}},
		{"a sensitive file renamed away", func(t *testing.T, d string) {
			riskRepo(t, d, map[string]string{".github/workflows/ci.yml": "on: push\n"}, map[string]string{".github/workflows/ci.yml": "->ci-old.yml"})
		}, []string{"code"}, false, []string{".github/workflows/ci.yml"}, []string{".github/workflows/ci.yml"}},
		{"a sensitive file deleted", func(t *testing.T, d string) {
			riskRepo(t, d, map[string]string{"CLAUDE.md": "x"}, map[string]string{"CLAUDE.md": ""})
		}, []string{"code"}, false, []string{"CLAUDE.md"}, []string{"CLAUDE.md"}},
		{"sensitive facet with clean paths", func(t *testing.T, d string) {
			riskRepo(t, d, nil, map[string]string{"a.go": "a"})
		}, []string{"code", "auth"}, false, nil, []string{"sensitive facet", "auth"}},
		{"card with no facet", func(t *testing.T, d string) {
			riskRepo(t, d, nil, map[string]string{"a.go": "a"})
		}, nil, false, nil, []string{"no facet"}},
		{"big diff with nothing sensitive", func(t *testing.T, d string) {
			riskRepo(t, d, nil, big)
		}, []string{"code"}, true, nil, []string{"no sensitive path or facet"}},
		{"not a git repository", func(t *testing.T, d string) {}, []string{"code"}, false, nil, []string{"cannot be read", "not a git repository"}},
		{"no default branch", func(t *testing.T, d string) {
			riskGit(t, d, "init", "-q", "-b", "trunk")
			riskWrite(t, d, "a.go", "a")
			riskGit(t, d, "add", "-A")
			riskGit(t, d, "commit", "-q", "-m", "a")
		}, []string{"code"}, false, nil, []string{"cannot be read", "default branch"}},
		{"HEAD on the default branch", func(t *testing.T, d string) {
			riskRepo(t, d, nil, nil)
		}, []string{"code"}, false, nil, []string{"empty", "worktree"}},
		// The checkout must be this card's delivery (review of #228).
		{"a clean checkout of another card", func(t *testing.T, d string) {
			riskRepo(t, d, nil, nil)
			riskGit(t, d, "checkout", "-q", "-b", "feat/other")
			riskWrite(t, d, "a.go", "a")
			riskGit(t, d, "add", "-A")
			riskGit(t, d, "commit", "-q", "-m", "feat: other work (F-0010)")
		}, []string{"code"}, false, nil, []string{"no commit", "cites F-0001"}},
		// The FeatureCommits rule: a body mentioning the id in passing, under a
		// subject that cites another card, is that card's commit (review 2 of #228).
		{"another card's commit mentions the id in passing", func(t *testing.T, d string) {
			riskRepo(t, d, nil, nil)
			riskGit(t, d, "checkout", "-q", "-b", "feat/other")
			riskWrite(t, d, "a.go", "a")
			riskGit(t, d, "add", "-A")
			riskGit(t, d, "commit", "-q", "-m", "feat: other work (F-0010)", "-m", "Unlike F-0001, this keeps the old flag.")
		}, []string{"code"}, false, nil, []string{"no commit", "cites F-0001"}},
		// Uncommitted work cannot be measured; cerne's own docs.lock pin is not work.
		{"a tracked file changed and not committed", func(t *testing.T, d string) {
			riskRepo(t, d, nil, map[string]string{"a.go": "a"})
			riskWrite(t, d, "a.go", "a changed\n")
		}, []string{"code"}, false, nil, []string{"uncommitted", "a.go"}},
		// The test marks are read from the tree: a test never added would prove
		// a criterion the PR does not carry (review 2 of #228).
		{"an untracked test file", func(t *testing.T, d string) {
			riskRepo(t, d, nil, map[string]string{"a.go": "a"})
			riskWrite(t, d, "x/x_test.go", "package x\n\n// F-0001 crit. 1, 2\n")
		}, []string{"code"}, false, nil, []string{"uncommitted", "x/x_test.go"}},
		{"an ignored file", func(t *testing.T, d string) {
			riskRepo(t, d, map[string]string{".gitignore": "build/\n"}, map[string]string{"a.go": "a"})
			riskWrite(t, d, "build/out.bin", "x")
		}, []string{"code"}, true, nil, []string{"no sensitive path or facet"}},
		{"another docs.lock, deeper in the tree, changed and not committed", func(t *testing.T, d string) {
			riskRepo(t, d, map[string]string{"vendor/x/docs.lock": "{}\n"}, map[string]string{"a.go": "a"})
			riskWrite(t, d, "vendor/x/docs.lock", "{\"snapshot\":\"x\"}\n")
		}, []string{"code"}, false, nil, []string{"uncommitted", "vendor/x/docs.lock"}},
		{"only docs.lock changed and not committed", func(t *testing.T, d string) {
			riskRepo(t, d, map[string]string{"docs.lock": "{}\n"}, map[string]string{"a.go": "a"})
			riskWrite(t, d, "docs.lock", "{\"snapshot\":\"x\"}\n")
		}, []string{"code"}, true, nil, []string{"no sensitive path or facet"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.setup(t, dir)
			f := store.Feature{ID: "F-0001", Facets: tc.facets}
			c, paths, _, _ := riskArea("", dir, "", f, project.GatesConfig{})
			if c.Holds != tc.holds {
				t.Errorf("holds = %v, want %v (%q)", c.Holds, tc.holds, c.Found)
			}
			slices.Sort(paths)
			if !slices.Equal(paths, tc.paths) {
				t.Errorf("paths = %v, want %v", paths, tc.paths)
			}
			for _, w := range tc.found {
				if !strings.Contains(c.Found, w) {
					t.Errorf("found = %q, want it to say %q", c.Found, w)
				}
			}
		})
	}
}

// TestRiskSensitiveAreaFromASubdirectory: a project in a subdirectory of its
// repository matches each changed path from the repository root and from the
// project dir, and a diff.relative config does not hide the files outside it.
// F-0516 crit. 3
func TestRiskSensitiveAreaFromASubdirectory(t *testing.T) {
	for name, change := range map[string]string{
		"the agents' config under the project dir": "sub/.claude/settings.json",
		"CI at the repository root":                ".github/workflows/ci.yml",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			riskRepo(t, dir, nil, map[string]string{change: "x\n", "sub/a.go": "a"})
			riskGit(t, dir, "config", "diff.relative", "true")
			c, paths, _, _ := riskArea("", filepath.Join(dir, "sub"), "", store.Feature{ID: "F-0001", Facets: []string{"code"}}, project.GatesConfig{})
			if c.Holds || !slices.Equal(paths, []string{change}) {
				t.Errorf("holds %v (%q), paths %v; want held by %s", c.Holds, c.Found, paths, change)
			}
		})
	}
}

// TestRiskSensitiveAreaUsesConfiguredLists: the owner's lists replace the
// defaults; an empty list holds nothing back by itself.
// F-0516 crit. 14
func TestRiskSensitiveAreaUsesConfiguredLists(t *testing.T) {
	dir := t.TempDir()
	riskRepo(t, dir, nil, map[string]string{"go.mod": "module x\n", "src/billing/pay.go": "package billing\n"})
	f := store.Feature{ID: "F-0001", Facets: []string{"auth", "payments"}}

	c, paths, facets, _ := riskArea("", dir, "", f, project.GatesConfig{RiskPaths: []string{"src/billing/**"}, RiskFacets: []string{"payments"}})
	if c.Holds || !slices.Equal(paths, []string{"src/billing/pay.go"}) || !slices.Equal(facets, []string{"payments"}) {
		t.Errorf("owner's lists: holds %v, paths %v, facets %v; want held by src/billing/pay.go and payments only (go.mod and auth left the lists)", c.Holds, paths, facets)
	}
	c, paths, facets, _ = riskArea("", dir, "", f, project.GatesConfig{RiskPaths: []string{}, RiskFacets: []string{}})
	if !c.Holds || paths != nil || facets != nil {
		t.Errorf("empty lists: holds %v (%q), paths %v, facets %v; want it to hold", c.Holds, c.Found, paths, facets)
	}
	c, _, facets, _ = riskArea("", dir, "", f, project.GatesConfig{})
	if c.Holds || !slices.Equal(facets, []string{"auth"}) {
		t.Errorf("defaults: holds %v, facets %v; want held by auth", c.Holds, facets)
	}
}

// TestRiskSensitiveAreaReadsParentFacets: a card's parent chain counts — a
// child tagged code under an epic tagged auth, two levels up included, holds.
// F-0516 crit. 3
func TestRiskSensitiveAreaReadsParentFacets(t *testing.T) {
	repoDir, dir := t.TempDir(), t.TempDir()
	riskRepo(t, dir, nil, map[string]string{"a.go": "a"})
	for _, f := range []store.Feature{
		{ID: "E-0003", Facets: []string{"auth"}},
		{ID: "E-0002", Parent: "E-0003", Facets: []string{"code"}},
	} {
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
	}
	c, _, facets, _ := riskArea(repoDir, dir, "", store.Feature{ID: "F-0001", Parent: "E-0002", Facets: []string{"code"}}, project.GatesConfig{})
	if c.Holds || !slices.Equal(facets, []string{"auth"}) || !strings.Contains(c.Found, "auth") {
		t.Errorf("holds %v (%q), facets %v; want held by the grandparent's auth", c.Holds, c.Found, facets)
	}
	// A parent's facets only add sensitivity: a card with no facet of its own
	// still waits (criterion 3, review 2 of #228).
	if err := store.SaveFeature(repoDir, store.Feature{ID: "E-0003", Facets: []string{"code"}}); err != nil {
		t.Fatal(err)
	}
	c, _, _, _ = riskArea(repoDir, dir, "", store.Feature{ID: "F-0001", Parent: "E-0002"}, project.GatesConfig{})
	if c.Holds || !strings.Contains(c.Found, "no facet") {
		t.Errorf("a card with no facet of its own under tagged parents: holds %v (%q); want held", c.Holds, c.Found)
	}
}

// TestRiskSensitivePatternsNormalized: a pattern an owner writes the way
// gitignore or Windows would — a leading slash, a trailing slash for a
// folder, backslashes — still matches instead of silently matching nothing.
// F-0516 crit. 14
func TestRiskSensitivePatternsNormalized(t *testing.T) {
	files := []string{"go.mod", "infra/main.tf", "deploy/k8s/app.yml", ".github/workflows/ci.yml", "src/app.go"}
	got := sensitivePaths(files, []string{"/go.mod", "infra/", "/deploy/**", `.github\workflows\**`}, "")
	if want := files[:4]; !slices.Equal(got, want) {
		t.Errorf("matched %v, want %v", got, want)
	}
	// Review 2 of #228: "./go.mod", and a bare folder name, gitignore-style,
	// at any depth — but not a file that only starts with the name.
	files = []string{"go.mod", "infra/x.tf", "a/infra/y.tf", "infrastructure.md", "src/app.go"}
	got = sensitivePaths(files, []string{"./go.mod", "infra"}, "")
	slices.Sort(got)
	if want := []string{"a/infra/y.tf", "go.mod", "infra/x.tf"}; !slices.Equal(got, want) {
		t.Errorf("matched %v, want %v", got, want)
	}
}

// TestRiskGauntletWin: only a last round won against a real bar holds; a
// tie, a loss, an exempt bar, no verdict or the Gauntlet off never does.
// F-0516 crit. 4
func TestRiskGauntletWin(t *testing.T) {
	const bar = "## Gauntlet\n\nBarra: Mergify — pull_request_rules\n"
	for _, tc := range []struct {
		name, result string
		on, holds    bool
		verdict      string
	}{
		{"win", bar + "Rodada 1 — vitória: \"o nosso\"\n", true, true, "win"},
		{"tie", bar + "Rodada 1 — empate: \"iguais\"\n", true, false, "tie"},
		{"loss", bar + "Rodada 1 — derrota: \"o deles\"\n", true, false, "loss"},
		{"loss then win", bar + "Rodada 1 — derrota: \"o deles\"\nRodada 2 — vitória: \"o nosso\"\n", true, true, "win"},
		{"win then loss", bar + "Rodada 1 — vitória: \"o nosso\"\nRodada 2 — derrota: \"o deles\"\n", true, false, "loss"},
		{"bar waived", "## Gauntlet\n\nBarra: dispensada por decisão humana (\"sem tempo\")\n", true, false, "exempt"},
		{"bar not applicable", "## Gauntlet\n\nBarra: não aplicável (sem comparável) — padrão alternativo: testes\n", true, false, "exempt"},
		{"bar not applicable with a won round", "## Gauntlet\n\nBarra: não aplicável (sem comparável) — padrão alternativo: testes\nRodada 1 — vitória: \"o nosso\"\n", true, false, "exempt"},
		{"no record", "## Resultado\n\nX.\n", true, false, "none"},
		// The highest round decides even when it cannot be read (review of #228).
		{"win then an unreadable round", bar + "Rodada 1 — vitória: \"o nosso\"\nRodada 2 — o juiz respondeu: \"VEREDITO: B\"\n", true, false, "none"},
		{"Gauntlet off", bar + "Rodada 1 — vitória: \"o nosso\"\n", false, false, "off"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, verdict := riskGauntlet([]byte(tc.result), tc.on, false)
			if c.Holds != tc.holds || verdict != tc.verdict || c.Found == "" {
				t.Errorf("= holds %v, verdict %q, found %q; want holds %v, verdict %q and a reason", c.Holds, verdict, c.Found, tc.holds, tc.verdict)
			}
		})
	}
}

// TestRiskCriteriaTested: the third condition holds only when every numbered
// criterion has a marked test; one unmarked, one verified by hand, the rule
// off, no test file or no numbered criterion never holds.
// F-0516 crit. 5
func TestRiskCriteriaTested(t *testing.T) {
	const spec = "# T\n\n## Objetivo e critérios de aceitação\n\n1. Um.\n2. Dois.\n3. Três.\n"
	for _, tc := range []struct {
		name, spec, tests, cernerc string
		holds                      bool
		tested                     string
		found                      string
		path, ignore               string // where the test file sits, and a .gitignore
	}{
		{name: "all marked", spec: spec, tests: "// F-0001 crit. 1, 2\n// F-0001 crit. 3\n", holds: true, tested: "3/3", found: "3/3 criteria with a test"},
		{name: "one unmarked", spec: spec, tests: "// F-0001 crit. 1, 2\n", tested: "2/3", found: "criterion 3"},
		{name: "one verified by hand", spec: strings.Replace(spec, "3. Três.", "3. Três (verificação manual).", 1), tests: "// F-0001 crit. 1, 2\n", tested: "2/3", found: "criterion 3"},
		{name: "rule off", spec: spec, tests: "// F-0001 crit. 1, 2, 3\n", cernerc: "[lint]\ncriterion_tests = false\n", found: "lint.criterion_tests is off"},
		{name: "no test file", spec: spec, tested: "0/3", found: "no test file"},
		{name: "no numbered criterion", spec: "# T\n\n## Objetivo e critérios de aceitação\n\nTudo.\n", tests: "// F-0001 crit. 1\n", tested: "0/0", found: "no numbered criterion"},
		// The marks the gate counts are the delivery's: a gitignored test file
		// (a .worktrees/ checkout, a tmp/) proves nothing (review 3 of #228).
		{name: "marks only in an ignored file", spec: spec, tests: "// F-0001 crit. 1, 2, 3\n", path: "tmp/y_test.go", ignore: "tmp/\n", tested: "0/3", found: "no test file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoDir, projDir := t.TempDir(), t.TempDir()
			riskWrite(t, repoDir, filepath.Join("content", "features", "F-0001", "spec.md"), tc.spec)
			riskGit(t, projDir, "init", "-q", "-b", "main")
			if tc.ignore != "" {
				riskWrite(t, projDir, ".gitignore", tc.ignore)
			}
			if tc.tests != "" {
				riskWrite(t, projDir, cmp.Or(tc.path, "x/x_test.go"), "package x\n\n"+tc.tests)
			}
			if tc.cernerc != "" {
				riskWrite(t, projDir, ".cernerc", "project_id = \"p\"\nbackend = \"b\"\n"+tc.cernerc)
			}
			riskGit(t, projDir, "add", "-A")
			riskGit(t, projDir, "commit", "-q", "--allow-empty", "-m", "the tree")
			c, tested := riskTests(repoDir, projDir, store.Feature{ID: "F-0001"})
			if c.Holds != tc.holds || tested != tc.tested || !strings.Contains(c.Found, tc.found) {
				t.Errorf("= holds %v, tested %q, found %q; want holds %v, tested %q, found with %q", c.Holds, tested, c.Found, tc.holds, tc.tested, tc.found)
			}
		})
	}
}

// F-0640: the Copilot extension runs by itself and wakes sessions, so a change
// to its folder is the gate's own file and needs a person like the hooks do.
func TestGateGuardsCopilotExtension(t *testing.T) {
	ext := []string{".github/extensions/cerne/extension.mjs"}
	if got := sensitivePaths(ext, gateOwnPaths, ""); !slices.Equal(got, ext) {
		t.Errorf("gateOwnPaths matches %v, want the extension", got)
	}
	if got := sensitivePaths([]string{".github/skills/x"}, gateOwnPaths, ""); len(got) != 1 {
		t.Fatalf("control: .github/skills/x not guarded: %v", got)
	}
	var g project.GatesConfig
	if !slices.Contains(g.RiskHumanPaths(), ".github/extensions/**") {
		t.Errorf("default human paths lack .github/extensions/**: %v", g.RiskHumanPaths())
	}
}
