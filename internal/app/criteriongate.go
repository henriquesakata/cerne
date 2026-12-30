package app

import (
	"cmp"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// ErrCriterionTestMissing is the sentinel for a complete attempted while a
// criterion has no marked test or a mark points at a missing criterion
// (F-0473). Like ErrResultIncomplete it is not bypassed by --force.
var ErrCriterionTestMissing = errors.New("criteria without a marked test")

// ErrDeliveryBranchAmbiguous is the sentinel for a complete that cannot tell
// which branch holds the delivery of the card: more than one branch cites it,
// or a local branch and its origin/ twin diverged (F-0658).
var ErrDeliveryBranchAmbiguous = errors.New("more than one branch holds the delivery")

// DeliveryRef names the branch whose tree is the delivery of f when the
// checkout at projDir is not (F-0658). "" means read the checkout: f is an
// epic, the pin base or the delivery cannot be read, HEAD already cites f, or
// no branch of f exists. A local branch and its origin/ twin count as one: the
// tip that contains the other. No fetch: only refs already in the clone.
func DeliveryRef(repoDir, projDir string, f store.Feature) (ref, base string, err error) {
	cfg, _, lerr := project.LoadConfig(projDir)
	if lerr != nil {
		cfg = project.Config{}
	}
	if all, _ := store.LoadAllFeatures(repoDir); lint.IsEpic(f.ID, all) {
		return "", "", nil
	}
	d, derr := gauntlet.ReadDeliveryAt(projDir, cfg.PinBranch, "")
	if derr != nil || d.Cites(f.ID) {
		return "", "", nil
	}
	found, _, err := gauntlet.FeatureBranches(projDir, cfg.PinBranch, []string{f.ID})
	if err != nil {
		return "", "", nil
	}
	var refs []string // one per branch name, refs are sorted so origin/X follows X only by name
	byName := map[string][]string{}
	for _, r := range found[f.ID] {
		n := strings.TrimPrefix(r, "origin/")
		if len(byName[n]) == 0 {
			refs = append(refs, n)
		}
		byName[n] = append(byName[n], r)
	}
	slices.Sort(refs)
	tips := make([]string, 0, len(refs))
	for _, n := range refs {
		twins := byName[n]
		if len(twins) == 1 {
			tips = append(tips, twins[0])
			continue
		}
		local, remote := n, "origin/"+n
		switch {
		case isAncestor(projDir, remote, local):
			tips = append(tips, local)
		case isAncestor(projDir, local, remote):
			tips = append(tips, remote)
		default:
			return "", "", fmt.Errorf("%w: %s and %s diverged; pass --ref <branch> to pick one", ErrDeliveryBranchAmbiguous, local, remote)
		}
	}
	switch len(tips) {
	case 0:
		return "", "", nil
	case 1:
		return tips[0], d.Ref, nil
	}
	return "", "", fmt.Errorf("%w: %s cites %s; pass --ref <branch> to pick one", ErrDeliveryBranchAmbiguous, strings.Join(tips, ", "), f.ID)
}

// isAncestor reports whether a is reachable from b.
func isAncestor(dir, a, b string) bool {
	defer telemetry.Git()()
	return exec.Command("git", "-C", dir, "merge-base", "--is-ancestor", a, b).Run() == nil
}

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
	_, err := criterionGate(repoDir, projDir, f, ref)
	return err
}

// criterionGate is CheckCriterionTestsAt plus the criteria of f the marks
// prove, which owe no line in the result (F-0795); none where the rule is off.
func criterionGate(repoDir, projDir string, f store.Feature, ref string) (marked []int, refused error) {
	if !project.CriterionTestsEnabled(projDir) {
		return nil, nil
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, nil // the gate never blocks on an unreadable log
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		cfg = project.Config{}
	}
	// An epic is proven by its children (F-0534); whether f is one is known
	// only from the whole list. An unreadable list leaves f charged as a plain feature.
	all, listErr := store.LoadAllFeatures(repoDir)
	idx := ScanProjectTests(projDir, cfg)
	if ref != "" {
		if idx, err = scanRefTests(projDir, cfg, ref); err != nil {
			return nil, fmt.Errorf("reading the test files of %s: %w", ref, err)
		}
	}
	if listErr == nil { // unreadable: f may be an epic, so every line is owed
		marked = lint.MarkedCriteria(repoDir, f, all, events, idx)
	}
	findings := lint.CheckCriterionTests(repoDir, f, all, events, idx)
	if len(findings) == 0 {
		return marked, nil
	}
	var b strings.Builder
	// A checkout that is not the delivery has no mark of it: say so first
	// (an epic is proven by its children, whose commits cite their own ids).
	if head := cmp.Or(ref, "HEAD"); !lint.IsEpic(f.ID, all) {
		if d, err := gauntlet.ReadDeliveryAt(projDir, cfg.PinBranch, ref); err == nil && !d.Cites(f.ID) {
			fmt.Fprintf(&b, "no commit from %s to %s cites %s; no branch of the card was found; if its delivery is on a branch, pass --ref <branch>\n", d.Ref, head, f.ID)
		}
	}
	fmt.Fprintf(&b, "%d problem(s):", len(findings))
	for _, fi := range findings {
		b.WriteString("\n  - " + fi.Detail)
	}
	b.WriteString("\n— mark each proving test with a comment `" + f.ID + " crit. N` (a bug: `" + f.ID + "`), or disable the rule with `cerne settings set lint.criterion_tests false --scope project`")
	return marked, fmt.Errorf("%w — %s", ErrCriterionTestMissing, b.String())
}

// checkoutMarks is the criteria of f the test marks of the checkout prove, for
// a reader that words no refusal: unlike criterionGate it runs no git (F-0795).
func checkoutMarks(repoDir, projDir string, f store.Feature) []int {
	if !project.CriterionTestsEnabled(projDir) {
		return nil
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil
	}
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil // f may be an epic
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		cfg = project.Config{}
	}
	return lint.MarkedCriteria(repoDir, f, all, events, scanKept(projDir, cfg))
}

// scanKept is ScanProjectTests reading again only the test files that changed,
// with the marks 'next' and the lint keep (F-0777).
func scanKept(projDir string, cfg project.Config) lint.TestIndex {
	reuse := OpenLintReuse(cfg)
	if reuse == nil {
		return ScanProjectTests(projDir, cfg)
	}
	idx := reuse.ScanTestMarks(projDir, cfg.TestRoots, cfg.TestPatterns)
	SaveLintReuse(cfg, reuse)
	return idx
}

// EpicOpenCriteria counts the criteria of epic its complete would refuse as
// untested (B-0144): the criterion-without-test findings of the same gate, so
// 0 whenever the gate is off, blind or cannot read the log. all is where the
// epic finds its children.
func EpicOpenCriteria(repoDir, projDir string, epic store.Feature, all []store.Feature) int {
	return EpicOpenCriteriaScanned(repoDir, projDir, epic, all, ScanProjectTests)
}

// EpicOpenCriteriaScanned is EpicOpenCriteria with the caller's scan of the
// test files (next reuses the marks of unchanged files, F-0777).
func EpicOpenCriteriaScanned(repoDir, projDir string, epic store.Feature, all []store.Feature, scan func(string, project.Config) lint.TestIndex) int {
	if !project.CriterionTestsEnabled(projDir) {
		return 0
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return 0
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		cfg = project.Config{}
	}
	n := 0
	for _, fi := range lint.CheckCriterionTests(repoDir, epic, all, events, scan(projDir, cfg)) {
		if fi.Rule == lint.RuleCriterionWithoutTest {
			n++
		}
	}
	return n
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
