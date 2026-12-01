package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

func superpowersFixtureFiles() map[string]string {
	return map[string]string{
		"docs/superpowers/specs/2026-01-02-export-design.md": "# Export CSV\n",
		"docs/superpowers/plans/2026-01-03-export.md":        "# Export plan\n- [x] a\n- [ ] b\n",
		"docs/superpowers/plans/2026-01-01-export.md":        "# Old export plan\n",
		"docs/superpowers/specs/2026-02-01-login-design.md":  "# Login\n",
		"docs/superpowers/plans/2026-02-02-login.md":         "# Login plan\n- [ ] a\n",
		"docs/superpowers/reports/r1.md":                     "report\n",
		"docs/superpowers/reports/r2.md":                     "report\n",
	}
}

func TestImportSuperpowersDryRun(t *testing.T) {
	// F-0541 crit. 8, 6, 3
	projDir, _, _ := setupProject(t)
	treeDir := t.TempDir()
	writeTree(t, treeDir, superpowersFixtureFiles())

	out, err := execCerne(t, "import", "--root", treeDir, "--dir", projDir)
	if err != nil {
		t.Fatalf("dry-run: %v\n%s", err, out)
	}
	for _, want := range []string{
		"Export CSV [in_development] docs/superpowers/specs/2026-01-02-export-design.md + docs/superpowers/plans/2026-01-03-export.md",
		"Login [approved] docs/superpowers/specs/2026-02-01-login-design.md + docs/superpowers/plans/2026-02-02-login.md",
		"1 older version(s) not imported",
		"docs/superpowers/plans/2026-01-01-export.md",
		"2 other file(s)",
		"Login",
		"cerne feature start",
		"inferred from the documents, not given by a human",
		"state from the spec's status line, else from the plans' checkboxes",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("dry-run output missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "approved 1") {
		t.Errorf("feature breakdown should count the approved state:\n%s", out)
	}
}

func TestImportSuperpowersSpecArrivingLaterDoesNotDuplicate(t *testing.T) {
	// F-0541 crit. 7
	projDir, _, repoDir := setupProject(t)
	treeDir := t.TempDir()
	writeTree(t, treeDir, map[string]string{"docs/superpowers/plans/2026-01-03-export.md": "# Export plan\n- [ ] a\n"})
	if out, err := execCerne(t, "import", "--root", treeDir, "--yes", "--dir", projDir); err != nil {
		t.Fatalf("first import: %v\n%s", err, out)
	}
	writeTree(t, treeDir, map[string]string{"docs/superpowers/specs/2026-01-02-export-design.md": "# Export, a new title\n"})
	if out, err := execCerne(t, "import", "--root", treeDir, "--yes", "--dir", projDir); err != nil {
		t.Fatalf("second import: %v\n%s", err, out)
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(features) != 1 {
		t.Fatalf("features = %d, want 1", len(features))
	}
}

func TestImportSuperpowersJoinsPhasesIntoOnePlan(t *testing.T) {
	// F-0541 crit. 2
	projDir, _, repoDir := setupProject(t)
	treeDir := t.TempDir()
	writeTree(t, treeDir, map[string]string{
		"docs/superpowers/specs/2026-01-01-big-design.md": "# Big\n\n**Status:** superseded\n",
		"docs/superpowers/plans/2026-01-02-big-p1.md":     "# P1\n**Spec:** docs/superpowers/specs/2026-01-01-big-design.md\n- [x] a\n",
		"docs/superpowers/plans/2026-01-03-big-p2.md":     "# P2\n**Spec:** docs/superpowers/specs/2026-01-01-big-design.md\n- [x] b\n",
	})
	out, err := execCerne(t, "import", "--root", treeDir, "--yes", "--dir", projDir)
	if err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil || len(features) != 1 || string(features[0].State) != "superseded" {
		t.Fatalf("one superseded feature expected: %v %+v", err, features)
	}
	plan, err := os.ReadFile(filepath.Join(repoDir, "content", "features", features[0].ID, "plan.md"))
	if err != nil {
		t.Fatal(err)
	}
	p := string(plan)
	if i, j := strings.Index(p, "**2026-01-02-big-p1.md**"), strings.Index(p, "**2026-01-03-big-p2.md**"); i < 0 || j < i {
		t.Fatalf("joined plan.md written in date order:\n%s", p)
	}
}

func TestImportSuperpowersRewritesLinksAgainstEachFile(t *testing.T) {
	// F-0541 crit. 1, 2
	projDir, _, repoDir := setupProject(t)
	treeDir := t.TempDir()
	writeTree(t, treeDir, map[string]string{
		"docs/superpowers/specs/2026-01-01-big-design.md": "# Big\n\nPlan: [the plan](../plans/2026-01-03-big-p2.md) and [ext](https://example.com/x.md).\n",
		"docs/superpowers/plans/2026-01-02-big-p1.md":     "# P1\n**Spec:** docs/superpowers/specs/2026-01-01-big-design.md\nSee [spec](../specs/2026-01-01-big-design.md).\n- [x] a\n",
		"docs/superpowers/plans/2026-01-03-big-p2.md":     "# P2\n**Spec:** docs/superpowers/specs/2026-01-01-big-design.md\nSee [p1](2026-01-02-big-p1.md) and [gone](../specs/nothing.md).\n- [x] b\n",
	})
	if out, err := execCerne(t, "import", "--root", treeDir, "--yes", "--dir", projDir); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil || len(features) != 1 {
		t.Fatalf("one feature expected: %v %+v", err, features)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(repoDir, "content", "features", features[0].ID, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if spec := read("spec.md"); !strings.Contains(spec, "[the plan](plan.md)") || !strings.Contains(spec, "(https://example.com/x.md)") {
		t.Fatalf("spec links:\n%s", spec)
	}
	plan := read("plan.md")
	for _, want := range []string{"[spec](spec.md)", "[p1](plan.md)", "[gone](../specs/nothing.md)"} {
		if !strings.Contains(plan, want) {
			t.Errorf("plan missing %q:\n%s", want, plan)
		}
	}
}

func TestImportSuperpowersReportsNewFilesOfImportedTopic(t *testing.T) {
	// F-0541 crit. 7
	projDir, _, repoDir := setupProject(t)
	treeDir := t.TempDir()
	writeTree(t, treeDir, map[string]string{
		"docs/superpowers/specs/2026-01-01-big-design.md": "# Big\n",
		"docs/superpowers/plans/2026-01-02-big-p1.md":     "# P1\n**Spec:** docs/superpowers/specs/2026-01-01-big-design.md\n- [ ] a\n",
	})
	if out, err := execCerne(t, "import", "--root", treeDir, "--yes", "--dir", projDir); err != nil {
		t.Fatalf("first import: %v\n%s", err, out)
	}
	writeTree(t, treeDir, map[string]string{
		"docs/superpowers/plans/2026-02-01-big-p2.md": "# P2\n**Spec:** docs/superpowers/specs/2026-01-01-big-design.md\n- [ ] b\n",
	})
	for _, args := range [][]string{{"import", "--root", treeDir, "--dir", projDir}, {"import", "--root", treeDir, "--yes", "--dir", projDir}} {
		out, err := execCerne(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if !strings.Contains(out, "topic Big already imported; new file(s) not imported: docs/superpowers/plans/2026-02-01-big-p2.md") {
			t.Errorf("%v must report the new phase:\n%s", args, out)
		}
	}
	// The unchanged second run stays quiet about files already imported.
	out, err := execCerne(t, "import", "--root", treeDir, "--dir", projDir)
	if err != nil || strings.Contains(out, "big-p1.md") {
		t.Fatalf("files already imported are not reported: %v\n%s", err, out)
	}
	if features, _ := store.LoadAllFeatures(repoDir); len(features) != 1 {
		t.Fatalf("features = %d, want 1", len(features))
	}
}

func TestImportSuperpowersReimportDoesNotDuplicate(t *testing.T) {
	// F-0541 crit. 7
	projDir, _, repoDir := setupProject(t)
	treeDir := t.TempDir()
	writeTree(t, treeDir, superpowersFixtureFiles())

	out, err := execCerne(t, "import", "--root", treeDir, "--yes", "--dir", projDir)
	if err != nil {
		t.Fatalf("first import: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Imported as approved (1): Login") {
		t.Fatalf("--yes summary must name the approved features:\n%s", out)
	}
	out, err = execCerne(t, "import", "--root", treeDir, "--yes", "--dir", projDir)
	if err != nil {
		t.Fatalf("second import: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Everything already imported") {
		t.Fatalf("second import should skip everything:\n%s", out)
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(features) != 2 {
		t.Fatalf("features = %d, want 2", len(features))
	}
}
