package cli

import (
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
		"state from each topic's newest plan",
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
