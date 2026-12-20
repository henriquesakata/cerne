package app

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// filesFixture is a backend under <tmp>/repo, its index at <tmp>/index.db and
// the project tree at <tmp>/tree: task T-0001 of component x, four delivered
// features of x citing a.go (one also b.go, one common.go, a path gone, a
// directory and one outside the tree), ten of y citing a.go and common.go,
// and seven of z for the size of the project. A live note of x keeps a ring
// item in the package.
type filesFixture struct{ repo, root, db string }

func newFilesFixture(t *testing.T) filesFixture {
	t.Helper()
	tmp := t.TempDir()
	fx := filesFixture{repo: filepath.Join(tmp, "repo"), root: filepath.Join(tmp, "tree"), db: filepath.Join(tmp, "index.db")}
	now := time.Now().UTC()
	feat := func(id string, st domain.FeatureState, comp, result string) {
		t.Helper()
		var comps []string
		if comp != "" {
			comps = []string{comp}
		}
		if err := store.SaveFeature(fx.repo, store.Feature{ID: id, Title: "Feature " + id, State: st, Components: comps, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if result != "" {
			writeFile(t, filepath.Join(fx.repo, "content", "features", id, "result.md"), "# R\n\n## O que mudou\n\n"+result+"\n")
		}
	}
	feat("T-0001", domain.StateInDevelopment, "x", "")
	writeFile(t, filepath.Join(fx.repo, "content", "features", "T-0001", "plan.md"), "# Plan\n\nWork on the package.\n")
	feat("F-0010", domain.StateDone, "x", "`internal/a.go` `internal/b.go` `internal/gone.go` `internal/adir.go` `../sibling/s.go`")
	feat("F-0011", domain.StateDone, "x", "`internal/a.go` `internal/common.go`")
	feat("F-0012", domain.StateImplemented, "x", "`internal/a.go`")
	feat("F-0013", domain.StateDone, "x", "`internal/a.go`")
	feat("F-0014", domain.StateInDevelopment, "x", "`internal/live.go`") // not delivered: its result never counts
	for i := 20; i < 30; i++ {
		feat(fmt.Sprintf("F-%04d", i), domain.StateDone, "y", "`internal/a.go` `internal/common.go`")
	}
	for i := 30; i < 37; i++ {
		feat(fmt.Sprintf("F-%04d", i), domain.StateDone, "z", "`internal/other.go`")
	}
	if err := store.SaveNote(fx.repo, store.Note{ID: "N-0001", Title: "Rule of x", State: domain.NoteActive, Components: []string{"x"}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a.go", "b.go", "common.go", "live.go", "other.go"} {
		writeFile(t, filepath.Join(fx.root, "internal", f), "package internal\n")
	}
	if err := os.MkdirAll(filepath.Join(fx.root, "internal", "adir.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(tmp, "sibling", "s.go"), "package s\n")
	if err := index.Rebuild(fx.repo, fx.db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	return fx
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F-0672 crit. 2, 3
func TestContextFilesRankedAndExisting(t *testing.T) {
	fx := newFilesFixture(t)
	p, err := TaskContext(fx.repo, fx.root, "T-0001", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	// N = 21 results with the section; b.go is cited once (weight ln(22/2)),
	// a.go by four features of x among 14 (4 x ln(22/15)), common.go by one
	// of x among 12 (ln(22/13)). gone.go, adir.go (a directory) and the
	// sibling outside the tree never enter.
	want := []ContextFile{
		{Path: "internal/b.go", Features: []string{"F-0010"}, Total: 1},
		{Path: "internal/a.go", Features: []string{"F-0013", "F-0012", "F-0011"}, Total: 4},
		{Path: "internal/common.go", Features: []string{"F-0011"}, Total: 1},
	}
	if !reflect.DeepEqual(p.Files, want) {
		t.Fatalf("files = %+v, want %+v", p.Files, want)
	}
	if txt := p.Text(); !strings.Contains(txt, "## files (changed by delivered features sharing a component; start reading here)\ninternal/b.go — F-0010\ninternal/a.go — F-0013, F-0012, F-0011 (+1)\n") {
		t.Fatalf("text lacks the block:\n%s", txt)
	}
}

// F-0672 crit. 2; F-0680 crit. 3
func TestContextFilesCapAtEight(t *testing.T) {
	fx := newFilesFixture(t)
	var cites []string
	for i := 0; i < 10; i++ {
		f := fmt.Sprintf("internal/many%d.go", i)
		writeFile(t, filepath.Join(fx.root, f), "package internal\n")
		cites = append(cites, "`"+f+"`")
	}
	now := time.Now().UTC()
	if err := store.SaveFeature(fx.repo, store.Feature{ID: "F-0050", Title: "many", State: domain.StateDone, Components: []string{"x"}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(fx.repo, "content", "features", "F-0050", "result.md"), "## What changed\n\n"+strings.Join(cites, " ")+"\n")
	if err := index.Update(fx.repo, fx.db, []string{"F-0050"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	p, err := TaskContext(fx.repo, fx.root, "T-0001", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Files) != 8 {
		t.Fatalf("%d files, want 8: %+v", len(p.Files), p.Files)
	}
}

// F-0672 crit. 4; F-0680 crit. 3
func TestContextFilesLeaveBeforeAnyRing(t *testing.T) {
	fx := newFilesFixture(t)
	full, err := TaskContext(fx.repo, fx.root, "T-0001", DefaultContextBudget)
	if err != nil || len(full.Files) == 0 || len(full.Items) == 0 {
		t.Fatalf("full package: %v, %d files, %d items", err, len(full.Files), len(full.Items))
	}
	// The text of the package once the files are cut, as the cut renders it
	// (with the line saying so): the real number the budget is measured on.
	cut := full
	cut.Files, cut.OmittedFiles = []ContextFile{}, len(full.Files)
	need := len(cut.Text())

	// A budget that fits that text: the files go, every ring item stays.
	p, err := TaskContext(fx.repo, fx.root, "T-0001", (need+3)/4)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Files) != 0 || p.OmittedFiles != len(full.Files) {
		t.Fatalf("files = %d, omitted %d; want 0 and %d", len(p.Files), p.OmittedFiles, len(full.Files))
	}
	if !reflect.DeepEqual(p.Items, full.Items) || p.Omitted != nil {
		t.Fatalf("a ring item left before the files: %+v omitted %v", p.Items, p.Omitted)
	}
	if !strings.Contains(p.Text(), "left out the 3 files to start reading") {
		t.Fatalf("text does not say the files were cut:\n%s", p.Text())
	}

	// One estimated token short of it: the files go first, then a ring item.
	q, err := TaskContext(fx.repo, fx.root, "T-0001", (need-1)/4)
	if err != nil {
		t.Fatal(err)
	}
	if len(q.Files) != 0 || q.OmittedFiles != len(full.Files) || len(q.Items) >= len(full.Items) || q.Omitted["c"] == 0 {
		t.Fatalf("files %d (omitted %d), items %d of %d, left out %v; want the files cut and then the ring (c) item",
			len(q.Files), q.OmittedFiles, len(q.Items), len(full.Items), q.Omitted)
	}
}

// saveDelivered adds a delivered feature of component comp whose result cites
// files, updated at upd.
func saveDelivered(t *testing.T, fx filesFixture, id string, comp, result string, upd time.Time) {
	t.Helper()
	if err := store.SaveFeature(fx.repo, store.Feature{ID: id, Title: "Feature " + id, State: domain.StateDone, Components: []string{comp}, CreatedAt: upd, UpdatedAt: upd}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(fx.repo, "content", "features", id, "result.md"), "## What changed\n\n"+result+"\n")
}

// F-0672 crit. 2; F-0680 crit. 3
func TestContextFilesNameTheNewestFeaturesFirst(t *testing.T) {
	fx := newFilesFixture(t)
	writeFile(t, filepath.Join(fx.root, "internal", "n.go"), "package internal\n")
	base := time.Now().UTC().Add(time.Hour) // after the fixture's own features
	// The id order (T < F < B reversed) is not the delivery order.
	saveDelivered(t, fx, "T-0040", "x", "`internal/n.go`", base.Add(3*time.Hour))
	saveDelivered(t, fx, "F-0060", "x", "`internal/n.go`", base.Add(time.Hour))
	saveDelivered(t, fx, "B-0005", "x", "`internal/n.go`", base.Add(4*time.Hour))
	saveDelivered(t, fx, "F-0061", "x", "`internal/n.go`", base.Add(2*time.Hour))
	if err := index.Rebuild(fx.repo, fx.db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	p, err := TaskContext(fx.repo, fx.root, "T-0001", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range p.Files {
		if f.Path == "internal/n.go" {
			if want := []string{"B-0005", "T-0040", "F-0061"}; !reflect.DeepEqual(f.Features, want) || f.Total != 4 {
				t.Fatalf("features = %v total %d, want %v total 4", f.Features, f.Total, want)
			}
			return
		}
	}
	t.Fatalf("internal/n.go not listed: %+v", p.Files)
}

// F-0672 crit. 2
func TestContextFilesNeverListAFileEveryResultCites(t *testing.T) {
	fx := newFilesFixture(t)
	// Every result with the section cites all.go, so its weight is ln(1) = 0.
	all := filepath.Join(fx.repo, "content", "features")
	entries, err := os.ReadDir(all)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		r := filepath.Join(all, e.Name(), "result.md")
		if body, err := os.ReadFile(r); err == nil {
			writeFile(t, r, string(body)+"`internal/all.go`\n")
		}
	}
	writeFile(t, filepath.Join(fx.root, "internal", "all.go"), "package internal\n")
	if err := index.Rebuild(fx.repo, fx.db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	p, err := TaskContext(fx.repo, fx.root, "T-0001", DefaultContextBudget)
	if err != nil || len(p.Files) == 0 {
		t.Fatalf("package: %v, files %+v", err, p.Files)
	}
	for _, f := range p.Files {
		if f.Path == "internal/all.go" {
			t.Fatalf("a file every result cites was listed: %+v", f)
		}
	}
}

// F-0672 crit. 3; F-0680 crit. 3
func TestContextFilesResolveSymlinksInsideTheRoot(t *testing.T) {
	fx := newFilesFixture(t)
	outside := filepath.Join(filepath.Dir(fx.root), "outside")
	writeFile(t, filepath.Join(outside, "o.go"), "package o\n")
	writeFile(t, filepath.Join(outside, "dir", "z.go"), "package z\n")
	for link, target := range map[string]string{
		"internal/outlink.go": filepath.Join(outside, "o.go"),             // a file outside the root
		"internal/outdir":     filepath.Join(outside, "dir"),              // a directory outside the root
		"internal/inlink.go":  filepath.Join(fx.root, "internal", "a.go"), // a file inside it
	} {
		if err := os.Symlink(target, filepath.Join(fx.root, filepath.FromSlash(link))); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}
	saveDelivered(t, fx, "F-0070", "x", "`internal/outlink.go` `internal/outdir/z.go` `internal/inlink.go`", time.Now().UTC())
	if err := index.Rebuild(fx.repo, fx.db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	// The project is reached through a symlinked root too.
	via := filepath.Join(t.TempDir(), "root-link")
	if err := os.Symlink(fx.root, via); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	for _, root := range []string{fx.root, via} {
		p, err := TaskContext(fx.repo, root, "T-0001", DefaultContextBudget)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range p.Files {
			got = append(got, f.Path)
		}
		if slices.Contains(got, "internal/outlink.go") || slices.Contains(got, "internal/outdir/z.go") {
			t.Fatalf("root %s: a path resolving outside the project was listed: %v", root, got)
		}
		if !slices.Contains(got, "internal/inlink.go") {
			t.Fatalf("root %s: a symlink to a file inside the project is missing: %v", root, got)
		}
	}
}

// F-0672 crit. 5
func TestContextFilesOmittedWithoutComponentOrIndex(t *testing.T) {
	fx := newFilesFixture(t)
	now := time.Now().UTC()
	if err := store.SaveFeature(fx.repo, store.Feature{ID: "T-0002", Title: "No component", State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	p, err := TaskContext(fx.repo, fx.root, "T-0002", DefaultContextBudget)
	if err != nil || p.Files == nil || len(p.Files) != 0 || strings.Contains(p.Text(), "## files") {
		t.Fatalf("no component: %v, files %v", err, p.Files)
	}
	if err := os.Remove(fx.db); err != nil {
		t.Fatal(err)
	}
	p, err = TaskContext(fx.repo, fx.root, "T-0001", DefaultContextBudget)
	if err != nil || p.Files == nil || len(p.Files) != 0 || strings.Contains(p.Text(), "## files") {
		t.Fatalf("no index: %v, files %v", err, p.Files)
	}
}

// F-0672 crit. 7; F-0680 crit. 4
func TestContextFilesNeverReadAResult(t *testing.T) {
	fx := newFilesFixture(t)
	before, err := TaskContext(fx.repo, fx.root, "T-0001", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(fx.repo, "content", "features", "F-0010")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"F-0011", "F-0012", "F-0013"} {
		if err := os.Remove(filepath.Join(fx.repo, "content", "features", f, "result.md")); err != nil {
			t.Fatal(err)
		}
	}
	after, err := TaskContext(fx.repo, fx.root, "T-0001", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before.Files, after.Files) || len(after.Files) == 0 {
		t.Fatalf("files changed with the results gone: %+v -> %+v", before.Files, after.Files)
	}
}

// rarityFixture is a backend with task T-0001 of the given components and
// delivered features, each citing its files; every file exists in the tree.
func rarityFixture(t *testing.T, task []string, feats []rarityFeat) filesFixture {
	t.Helper()
	tmp := t.TempDir()
	fx := filesFixture{repo: filepath.Join(tmp, "repo"), root: filepath.Join(tmp, "tree"), db: filepath.Join(tmp, "index.db")}
	now := time.Now().UTC()
	if err := store.SaveFeature(fx.repo, store.Feature{ID: "T-0001", Title: "Task", State: domain.StateInDevelopment, Components: task, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, g := range feats {
		if g.state == "" {
			g.state = domain.StateDone
		}
		if err := store.SaveFeature(fx.repo, store.Feature{ID: g.id, Title: "Feature " + g.id, State: g.state, Components: g.comps, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		var cites []string
		for _, f := range g.files {
			writeFile(t, filepath.Join(fx.root, "internal", f), "package internal\n")
			cites = append(cites, "`internal/"+f+"`")
		}
		writeFile(t, filepath.Join(fx.repo, "content", "features", g.id, "result.md"), "## What changed\n\n"+strings.Join(cites, " ")+"\n")
	}
	if err := index.Rebuild(fx.repo, fx.db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	return fx
}

type rarityFeat struct {
	id    string
	comps []string
	files []string
	state domain.FeatureState // done when empty
}

// rareScenario is 10 delivered features of b (three cite fb.go), 2 of r (both
// cite fr.go) and 20 of z, with the extra features given.
func rareScenario(extra ...rarityFeat) []rarityFeat {
	var feats []rarityFeat
	for i := 0; i < 10; i++ {
		fs := []string{"other.go"}
		if i < 3 {
			fs = []string{"fb.go"}
		}
		feats = append(feats, rarityFeat{id: fmt.Sprintf("F-%04d", 100+i), comps: []string{"b"}, files: fs})
	}
	for i := 0; i < 2; i++ {
		feats = append(feats, rarityFeat{id: fmt.Sprintf("F-%04d", 120+i), comps: []string{"r"}, files: []string{"fr.go"}})
	}
	for i := 0; i < 20; i++ {
		feats = append(feats, rarityFeat{id: fmt.Sprintf("F-%04d", 140+i), comps: []string{"z"}, files: []string{"other.go"}})
	}
	return append(feats, extra...)
}

func contextFilePaths(t *testing.T, fx filesFixture) []string {
	t.Helper()
	p, err := TaskContext(fx.repo, fx.root, "T-0001", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range p.Files {
		got = append(got, f.Path)
	}
	return got
}

// F-0680 crit. 1
func TestContextFilesPutARareComponentFirst(t *testing.T) {
	got := contextFilePaths(t, rarityFixture(t, []string{"b", "r"}, rareScenario()))
	// Counting: fb.go 3 x ln(33/4) = 6.3 beats fr.go 2 x ln(33/3) = 4.8. By
	// rarity (D = 32): fr.go 2 x (1+ln(33/3)) x ln(33/3), fb.go 3 x (1+ln(33/11)) x ln(33/4).
	if want := []string{"internal/fr.go", "internal/fb.go", "internal/other.go"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

// F-0680 crit. 1: the task itself and the features not delivered enter neither
// D nor D_c. Thirty in-development and candidate features of r would, counted,
// turn r into a common component and put fb.go back in front.
func TestContextFilesRarityCountsOnlyDeliveredFeatures(t *testing.T) {
	var extra []rarityFeat
	for i := 0; i < 30; i++ {
		st := domain.StateInDevelopment
		if i%2 == 1 {
			st = domain.StateCandidate
		}
		extra = append(extra, rarityFeat{id: fmt.Sprintf("F-%04d", 200+i), comps: []string{"r"}, state: st})
	}
	got := contextFilePaths(t, rarityFixture(t, []string{"b", "r"}, rareScenario(extra...)))
	if want := []string{"internal/fr.go", "internal/fb.go", "internal/other.go"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

// F-0680 crit. 2
func TestContextFilesUniversalComponentKeepsTodaysOrder(t *testing.T) {
	// Every delivered feature has x, so each weighs 1 and the order is the
	// counting one: a.go 3 x ln(11/4), o.go 6 x ln(11/7), b.go 2 x ln(11/3), c.go ln(11/2).
	feats := []rarityFeat{
		{id: "F-0101", comps: []string{"x"}, files: []string{"a.go", "b.go"}},
		{id: "F-0102", comps: []string{"x"}, files: []string{"a.go", "b.go"}},
		{id: "F-0103", comps: []string{"x"}, files: []string{"a.go"}},
		{id: "F-0104", comps: []string{"x"}, files: []string{"c.go"}},
	}
	for i := 0; i < 6; i++ {
		feats = append(feats, rarityFeat{id: fmt.Sprintf("F-%04d", 110+i), comps: []string{"x"}, files: []string{"o.go"}})
	}
	fx := rarityFixture(t, []string{"x"}, feats)
	p, err := TaskContext(fx.repo, fx.root, "T-0001", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range p.Files {
		got = append(got, f.Path)
	}
	if want := []string{"internal/a.go", "internal/o.go", "internal/b.go", "internal/c.go"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
}
