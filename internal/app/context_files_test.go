package app

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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

// F-0672 crit. 2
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

// F-0672 crit. 4
func TestContextFilesLeaveBeforeAnyRing(t *testing.T) {
	fx := newFilesFixture(t)
	full, err := TaskContext(fx.repo, fx.root, "T-0001", DefaultContextBudget)
	if err != nil || len(full.Files) == 0 || len(full.Items) == 0 {
		t.Fatalf("full package: %v, %d files, %d items", err, len(full.Files), len(full.Items))
	}
	bare := full
	bare.Files, bare.OmittedFiles = nil, len(full.Files) // what is left once they are cut, with the line saying so
	budget := len(bare.Text())/4 + 1 // the text without the block fits, with it does not
	p, err := TaskContext(fx.repo, fx.root, "T-0001", budget)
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

// F-0672 crit. 7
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
