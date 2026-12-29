package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// parityProject is a project holding one finding of each of the five rules only
// app.ProjectLint runs.
type parityProject struct {
	repoDir, projDir, cernerc string
	owner                     string // the working clone of the linked base
	base                      project.LinkedBase
}

var fiveRules = []string{lint.RuleBaseRefNotInForce, lint.RuleBaseRefNotFound, lint.RuleBaseNotChecked, lint.RuleNoteUndelivered, lint.RuleDeadTrigger}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newParityProject(t *testing.T) parityProject {
	t.Helper()
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	resetLintCache()
	t.Cleanup(resetLintCache)

	root := t.TempDir()
	origin := filepath.Join(root, "plat.git")
	p := parityProject{owner: filepath.Join(root, "plat"), base: project.LinkedBase{Name: "plat", Backend: origin, Branch: "main"}}
	must(t, gitback.InitBare(origin))
	must(t, gitback.Clone(origin, p.owner))
	must(t, store.InitLayout(p.owner, store.Project{Name: "Plat"}))
	p.baseNote(t, "N-0002", domain.NoteActive, "")
	p.baseNote(t, "N-0001", domain.NoteSuperseded, "N-0002")

	p.repoDir, p.projDir, _ = newGitBackend(t)
	p.cernerc = "project_id = \"p\"\nbackend = \"/srv/p.git\"\n[knowledge]\nbases = [" +
		"{name = \"plat\", backend = \"" + filepath.ToSlash(origin) + "\"}, " +
		"{name = \"far\", backend = \"" + filepath.ToSlash(filepath.Join(root, "far.git")) + "\"}]\n"
	p.writeCernerc(t, "")
	must(t, app.RefreshBase(p.projDir, p.base))
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		out, err := exec.Command("git", append([]string{"-C", p.projDir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	writeDoc(t, p.repoDir, "F-0001", "spec.md", "---\ncerne_id: F-0001\n---\n\n# T\n\nSegue plat:N-0001, plat:N-0002, plat:N-0009 e far:N-0001.\n")
	must(t, store.SaveNote(p.repoDir, store.Note{ID: "N-0001", Title: "Old", State: domain.NoteActive, When: []string{"edit:gone/**"}, CreatedAt: time.Now().AddDate(0, 0, -90)}))
	commitBackend(t, p.repoDir)
	cache, err := project.CacheDir("p")
	must(t, err)
	must(t, os.MkdirAll(cache, 0o755))
	app.RecordNoteDeliveries(cache, time.Now().AddDate(0, 0, -60), app.DeliveryEdit, "a.go", "", []string{"N-0099"})
	return p
}

func (p parityProject) baseNote(t *testing.T, id string, state domain.NoteState, by string) {
	t.Helper()
	must(t, store.SaveNote(p.owner, store.Note{ID: id, Title: id, State: state, SupersededBy: by}))
	must(t, os.WriteFile(filepath.Join(p.owner, "content", "notes", id+".md"), []byte("# "+id+"\n"), 0o644))
	_, err := gitback.CommitAndPush(p.owner, "owner change")
	must(t, err)
}

func (p parityProject) writeCernerc(t *testing.T, extra string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(p.projDir, ".cernerc"), []byte(p.cernerc+extra), 0o644))
}

// row is what both sides say of one finding.
type row struct {
	Rule, Entity, File, Detail string
	Line                       int
	Advisory                   bool
}

func routeRows(t *testing.T, rec *httptest.ResponseRecorder) (rows []row, stale bool) {
	t.Helper()
	var got struct {
		Findings []row
		Stale    bool
	}
	must(t, json.Unmarshal(rec.Body.Bytes(), &got))
	return got.Findings, got.Stale
}

func wantRows(findings []lint.Finding) []row {
	var rows []row
	for _, f := range findings {
		rows = append(rows, row{f.Rule, f.Entity, f.File, f.Detail, f.Line, !lint.Blocking(f)})
	}
	return rows
}

func hasRule(rows []row, rule, detail string) bool {
	return slices.ContainsFunc(rows, func(r row) bool { return r.Rule == rule && strings.Contains(r.Detail, detail) })
}

// F-0793 crit. 1, 9: the route gives what app.ProjectLint gives, finding by
// finding and in order, the five rules included and marked advisory.
func TestLintRouteMatchesProjectLint(t *testing.T) {
	p := newParityProject(t)
	cfg, _, err := project.LoadConfig(p.projDir)
	must(t, err)
	cfg.Gates = project.GatesConfig{}
	findings, err := app.ProjectLint(p.repoDir, p.projDir, cfg, nil)
	must(t, err)
	want := wantRows(findings)
	for _, rule := range fiveRules {
		if !hasRule(want, rule, "") {
			t.Fatalf("fixture has no %s: %+v", rule, want)
		}
	}
	got, _ := routeRows(t, getLint(t, New(p.repoDir, p.projDir, "demo")))
	if !slices.Equal(got, want) {
		t.Fatalf("route:\n%+v\nProjectLint:\n%+v", got, want)
	}
	for _, r := range got {
		if slices.Contains(fiveRules, r.Rule) && !r.Advisory {
			t.Errorf("%s is not advisory", r.Rule)
		}
	}
}

// F-0793 crit. 7: `cerne serve`, and `cerne ui` with an unreadable .cernerc,
// answer exactly the backend-only pass, so no id of a base is accused.
func TestLintWithoutProjectIsBackendOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		remote bool
		extra  string
	}{"serve": {remote: true}, "unreadable": {extra: "[["}} {
		t.Run(name, func(t *testing.T) {
			p := newParityProject(t)
			p.writeCernerc(t, tc.extra)
			var ready, work, decision int
			var ignore []string
			if cfg, _, err := project.LoadConfig(p.projDir); err == nil {
				ready, work = cfg.StaleReadyWindowDays(), cfg.StaleWorkWindowHours()
				decision, ignore = project.StaleDecisionDays(p.projDir), cfg.SourceIgnore()
			} else if tc.remote {
				t.Fatal(err) // only the unreadable case has no config
			}
			findings, err := lint.RunConfig(p.repoDir, ready, work, decision, ignore...)
			must(t, err)
			want := wantRows(findings)
			if len(want) == 0 {
				t.Fatal("the backend-only pass found nothing")
			}
			req := localRequest(http.MethodGet, "/api/lint", nil)
			if tc.remote {
				req = req.WithContext(context.WithValue(req.Context(), remoteKey{}, true))
			}
			rec := httptest.NewRecorder()
			handleLint(rec, req, p.repoDir, p.projDir, "demo")
			if got, _ := routeRows(t, rec); !slices.Equal(got, want) {
				t.Fatalf("route:\n%+v\nRunConfig:\n%+v", got, want)
			}
		})
	}
}

// F-0793 crit. 5, 6: a base copy changes with no commit in the backend; past the
// TTL the first request answers from the cache, one pass runs and announces.
func TestLintSeesBaseCopyAfterTTL(t *testing.T) {
	p := newParityProject(t)
	base := time.Now()
	prevNow, prevCast := lintNow, lintBroadcast
	t.Cleanup(func() { lintNow, lintBroadcast = prevNow, prevCast })
	lintNow = func() time.Time { return base }
	var announced atomic.Int32
	lintBroadcast = func(string) { announced.Add(1) }
	h := New(p.repoDir, p.projDir, "demo")
	if rows, _ := routeRows(t, getLint(t, h)); hasRule(rows, lint.RuleBaseRefNotInForce, "cites plat:N-0002") {
		t.Fatalf("N-0002 is still in force: %+v", rows)
	}

	p.baseNote(t, "N-0002", domain.NoteSuperseded, "")
	must(t, app.RefreshBase(p.projDir, p.base))
	lintNow = func() time.Time { return base.Add(lintCacheTTL + time.Second) }
	rows, stale := routeRows(t, getLint(t, h))
	if !stale || hasRule(rows, lint.RuleBaseRefNotInForce, "cites plat:N-0002") {
		t.Fatalf("want the cached answer marked stale, got stale=%v %+v", stale, rows)
	}
	waitFor(t, "broadcast", func() bool { return announced.Load() == 1 })
	rows, stale = routeRows(t, getLint(t, h))
	if stale || !hasRule(rows, lint.RuleBaseRefNotInForce, "cites plat:N-0002") {
		t.Fatalf("after the pass: stale=%v %+v", stale, rows)
	}
}

// F-0793 crit. 8: the cache keeps every rule, so the Gauntlet switch is followed
// by the next request with no new pass.
func TestLintFollowsGauntletSwitchFromCache(t *testing.T) {
	p := newParityProject(t)
	prev := lintRunner
	t.Cleanup(func() { lintRunner = prev })
	var runs atomic.Int32
	lintRunner = func(repoDir string, lp lintParams) ([]lint.Finding, error) {
		runs.Add(1)
		return prev(repoDir, lp)
	}
	h := New(p.repoDir, p.projDir, "demo")
	for _, tc := range []struct {
		gauntlet string
		want     bool
	}{{"off", false}, {"on", true}, {"off", false}} {
		p.writeCernerc(t, "[gates]\ngauntlet = \""+tc.gauntlet+"\"\n")
		rows, _ := routeRows(t, getLint(t, h))
		if hasRule(rows, lint.RuleSpecMissingBar, "") != tc.want {
			t.Fatalf("gauntlet %s: %+v", tc.gauntlet, rows)
		}
	}
	if runs.Load() != 1 {
		t.Fatalf("lint ran %d times, want 1", runs.Load())
	}
}

// F-0793 crit. 2: a rule app.ProjectLint gains reaches the screen with nothing
// else to change: the route shows what that pass returns, whatever the rule.
func TestLintRouteShowsAnyProjectLintRule(t *testing.T) {
	p := newParityProject(t)
	prev := projectLint
	t.Cleanup(func() { projectLint = prev })
	projectLint = func(string, string, project.Config, *lint.Pass) ([]lint.Finding, error) {
		return []lint.Finding{{Rule: "rule-of-tomorrow", Detail: "new"}}, nil
	}
	rows, _ := routeRows(t, getLint(t, New(p.repoDir, p.projDir, "demo")))
	if !hasRule(rows, "rule-of-tomorrow", "new") {
		t.Fatalf("not on the screen: %+v", rows)
	}
}
