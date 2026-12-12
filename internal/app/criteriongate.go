package app

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrCriterionTestMissing is the sentinel for a complete attempted while a
// criterion has no marked test or a mark points at a missing criterion
// (F-0473). Like ErrResultIncomplete it is not bypassed by --force.
var ErrCriterionTestMissing = errors.New("criteria without a marked test")

// ScanProjectTests reads the test marks of the project at projDir under its
// .cernerc test_roots / test_patterns (F-0473).
func ScanProjectTests(projDir string, cfg project.Config) lint.TestIndex {
	return lint.ScanTestMarks(projDir, cfg.TestRoots, cfg.TestPatterns)
}

// CheckCriterionTests refuses when the entity has criterion-without-test or
// orphan-criterion-test findings (F-0473 criterion 6), listing what is pending
// with the form of the mark. Inert when lint.criterion_tests is off (criterion
// 10) or the scan finds no test file at all (criterion 8).
func CheckCriterionTests(repoDir, projDir string, f store.Feature) error {
	return CheckCriterionTestsAt(repoDir, projDir, f, "")
}

// CheckCriterionTestsAt is CheckCriterionTests reading the marks from the
// files of ref's tree instead of the disk ("" is the checkout) (F-0592).
func CheckCriterionTestsAt(repoDir, projDir string, f store.Feature, ref string) error {
	if !project.CriterionTestsEnabled(projDir) {
		return nil
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil // the gate never blocks on an unreadable log
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		cfg = project.Config{}
	}
	// An epic is proven by its children (F-0534); whether f is one is known
	// only from the whole list. An unreadable list leaves f charged as a plain feature.
	all, _ := store.LoadAllFeatures(repoDir)
	idx := ScanProjectTests(projDir, cfg)
	if ref != "" {
		if idx, err = scanRefTests(projDir, cfg, ref); err != nil {
			return fmt.Errorf("reading the test files of %s: %w", ref, err)
		}
	}
	findings := lint.CheckCriterionTests(repoDir, f, all, events, idx)
	if len(findings) == 0 {
		return nil
	}
	var b strings.Builder
	// A checkout that is not the delivery has no mark of it: say so first
	// (an epic is proven by its children, whose commits cite their own ids).
	if head := cmp.Or(ref, "HEAD"); !lint.IsEpic(f.ID, all) {
		if d, err := gauntlet.ReadDeliveryAt(projDir, cfg.PinBranch, ref); err == nil && !d.Cites(f.ID) {
			fmt.Fprintf(&b, "no commit from %s to %s cites %s; if its delivery is on another branch, run complete there or pass --ref <branch>\n", d.Ref, head, f.ID)
		}
	}
	fmt.Fprintf(&b, "%d problem(s):", len(findings))
	for _, fi := range findings {
		b.WriteString("\n  - " + fi.Detail)
	}
	b.WriteString("\n— mark each proving test with a comment `" + f.ID + " crit. N` (a bug: `" + f.ID + "`), or disable the rule with `cerne settings set lint.criterion_tests false`")
	return fmt.Errorf("%w — %s", ErrCriterionTestMissing, b.String())
}

// scanRefTests reads the test marks of ref's tree: the files under projDir
// and under the test_roots inside the repository, by the disk scan's filter;
// a root outside the repository is read from the disk (F-0592).
func scanRefTests(projDir string, cfg project.Config, ref string) (lint.TestIndex, error) {
	prefix, err := gauntlet.RepoPrefix(projDir)
	if err != nil {
		return lint.TestIndex{}, err
	}
	var names, objects, outside []string
	seen := map[string]bool{}
	for _, r := range append([]string{"."}, cfg.TestRoots...) {
		if !filepath.IsAbs(r) {
			r = filepath.Join(projDir, r)
		}
		rel, err := filepath.Rel(projDir, r)
		sub := path.Clean(prefix + filepath.ToSlash(rel)) // from the repository root
		if err != nil || sub == ".." || strings.HasPrefix(sub, "../") {
			outside = append(outside, r)
			continue
		}
		if sub == "." {
			sub = ""
		}
		files, err := gauntlet.TreeFiles(projDir, ref, sub)
		if err != nil {
			return lint.TestIndex{}, err
		}
		for _, f := range files {
			// the skip rules apply below the root, as the disk walk does (F-0592)
			below := strings.TrimPrefix(f.Path, strings.TrimSuffix(sub, "/")+"/")
			if sub == "" {
				below = f.Path
			}
			if !seen[f.Path] && lint.IsTestFile(below, f.Size, cfg.TestPatterns) {
				seen[f.Path] = true
				names, objects = append(names, below), append(objects, f.Object)
			}
		}
	}
	blobs, err := gauntlet.ReadBlobs(projDir, objects)
	if err != nil {
		return lint.TestIndex{}, err
	}
	var idx lint.TestIndex
	for i, name := range names { // named from the root they were found under, as the disk scan does
		idx.Files++
		idx.Marks = append(idx.Marks, lint.ParseTestMarks(name, string(blobs[i]))...)
	}
	if len(outside) > 0 {
		disk := lint.ScanDiskRoots(projDir, outside, cfg.TestPatterns)
		idx.Files += disk.Files
		idx.Marks = append(idx.Marks, disk.Marks...)
	}
	return idx, nil
}
