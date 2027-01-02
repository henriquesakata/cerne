package lint

import (
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/mdlink"
	"github.com/henriquesakata/cerne/internal/store"
)

// criterionTestSince is the rule's release cutoff (F-0473): only entities whose
// latest feature.started is after it are charged. Earlier ones were built
// before the mark existed and flagging them would be retroactive noise.
var criterionTestSince = time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)

// skippedTestSince is the release cutoff of the always skipped test (F-0833
// crit. 7): a card whose latest start is not after it takes such a mark as before.
var skippedTestSince = time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC)

// ChargedTo is x as card id is charged for it, by the date the card started.
func (x TestIndex) ChargedTo(id string, events []domain.Event) TestIndex {
	if startedBeforeSkipRule(id, events) {
		x.Marks = asRunning(x.Marks)
	}
	return x
}

func startedBeforeSkipRule(id string, events []domain.Event) bool {
	at := lastStart(id, events)
	return !at.IsZero() && !at.After(skippedTestSince)
}

// asRunning is marks with none taken as skipped, copied only when one is.
func asRunning(marks []TestMark) []TestMark {
	if !slices.ContainsFunc(marks, func(m TestMark) bool { return m.Skipped }) {
		return marks
	}
	out := slices.Clone(marks)
	for i := range out {
		out[i].Skipped = false
	}
	return out
}

// SkippedChildNote is SkippedMarkNote over what child id lacks a proof for.
func SkippedChildNote(repoDir, id string, idx TestIndex) string {
	_, note := childProven(repoDir, store.Feature{ID: id}, idx)
	return note
}

// SkippedMarkNote says where the criteria nums of id are marked in a test that
// is always skipped (no nums: any mark of the id), "" when nowhere.
func SkippedMarkNote(x TestIndex, id string, nums ...int) string {
	var at []string
	for _, m := range x.Marks {
		if m.Skipped && m.ID == id && (len(nums) == 0 || slices.ContainsFunc(m.Nums, func(n int) bool { return slices.Contains(nums, n) })) {
			at = append(at, fmt.Sprintf("%s:%d", m.File, m.Line))
		}
	}
	if len(at) == 0 {
		return ""
	}
	return fmt.Sprintf("marked in an always skipped test (%s), which proves nothing", strings.Join(at, ", "))
}

// lastStart is the time of the latest feature.started of id, zero when none.
func lastStart(id string, events []domain.Event) (last time.Time) {
	for _, e := range events {
		if e.EntityID == id && e.Type == "feature.started" && e.At.After(last) {
			last = e.At
		}
	}
	return last
}

// DefaultTestPatterns are the test-file name patterns used when .cernerc
// declares none (F-0473 criterion 9).
var DefaultTestPatterns = []string{"*_test.go", "*.test.*", "*.spec.*", "test_*.py", "*_test.py"}

// skipScanDirs are never entered by the test scan: vendored, generated or
// tool-owned trees whose files are not the project's tests.
var skipScanDirs = map[string]bool{".git": true, "node_modules": true, "vendor": true, "dist": true, ".docs": true, ".claude": true}

// maxTestFileBytes bounds one scanned file; a bigger one is not a hand-written test.
const maxTestFileBytes = 2 << 20

// TestMark is one comment in a test file claiming to prove criteria of an
// entity: Nums is empty for a bug mark (B-NNNN).
type TestMark struct {
	ID   string
	Nums []int
	File string
	Line int
	// Skipped says the mark is in a test that is always skipped (F-0833).
	Skipped bool
}

// TestIndex is the scan's result: how many test files were read and every mark
// found. The rule takes it ready-made so it stays pure (the drift pattern, F-0113).
type TestIndex struct {
	Files int
	Marks []TestMark
}

// critLabel is every accepted spelling of "criterion".
const critLabel = `crit(?:\.|erion|eria|érios?|erios?|ério)?`

var (
	// "F-0473 crit. 3", "crit. 1, 2", "crit. 1, crit. 8" (the label may repeat
	// after a separator, B-0117), "criterion 4", "critério 5", "criteria 1 and 2".
	critMarkRe = regexp.MustCompile(`\b(` + domain.FeatureIDPrefix() + `-\d{4,})\s+` + critLabel + `\s*(\d+(?:\s*(?:,|e|and|&)\s*(?:` + critLabel + `\s*)?\d+)*)`)
	bugMarkRe  = regexp.MustCompile(`\bB-\d{4,}\b`)
	numRe      = regexp.MustCompile(`\d+`)
	// first comment opener on a line; marks only count after it
	commentOpenRe = regexp.MustCompile(`//|/\*|#|--|^\s*\*`)
)

// ParseTestMarks returns the marks in one test file: only text after a comment
// opener counts, so a string literal or code never marks a criterion. The
// file's extension says how to tell a mark in an always skipped test (F-0833).
func ParseTestMarks(file, text string) []TestMark {
	var out []TestMark
	for i, line := range strings.Split(text, "\n") {
		loc := commentOpenRe.FindStringIndex(line)
		if loc == nil {
			continue
		}
		c := domain.WithoutBaseIDs(line[loc[0]:])
		for _, m := range critMarkRe.FindAllStringSubmatch(c, -1) {
			mk := TestMark{ID: m[1], File: file, Line: i + 1}
			for _, d := range numRe.FindAllString(m[2], -1) {
				n, _ := strconv.Atoi(d)
				mk.Nums = append(mk.Nums, n)
			}
			out = append(out, mk)
		}
		for _, id := range bugMarkRe.FindAllString(c, -1) {
			out = append(out, TestMark{ID: id, File: file, Line: i + 1})
		}
	}
	if len(out) > 0 {
		if skipped := skippedLines(file, text); skipped != nil {
			for i := range out {
				out[i].Skipped = skipped[out[i].Line-1]
			}
		}
	}
	return out
}

// ScanTestMarks reads the test files under projDir and every extra root
// (relative roots resolve against projDir) whose base name matches a pattern
// (DefaultTestPatterns when empty) and returns their marks. A root that does
// not exist is skipped: the scan is advisory, never a reason to fail.
func ScanTestMarks(projDir string, roots, patterns []string) TestIndex {
	return ScanDiskRoots(projDir, append([]string{projDir}, roots...), patterns)
}

// ScanDiskRoots is ScanTestMarks over exactly the given roots, projDir not
// among them unless listed (F-0592: the roots a ref cannot read).
func ScanDiskRoots(projDir string, roots, patterns []string) TestIndex {
	return (*Reuse)(nil).ScanDiskRoots(projDir, roots, patterns)
}

// ScanTestMarks is ScanTestMarks reading again only the test files whose size
// or modification time changed since r kept their marks (F-0777).
func (r *Reuse) ScanTestMarks(projDir string, roots, patterns []string) TestIndex {
	return r.ScanDiskRoots(projDir, append([]string{projDir}, roots...), patterns)
}

// ScanDiskRoots is ScanDiskRoots reading again only what changed.
func (keep *Reuse) ScanDiskRoots(projDir string, roots, patterns []string) TestIndex {
	if len(patterns) == 0 {
		patterns = DefaultTestPatterns
	}
	var idx TestIndex
	seen := map[string]bool{}
	for _, r := range roots {
		if !filepath.IsAbs(r) {
			r = filepath.Join(projDir, r)
		}
		_ = filepath.WalkDir(r, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if p != r && skipScanDirs[d.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			if seen[p] || !matchesAny(patterns, d.Name()) {
				return nil
			}
			seen[p] = true
			info, err := d.Info()
			if err != nil || info.Size() > maxTestFileBytes {
				return nil
			}
			rel := p
			if x, err := filepath.Rel(projDir, p); err == nil && !strings.HasPrefix(x, "..") {
				rel = x
			}
			if marks, ok := keep.fileMarks(p, filepath.ToSlash(rel), info); ok {
				idx.Files++
				idx.Marks = append(idx.Marks, marks...)
			}
			return nil
		})
	}
	return idx
}

// ScanTrackedTestMarks is ScanTestMarks over the files git tracks (paths
// relative to projDir) instead of the file system, for the risk gate
// (F-0516): a test git ignores or never added — a gitignored checkout under
// the tree, a tmp/ — proves nothing the delivery carries.
func (r *Reuse) ScanTrackedTestMarks(projDir string, files, patterns []string) TestIndex {
	var idx TestIndex
	for _, rel := range files {
		if !IsTestFile(rel, 0, patterns) {
			continue
		}
		p := filepath.Join(projDir, filepath.FromSlash(rel))
		info, err := os.Stat(p)
		if err != nil || info.Size() > maxTestFileBytes {
			continue
		}
		if marks, ok := r.fileMarks(p, filepath.ToSlash(rel), info); ok {
			idx.Files++
			idx.Marks = append(idx.Marks, marks...)
		}
	}
	return idx
}

// IsTestFile reports whether the file rel of size bytes is one the scan
// reads: not under a skipped directory, named like a test, not too big.
func IsTestFile(rel string, size int64, patterns []string) bool {
	if len(patterns) == 0 {
		patterns = DefaultTestPatterns
	}
	rel = filepath.ToSlash(rel)
	return size <= maxTestFileBytes && matchesAny(patterns, path.Base(rel)) &&
		!slices.ContainsFunc(strings.Split(path.Dir(rel), "/"), func(seg string) bool { return skipScanDirs[seg] })
}

func matchesAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}

// manualVerificationRe is the dispensing suffix of a criterion, in either
// documentation language.
const manualVerificationPT = "verificação manual"

var manualVerificationRe = regexp.MustCompile(`(?i)\((?:verificação manual|manual verification)(?::[^)]*)?\)\s*\.?\s*$`)

// manualMarkInLineRe is the same mark anywhere in a line: in the result's
// Acceptance the author writes it after the evidence, not at the criterion's end.
var manualMarkInLineRe = regexp.MustCompile(`(?i)\((?:verificação manual|manual verification)(?::[^)]*)?\)`)

// resultDispensed returns the criteria whose line in the result's Acceptance
// cites that one criterion alone and carries the manual-verification mark (F-0553).
func resultDispensed(result []byte) map[int]bool {
	out := map[int]bool{}
	in, fenced := false, false
	for _, l := range strings.Split(string(result), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if h, ok := strings.CutPrefix(l, "## "); ok {
			in = doclang.IsSection(doclang.Result, 1, h)
			continue
		}
		if !in || !manualMarkInLineRe.MatchString(l) {
			continue
		}
		if cs := doclang.Citations(l); len(cs) == 1 && !cs[0].Plural && len(cs[0].Numbers) == 1 && len(cs[0].Ranges) == 0 {
			out[cs[0].Numbers[0]] = true
		}
	}
	return out
}

// dispensedOf is the criteria of feature id dispensed from a test: the spec's
// mark plus the result's (F-0553).
func dispensedOf(repoDir, id string, specDispensed map[int]bool) map[int]bool {
	result, _ := os.ReadFile(filepath.Join(repoDir, "content", "features", id, "result.md"))
	out := map[int]bool{}
	for n, v := range specDispensed {
		out[n] = v
	}
	for n := range resultDispensed(result) {
		out[n] = true
	}
	return out
}

// underCriterionRule reports whether an entity is charged: in development or
// closed, with its latest start after the release cutoff (F-0473 criterion 7).
// Rejected, superseded, never-started and earlier-started entities are exempt.
func underCriterionRule(f store.Feature, events []domain.Event) bool {
	switch f.State {
	case domain.StateInDevelopment, domain.StateImplemented, domain.StateDone:
	default:
		return false
	}
	return lastStart(f.ID, events).After(criterionTestSince)
}

// specCriterionTexts returns the numbered criteria of a spec, in order, with
// their text and whether the author dispensed them from a test: the mark ends
// the criterion's first line or its whole body, up to the next numbered item
// (B-0111).
func specCriterionTexts(spec []byte) (nums []int, text map[int]string, dispensed map[int]bool) {
	text, dispensed = map[int]string{}, map[int]bool{}
	nums, bodies := criterionBodies(spec)
	for _, n := range nums {
		lines := bodies[n]
		first := strings.TrimSpace(numberedItemRe.ReplaceAllString(lines[0], ""))
		dispensed[n] = manualVerificationRe.MatchString(first)
		for i := len(lines) - 1; i > 0; i-- { // the last non-blank line after the first
			if strings.TrimSpace(lines[i]) != "" {
				dispensed[n] = dispensed[n] || manualVerificationRe.MatchString(lines[i])
				break
			}
		}
		if r := []rune(first); len(r) > 80 {
			first = string(r[:80]) + "…"
		}
		text[n] = first
	}
	return nums, text, dispensed
}

// criterionBodies returns the numbered criteria of a spec, in order, with the
// lines of each one's body: its numbered line and every line after it, up to
// the next numbered item (B-0111). The lines under a repeated number belong to
// no criterion.
func criterionBodies(spec []byte) (nums []int, bodies map[int][]string) {
	bodies = map[int][]string{}
	cur := 0 // the criterion the lines belong to; 0 = none
	for _, l := range criteriaLines(spec) {
		if m := numberedItemRe.FindStringSubmatch(l.Text); m != nil {
			n, _ := strconv.Atoi(m[1])
			if _, dup := bodies[n]; dup {
				cur = 0
				continue
			}
			cur = n
			nums = append(nums, n)
		}
		if cur > 0 {
			bodies[cur] = append(bodies[cur], l.Text)
		}
	}
	return nums, bodies
}

// CriterionTestFindings cross-checks each charged entity's criteria with the
// test marks (F-0473): criterion-without-test, orphan-criterion-test, and one
// criterion-tests-config when no test file was found at all (then nothing else
// is charged — the scan is blind, not the author). Reads only the backend's
// spec; never runs a test.
func CriterionTestFindings(repoDir string, features []store.Feature, events []domain.Event, idx TestIndex) []Finding {
	return criterionFindings(repoDir, features, features, events, idx)
}

// criterionFindings charges the entities of `features`; `all` is where an epic
// finds its children (F-0534).
func criterionFindings(repoDir string, features, all []store.Feature, events []domain.Event, idx TestIndex) []Finding {
	var charged []store.Feature
	for _, f := range features {
		if underCriterionRule(f, events) {
			charged = append(charged, f)
		}
	}
	if len(charged) == 0 {
		return nil
	}
	if idx.Files == 0 {
		return []Finding{{
			Rule:   RuleCriterionTestsConfig,
			Detail: "no test file found in the project root or in test_roots — criterion-to-test links cannot be checked; set test_roots / test_patterns in .cernerc",
		}}
	}
	byID := map[string][]TestMark{}
	for _, m := range idx.Marks {
		byID[m.ID] = append(byID[m.ID], m)
	}
	cite := doclang.Display(doclang.Criterion, store.DocsLanguage(repoDir))
	var out []Finding
	for _, f := range charged {
		cidx, marks := idx.ChargedTo(f.ID, events), byID[f.ID]
		if startedBeforeSkipRule(f.ID, events) {
			marks = asRunning(marks)
		}
		if strings.HasPrefix(f.ID, "B-") {
			out = append(out, bugFindings(f, marks, cidx)...)
			continue
		}
		out = append(out, specFindings(repoDir, f, all, marks, cidx, cite)...)
	}
	return out
}

// bugFindings charges a bug with one regression test that runs.
func bugFindings(f store.Feature, marks []TestMark, idx TestIndex) []Finding {
	if slices.ContainsFunc(marks, func(m TestMark) bool { return !m.Skipped }) {
		return nil
	}
	detail := fmt.Sprintf(`bug %s (%s) has no regression test marked "%s" — add a comment %s to the test that reproduces it`, f.ID, f.Title, f.ID, f.ID)
	if note := SkippedMarkNote(idx, f.ID); note != "" {
		detail = fmt.Sprintf(`bug %s (%s) has no regression test that runs: it is %s — turn that test on, or add a comment %s to one that runs`, f.ID, f.Title, note, f.ID)
	}
	return []Finding{{Rule: RuleCriterionWithoutTest, Entity: f.ID, Detail: detail}}
}

// specFindings cross-checks the numbered criteria of f with its marks; idx is
// the index as f is charged for it, where an epic's children are proven.
func specFindings(repoDir string, f store.Feature, all []store.Feature, marks []TestMark, idx TestIndex, cite string) []Finding {
	spec, err := os.ReadFile(filepath.Join(repoDir, "content", "features", f.ID, "spec.md"))
	if err != nil {
		return nil
	}
	nums, text, dispensed := specCriterionTexts(spec)
	dispensed = dispensedOf(repoDir, f.ID, dispensed)
	if len(nums) == 0 {
		return nil // no numbered criteria = no contract to cross-check (as F-0272)
	}
	var out []Finding
	covered := map[int]bool{}
	for _, m := range marks {
		for _, n := range m.Nums {
			if _, ok := text[n]; ok {
				covered[n] = covered[n] || !m.Skipped
				continue
			}
			out = append(out, Finding{Rule: RuleOrphanCriterionTest, Entity: f.ID, File: m.File, Line: m.Line,
				Detail: fmt.Sprintf(`%s:%d marks "%s crit. %d" but the spec of %s has no %s %d — fix or remove the mark`, m.File, m.Line, f.ID, n, f.ID, cite, n)})
		}
	}
	var kids []store.Feature
	if IsEpic(f.ID, all) {
		kids = childrenOf(f.ID, all)
	}
	if len(kids) > 0 {
		out = append(out, epicMarkFindings(repoDir, f.ID, all, idx, cite)...)
	}
	for _, n := range nums {
		if covered[n] || dispensed[n] {
			continue
		}
		why := ""
		if len(kids) > 0 {
			ok, reason := provenByChildren(repoDir, f.ID, spec, n, kids, idx)
			if ok {
				continue
			}
			if reason != "" {
				why = "; " + reason
			} else {
				why = EpicCiteHint(f.ID, all)
			}
		}
		head := fmt.Sprintf(`%s %d of %s has no test marked "%s crit. %d"`, cite, n, f.ID, f.ID, n)
		if note := SkippedMarkNote(idx, f.ID, n); note != "" {
			head = fmt.Sprintf(`%s %d of %s has no test that runs: it is %s`, cite, n, f.ID, note)
		}
		out = append(out, Finding{Rule: RuleCriterionWithoutTest, Entity: f.ID,
			Detail: fmt.Sprintf(`%s (%s) — comment the test that proves it, or, if it is not tested, end the criterion in the spec with "(manual verification)" / "(%s)", or put that mark on the result's Acceptance line that cites only that criterion%s`, head, text[n], manualVerificationPT, why)})
	}
	return out
}

// CriterionCoverage reads the numbered criteria of feature id's spec against
// the marks in idx (F-0516): every criterion, in order, the ones a test marks
// and the ones the spec closes as verified by hand. Unlike the rule it charges
// every entity, whenever it started.
func CriterionCoverage(repoDir, id string, idx TestIndex) (criteria, tested, manual []int) {
	criteria, _, dispensed := specCriterionTexts(specOf(repoDir, id))
	dispensed = dispensedOf(repoDir, id, dispensed)
	marked := map[int]bool{}
	for _, m := range idx.Marks {
		if m.ID == id && !m.Skipped {
			for _, n := range m.Nums {
				marked[n] = true
			}
		}
	}
	for _, n := range criteria {
		if marked[n] {
			tested = append(tested, n)
		}
		if dispensed[n] {
			manual = append(manual, n)
		}
	}
	return criteria, tested, manual
}

// EpicCriterion is one numbered criterion of an epic against its proof
// (F-0598): the ids it cites, the epic's own marks on it, whether it is
// dispensed, and the verdict the lint and the complete give it, with the
// reason when it is open.
type EpicCriterion struct {
	N         int
	Text      string
	Cited     []string
	EpicMarks []TestMark
	Manual    bool
	Covered   bool
	Why       string
}

// EpicCoverage reads every numbered criterion of the epic's spec, in order,
// on the rule criterion-without-test applies (F-0598). Like CriterionCoverage
// it reads any epic, whenever it started.
func EpicCoverage(repoDir string, epic store.Feature, all []store.Feature, idx TestIndex) []EpicCriterion {
	spec := specOf(repoDir, epic.ID)
	nums, text, dispensed := specCriterionTexts(spec)
	dispensed = dispensedOf(repoDir, epic.ID, dispensed)
	kids := childrenOf(epic.ID, all)
	out := make([]EpicCriterion, 0, len(nums))
	for _, n := range nums {
		c := EpicCriterion{N: n, Text: text[n], Cited: citedIDs(spec, n), Manual: dispensed[n]}
		for _, m := range idx.Marks {
			if m.ID == epic.ID && !m.Skipped && slices.Contains(m.Nums, n) {
				c.EpicMarks = append(c.EpicMarks, m)
			}
		}
		c.Covered = c.Manual || len(c.EpicMarks) > 0
		if !c.Covered && len(kids) > 0 {
			c.Covered, c.Why = provenByChildren(repoDir, epic.ID, spec, n, kids, idx)
		}
		if !c.Covered {
			c.Why = openWhy(idx, epic.ID, n, c.Why)
		}
		out = append(out, c)
	}
	return out
}

// openWhy is why criterion n of epic stays open: what the cited children lack
// (childWhy), and the epic's own mark that proves nothing.
func openWhy(idx TestIndex, epic string, n int, childWhy string) string {
	note := SkippedMarkNote(idx, epic, n)
	switch {
	case note == "":
		return cmp.Or(childWhy, fmt.Sprintf("no test marked \"%s crit. %d\" and no child cited", epic, n))
	case childWhy == "":
		return fmt.Sprintf("no test that runs and no child cited: \"%s crit. %d\" is %s", epic, n, note)
	}
	return childWhy + "; " + fmt.Sprintf("\"%s crit. %d\" is %s", epic, n, note)
}

// CheckCriterionTests returns the findings of ONE entity that block `complete`
// (F-0473 criterion 6): criterion-without-test and orphan-criterion-test. The
// config finding never blocks (criterion 8). `all` is where an epic finds its
// children (F-0534); a feature that is no epic never reads it.
func CheckCriterionTests(repoDir string, f store.Feature, all []store.Feature, events []domain.Event, idx TestIndex) []Finding {
	var out []Finding
	for _, fi := range criterionFindings(repoDir, []store.Feature{f}, all, events, idx) {
		if !Advisory(fi.Rule) {
			out = append(out, fi)
		}
	}
	return out
}

// IsEpic reports whether id is an epic: an E- id, or the Parent of a feature
// in all (F-0534).
func IsEpic(id string, all []store.Feature) bool {
	return domain.IsEpicID(id) || len(childrenOf(id, all)) > 0
}

// EpicCiteHint is the sentence that points an epic's untested criterion at the
// children whose tests can prove it by citation (F-0693): the implemented or
// done ones, as id-form links. "" when no child is finished yet.
func EpicCiteHint(id string, all []store.Feature) string {
	var ready []string
	for _, k := range childrenOf(id, all) {
		if k.State == domain.StateImplemented || k.State == domain.StateDone {
			ready = append(ready, "[["+k.ID+"]]")
		}
	}
	if len(ready) == 0 {
		return ""
	}
	return "; or cite the child that proves it in the criterion: " + strings.Join(ready, ", ")
}

func childrenOf(id string, all []store.Feature) []store.Feature {
	var kids []store.Feature
	for _, c := range all {
		if c.Parent == id {
			kids = append(kids, c)
		}
	}
	return kids
}

// provenByChildren reports whether criterion n of epic id (whose spec is spec)
// is covered by the children it cites with id-form wiki-links (F-0534): it
// cites at least one, every id it cites is a child, every cited child is
// implemented or done and every criterion of each is marked or dispensed. When
// not, why says which condition failed ("" when it cites nothing).
func provenByChildren(repoDir, id string, spec []byte, n int, kids []store.Feature, idx TestIndex) (ok bool, why string) {
	byID := map[string]store.Feature{}
	for _, k := range kids {
		byID[k.ID] = k
	}
	cited := citedIDs(spec, n)
	if len(cited) == 0 {
		return false, ""
	}
	for _, cid := range cited {
		k, isChild := byID[cid]
		switch {
		case !isChild:
			return false, fmt.Sprintf("it cites %s, which is not a child of %s", cid, id)
		case k.State != domain.StateImplemented && k.State != domain.StateDone:
			return false, fmt.Sprintf("the child %s it cites is %s, not implemented yet", cid, k.State)
		}
		if ok, note := childProven(repoDir, k, idx); !ok && note != "" {
			return false, fmt.Sprintf("the child %s it cites still has a criterion with no test that runs: it is %s", cid, note)
		} else if !ok {
			return false, fmt.Sprintf("the child %s it cites still has a criterion with no test mark", cid)
		}
	}
	return true, ""
}

// childProven reports whether every criterion of the child is marked or
// dispensed; a bug is proven by any mark of its id. A mark in an always
// skipped test proves nothing: note says where, when that is what is missing.
func childProven(repoDir string, f store.Feature, idx TestIndex) (ok bool, note string) {
	if strings.HasPrefix(f.ID, "B-") {
		ok = slices.ContainsFunc(idx.Marks, func(m TestMark) bool { return m.ID == f.ID && !m.Skipped })
		return ok, SkippedMarkNote(idx, f.ID)
	}
	criteria, tested, manual := CriterionCoverage(repoDir, f.ID, idx)
	open := unproven(criteria, tested, manual)
	if len(open) == 0 {
		return true, ""
	}
	return false, SkippedMarkNote(idx, f.ID, open...)
}

// unproven are the criteria neither tested nor verified by hand.
func unproven(criteria, tested, manual []int) []int {
	return slices.DeleteFunc(slices.Clone(criteria), func(n int) bool { return slices.Contains(tested, n) || slices.Contains(manual, n) })
}

// citedIDs returns the ids a criterion cites with id-form wiki-links anywhere
// in its body: the numbered line, its sub-items and its closing paragraph
// (B-0112).
func citedIDs(spec []byte, n int) []string {
	_, bodies := criterionBodies(spec)
	cited, _ := mdlink.WikiLinks(strings.Join(bodies[n], "\n"), func(t string) (string, bool) { return mdlink.CanonicalID(t), true })
	return cited
}

// EpicCriteriaWithoutChild returns the numbered criteria of an epic's spec that
// cite no feature, task or bug and are not dispensed with "(manual
// verification)": the ones its complete will ask a test mark for (F-0534).
func EpicCriteriaWithoutChild(spec []byte) []int {
	nums, _, dispensed := specCriterionTexts(spec)
	var out []int
	for _, n := range nums {
		if !dispensed[n] && !citesWork(citedIDs(spec, n)) {
			out = append(out, n)
		}
	}
	return out
}

// citesWork reports whether ids holds a feature, task or bug (not a note or an epic).
func citesWork(ids []string) bool {
	for _, id := range ids {
		if domain.IsFeatureID(id) && !domain.IsEpicID(id) {
			return true
		}
	}
	return false
}

// EpicMarkIssue is one epic mark sitting in the test of a child the marked
// criterion does not cite (F-0597): the data behind the finding, for the
// epic coverage report (F-0598).
type EpicMarkIssue struct {
	Epic      string
	Criterion int
	Mark      TestMark
	Cited     []string         // children of the epic the criterion cites
	Marked    []string         // children marked beside the mark (its line, else its file)
	CitedBy   map[string][]int // for each Marked child, the criteria of the epic citing it
}

// EpicMarkIssues returns the marks of epic that sit in the test of a child the
// marked criterion does not cite (F-0597). A mark takes the children marked on
// its own line, else those marked anywhere in its file; it is quiet when the
// criterion cites no child, when no child is taken, or when the criterion cites
// one of the taken (a test proving two children carries both marks).
func EpicMarkIssues(repoDir, epic string, all []store.Feature, idx TestIndex) []EpicMarkIssue {
	isKid := map[string]bool{}
	for _, k := range childrenOf(epic, all) {
		isKid[k.ID] = true
	}
	spec := specOf(repoDir, epic)
	nums, _, _ := specCriterionTexts(spec)
	citing := map[string][]int{} // child -> criteria of the epic citing it
	cited := map[int][]string{}  // criterion -> children it cites
	for _, n := range nums {
		for _, id := range citedIDs(spec, n) {
			if isKid[id] {
				cited[n] = append(cited[n], id)
				citing[id] = append(citing[id], n)
			}
		}
	}
	var out []EpicMarkIssue
	for _, m := range idx.Marks {
		if m.ID != epic {
			continue
		}
		taken := marked(idx, m, isKid, true)
		if len(taken) == 0 {
			taken = marked(idx, m, isKid, false)
		}
		for _, k := range m.Nums {
			if len(cited[k]) == 0 {
				continue
			}
			if len(taken) == 0 || slices.ContainsFunc(taken, func(id string) bool { return slices.Contains(cited[k], id) }) {
				continue
			}
			by := map[string][]int{}
			for _, id := range taken {
				by[id] = citing[id]
			}
			out = append(out, EpicMarkIssue{Epic: epic, Criterion: k, Mark: m, Cited: cited[k], Marked: taken, CitedBy: by})
		}
	}
	return out
}

// marked returns the children (isKid) with a mark on m's line, or in m's file
// when sameLine is false, in order of first appearance.
func marked(idx TestIndex, m TestMark, isKid map[string]bool, sameLine bool) []string {
	var ids []string
	for _, o := range idx.Marks {
		if isKid[o.ID] && o.File == m.File && (!sameLine || o.Line == m.Line) && !slices.Contains(ids, o.ID) {
			ids = append(ids, o.ID)
		}
	}
	return ids
}

func epicMarkFindings(repoDir, epic string, all []store.Feature, idx TestIndex, cite string) []Finding {
	var out []Finding
	for _, i := range EpicMarkIssues(repoDir, epic, all, idx) {
		var beside []string
		for _, id := range i.Marked {
			if js := i.CitedBy[id]; len(js) == 0 {
				beside = append(beside, fmt.Sprintf("no %s of %s cites %s: remove the mark", cite, epic, id))
			} else {
				beside = append(beside, fmt.Sprintf("%s %s cites %s: point the mark there, or remove it", cite, joinInts(js), id))
			}
		}
		out = append(out, Finding{Rule: RuleEpicMarkOtherChild, Entity: epic, File: i.Mark.File, Line: i.Mark.Line,
			Detail: fmt.Sprintf(`marks "%s crit. %d", but %s %d of %s cites %s and the marks beside it are of %s — %s`,
				epic, i.Criterion, cite, i.Criterion, epic, strings.Join(i.Cited, ", "), strings.Join(i.Marked, ", "), strings.Join(beside, "; "))})
	}
	return out
}

func joinInts(ns []int) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ", ")
}

// MarkedCriteria returns the numbered criteria of f, in order, that a test mark
// proves, where the mark rule applies to f: nil for a card started before the
// rule, when no test file was found, and for an epic, which its children prove
// (F-0795).
func MarkedCriteria(repoDir string, f store.Feature, all []store.Feature, events []domain.Event, idx TestIndex) []int {
	if !underCriterionRule(f, events) || idx.Files == 0 || IsEpic(f.ID, all) {
		return nil
	}
	_, tested, _ := CriterionCoverage(repoDir, f.ID, idx.ChargedTo(f.ID, events))
	return tested
}
