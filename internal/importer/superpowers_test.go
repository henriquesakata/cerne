package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// spTree writes files (rel slash path -> body) under a fresh temp root.
func spTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func spByTitle(t *testing.T, cands []Candidate, title string) Candidate {
	t.Helper()
	for _, c := range cands {
		if c.Title == title {
			return c
		}
	}
	t.Fatalf("no candidate titled %q in %+v", title, cands)
	return Candidate{}
}

const sp = "docs/superpowers/"

func TestScanSuperpowersPairsByTopic(t *testing.T) {
	// F-0541 crit. 1
	root := spTree(t, map[string]string{
		sp + "specs/2026-01-02-export-design.md":       "# Export design\n",
		sp + "plans/2026-01-03-export.md":              "# Export plan\n- [ ] a\n",
		sp + "specs/2026-01-04-solo-design.md":         "# Solo\n",
		sp + "plans/2026-01-05-orphan-plan.md":         "# Orphan\n- [ ] a\n",
		sp + "plans/2026-01-06-impl-implementation.md": "# Impl\n",
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 4 {
		t.Fatalf("want 4 features (one per topic), got %d: %+v", len(cands), cands)
	}
	pair := spByTitle(t, cands, "Export design")
	if pair.Kind != "feature" || pair.Files["spec.md"] == "" || pair.Files["plan.md"] == "" {
		t.Fatalf("pair must carry spec.md and plan.md: %+v", pair)
	}
	if pair.Source != sp+"export" {
		t.Fatalf("source = %q", pair.Source)
	}
	solo := spByTitle(t, cands, "Solo")
	if _, ok := solo.Files["plan.md"]; ok || solo.State != "candidate" {
		t.Fatalf("spec-only: %+v", solo)
	}
	orphan := spByTitle(t, cands, "Orphan")
	if _, ok := orphan.Files["spec.md"]; ok || orphan.Source != sp+"orphan" {
		t.Fatalf("plan-only: %+v", orphan)
	}
	if spByTitle(t, cands, "Impl").Files["plan.md"] == "" {
		t.Fatal("-implementation suffix must be stripped to the topic")
	}
}

func TestScanSuperpowersNewestPerTopic(t *testing.T) {
	// F-0541 crit. 2
	root := spTree(t, map[string]string{
		sp + "plans/2026-01-01-cache.md":        "# Old cache\n",
		sp + "plans/2026-03-01-cache.md":        "# New cache\n",
		sp + "specs/2026-02-01-cache-design.md": "# Cache spec\n",
		sp + "specs/cache-design.md":            "# Undated\n",
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 {
		t.Fatalf("want 1 feature, got %+v", cands)
	}
	c := cands[0]
	if filepath.Base(c.Files["plan.md"]) != "2026-03-01-cache.md" || filepath.Base(c.Files["spec.md"]) != "2026-02-01-cache-design.md" {
		t.Fatalf("newest by date expected: %+v", c.Files)
	}
	_, left, err := ScanWithLeftOut(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{sp + "plans/2026-01-01-cache.md", sp + "specs/cache-design.md"}
	if len(left.Older) != 2 || left.Older[0] != want[0] || left.Older[1] != want[1] {
		t.Fatalf("older = %v, want %v", left.Older, want)
	}
}

func TestScanSuperpowersTitle(t *testing.T) {
	// F-0541 crit. 4
	root := spTree(t, map[string]string{
		sp + "specs/2026-01-01-alpha-design.md":    "# From spec\n",
		sp + "plans/2026-01-01-alpha.md":           "# From plan\n",
		sp + "plans/2026-01-01-beta.md":            "# Plan title\n",
		sp + "plans/2026-01-01-gamma-the-thing.md": "no heading\n",
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	spByTitle(t, cands, "From spec")
	spByTitle(t, cands, "Plan title")
	spByTitle(t, cands, "Gamma the thing")
}

func TestScanSuperpowersStateFromCheckboxes(t *testing.T) {
	// F-0541 crit. 3
	root := spTree(t, map[string]string{
		sp + "specs/2026-01-01-only-design.md": "# Only spec\n",
		sp + "plans/2026-01-01-all.md":         "# All\n- [x] a\n- [X] b\n",
		sp + "plans/2026-01-01-some.md":        "# Some\n- [x] a\n- [ ] b\n",
		sp + "plans/2026-01-01-none.md":        "# None\n- [ ] a\n- [ ] b\n",
		sp + "plans/2026-01-01-nobox.md":       "# No box\nprose\n",
		sp + "plans/2026-01-01-fenced.md":      "# Fenced\n```md\n- [x] example\n```\n- [ ] real\n",
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"Only spec": "candidate", "All": "implemented", "Some": "in_development",
		"None": "approved", "No box": "approved", "Fenced": "approved",
	}
	for title, state := range want {
		if got := spByTitle(t, cands, title).State; got != state {
			t.Errorf("%s: state = %q, want %q", title, got, state)
		}
	}
}

func TestSuperpowersLeftOutCountsOtherFiles(t *testing.T) {
	// F-0541 crit. 6
	root := spTree(t, map[string]string{
		sp + "specs/2026-01-01-a-design.md": "# A\n",
		sp + "runbooks/r.md":                "# R\n",
		sp + "reports/one.md":               "x\n",
		sp + "reports/sub/two.md":           "x\n",
		sp + "README.md":                    "x\n",
	})
	_, left, err := ScanWithLeftOut(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if left.Other != 3 {
		t.Fatalf("Other = %d, want 3", left.Other)
	}
}

func TestSuperpowersLeftOutUpperCaseExtension(t *testing.T) {
	root := spTree(t, map[string]string{sp + "specs/2026-01-01-A-design.MD": "# A\n"})
	_, left, err := ScanWithLeftOut(root, nil)
	if err != nil || left.Other != 0 {
		t.Fatalf("a .MD spec is markdown, not an other file: %+v %v", left, err)
	}
}

func TestScanSuperpowersRunbooks(t *testing.T) {
	// F-0541 crit. 5
	root := spTree(t, map[string]string{
		sp + "runbooks/deploy.md": "# Deploy steps\n",
		sp + "runbooks/notes.txt": "ignored\n",
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 || cands[0].Kind != "runbook" || cands[0].Title != "Deploy steps" ||
		cands[0].State != "active" || cands[0].Source != sp+"runbooks/deploy.md" {
		t.Fatalf("want one runbook, got %+v", cands)
	}
}

func spTreeAdd(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanSuperpowersSourceIsStablePerTopic(t *testing.T) {
	// F-0541 crit. 7
	root := spTree(t, map[string]string{sp + "plans/2026-01-03-export.md": "# Export\n- [ ] a\n"})
	before, err := Scan(root, nil)
	if err != nil || len(before) != 1 {
		t.Fatalf("scan: %v %+v", err, before)
	}
	imported := map[string]bool{before[0].Source: true}
	spTreeAdd(t, root, sp+"specs/2026-01-02-export-design.md", "# Export, a new title\n")
	after, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	kept, skipped := Unimported(after, imported)
	if len(kept) != 0 || skipped != 1 {
		t.Fatalf("spec arriving later must not re-import the topic: kept=%+v skipped=%d", kept, skipped)
	}
	// A backend imported by an older build recorded the plan path.
	old := map[string]bool{sp + "plans/2026-01-03-export.md": true}
	if kept, _ := Unimported(after, old); len(kept) != 0 {
		t.Fatalf("an already imported source file must skip the topic: %+v", kept)
	}
}

func TestScanSuperpowersSkipsSymlinks(t *testing.T) {
	root := spTree(t, map[string]string{
		sp + "plans/2026-01-01-real.md": "# Real\n",
		"outside.md":                    "# Outside\n",
	})
	if err := os.Symlink(filepath.Join(root, "outside.md"), filepath.Join(root, sp+"plans/2026-01-02-link.md")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 || cands[0].Title != "Real" {
		t.Fatalf("only the regular file is read: %+v", cands)
	}
}

func TestScanSuperpowersCaseInsensitive(t *testing.T) {
	root := spTree(t, map[string]string{
		sp + "specs/Foo-Design.MD": "no heading\n",
		sp + "plans/foo-plan.md":   "no heading\n- [x] a\n",
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 || cands[0].Title != "Foo" || cands[0].Files["plan.md"] == "" || cands[0].Files["spec.md"] == "" {
		t.Fatalf("Foo-Design.MD and foo-plan.md are one topic titled Foo: %+v", cands)
	}
}

func TestScanSuperpowersStripsOneSuffix(t *testing.T) {
	root := spTree(t, map[string]string{
		sp + "plans/2026-01-01-foo-plan-design.md": "no heading\n",
		sp + "specs/bar-design-design.md":          "no heading\n",
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	spByTitle(t, cands, "Foo plan")
	spByTitle(t, cands, "Bar design")
}

func TestScanSuperpowersPairsPlanByCitation(t *testing.T) {
	// F-0541 crit. 1
	root := spTree(t, map[string]string{
		sp + "specs/2026-01-01-x-design.md": "# X spec\n",
		sp + "plans/2026-01-02-x-limit.md":  "# Limit plan\n\n**Spec:** `docs/superpowers/specs/2026-01-01-x-design.md`\n- [ ] a\n",
		sp + "plans/2026-01-03-y.md":        "# Y plan\n\nsee docs/superpowers/specs/2026-01-04-z-design.md for context\n",
		sp + "specs/2026-01-04-z-design.md": "# Z spec\n",
		sp + "plans/2026-01-05-w.md":        "# W plan\n\n**Spec:** docs/superpowers/specs/missing-design.md\n",
		sp + "specs/2026-01-05-w-design.md": "# W spec\n",
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 3 {
		t.Fatalf("want 3 features (x, z with y's plan, w by name), got %+v", cands)
	}
	if c := spByTitle(t, cands, "X spec"); filepath.Base(c.Files["plan.md"]) != "2026-01-02-x-limit.md" {
		t.Fatalf("plan with another name must pair by citation: %+v", c.Files)
	}
	if c := spByTitle(t, cands, "Z spec"); filepath.Base(c.Files["plan.md"]) != "2026-01-03-y.md" {
		t.Fatalf("a specs path in the first lines pairs the plan: %+v", c.Files)
	}
	if c := spByTitle(t, cands, "W spec"); filepath.Base(c.Files["plan.md"]) != "2026-01-05-w.md" {
		t.Fatalf("a citation to a missing spec falls back to the name: %+v", c.Files)
	}
}

func TestScanSuperpowersNameBeatsLooseMention(t *testing.T) {
	// F-0541 crit. 1
	root := spTree(t, map[string]string{
		sp + "specs/2026-01-01-web-i18n-design.md":        "# I18n\n",
		sp + "specs/2026-01-02-web-admin-shell-design.md": "# Shell\n",
		sp + "plans/2026-01-03-web-i18n.md":               "# I18n plan\n\nCompare with docs/superpowers/specs/2026-01-02-web-admin-shell-design.md.\n- [ ] a\n",
		sp + "plans/2026-01-04-web-shell.md":              "# Shell plan\n\n**Spec:** docs/superpowers/specs/2026-01-02-web-admin-shell-design.md\n",
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Base(spByTitle(t, cands, "I18n").Files["plan.md"]); got != "2026-01-03-web-i18n.md" {
		t.Fatalf("an exact name match must beat a loose mention, i18n plan = %q", got)
	}
	if got := filepath.Base(spByTitle(t, cands, "Shell").Files["plan.md"]); got != "2026-01-04-web-shell.md" {
		t.Fatalf("a Spec: header still pairs: %q", got)
	}
}

func TestScanSuperpowersPairsPlanByReferenceLink(t *testing.T) {
	// B-0098
	// A plan may cite its spec with a markdown reference link whose
	// definition sits at the end, past the first lines, under ../specs/.
	filler := strings.Repeat("- [ ] step\n", 40)
	root := spTree(t, map[string]string{
		sp + "specs/2026-01-01-lab-design.md":   "# Lab spec\n",
		sp + "plans/2026-01-02-lab-wiring.md":   "# Wiring\n\n**Spec:** [Lab design](../specs/2026-01-01-lab-design.md)\n" + filler,
		sp + "plans/2026-01-03-lab-boundary.md": "# Boundary\n\n**Spec:** [Supervised lab design][spec], row B03\n" + filler + "\n[spec]: ../specs/2026-01-01-lab-design.md\n",
		sp + "plans/2026-01-04-lab-short.md":    "# Short\n\n**Spec:** [Lab  Design]\n" + filler + "\n[lab design]: <../specs/2026-01-01-lab-design.md> \"Lab\"\n",
		sp + "plans/2026-01-05-lab-orphan.md":   "# Orphan\n\n**Spec:** [Lab design][nope]\n" + filler,
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 2 {
		var titles []string
		for _, c := range cands {
			titles = append(titles, c.Title)
		}
		t.Fatalf("want the lab feature and the orphan plan, got %q", titles)
	}
	var got []string
	for _, p := range spByTitle(t, cands, "Lab spec").Parts["plan.md"] {
		got = append(got, p.Label)
	}
	if strings.Join(got, ",") != "2026-01-02-lab-wiring.md,2026-01-03-lab-boundary.md,2026-01-04-lab-short.md" {
		t.Fatalf("direct, full-reference and shortcut-reference plans pair with the spec: %v", got)
	}
	if c := spByTitle(t, cands, "Orphan"); filepath.Base(c.Files["plan.md"]) != "2026-01-05-lab-orphan.md" {
		t.Fatalf("a label with no definition keeps the plan on its own: %+v", c.Files)
	}
}

func TestScanSuperpowersFencedTickDoesNotCount(t *testing.T) {
	// F-0541 crit. 3
	// The only ticked box of a real plan sits in a ```md example block.
	plan := "# Topology\n\n- [ ] **Step 1: a**\n\nModify the doc:\n\n```md\n- [x] example status line\n```\n\n- [ ] **Step 2: b**\n"
	root := spTree(t, map[string]string{sp + "plans/2026-01-01-topology.md": plan})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cands[0].State != "approved" {
		t.Fatalf("a tick inside a fenced example is not progress: %q", cands[0].State)
	}
}

func TestScanSuperpowersJoinsPhasePlans(t *testing.T) {
	// F-0541 crit. 2
	root := spTree(t, map[string]string{
		sp + "specs/2026-01-01-big-design.md":  "# Big\n",
		sp + "plans/2026-02-01-big-phase-2.md": "# Phase two\n**Spec:** docs/superpowers/specs/2026-01-01-big-design.md\n- [ ] b\n",
		sp + "plans/2026-01-05-big-phase-1.md": "# Phase one\n**Spec:** docs/superpowers/specs/2026-01-01-big-design.md\n- [x] a\n",
		sp + "plans/2026-01-04-big-phase-1.md": "# Phase one, older\n**Spec:** docs/superpowers/specs/2026-01-01-big-design.md\n",
		sp + "plans/2026-01-02-big.md":         "# Base\n- [x] z\n",
		sp + "plans/2026-01-03-big.md":         "# Base newer\n- [x] z\n",
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 {
		t.Fatalf("want one feature, got %+v", cands)
	}
	c := cands[0]
	body := string(joinParts(c.Parts["plan.md"], func(p DocPart) []byte { return p.Body }))
	if strings.Contains(body, "\n## ") || strings.HasPrefix(body, "---") {
		t.Fatalf("parts are labelled with a bold line, not a heading, and do not open with a rule:\n%s", body)
	}
	if n := strings.Count(body, "\n---\n\n**"); n != 2 {
		t.Fatalf("each later part is preceded by --- and a bold label, got %d:\n%s", n, body)
	}
	i1, i2, i3 := strings.Index(body, "**2026-01-03-big.md**"), strings.Index(body, "**2026-01-05-big-phase-1.md**"), strings.Index(body, "**2026-02-01-big-phase-2.md**")
	if i1 < 0 || i2 < i1 || i3 < i2 {
		t.Fatalf("plans joined in date order under their file names:\n%s", body)
	}
	if strings.Contains(body, "older") || strings.Contains(body, "Base\n") {
		t.Fatalf("same-name older versions must not be joined:\n%s", body)
	}
	if c.State != "in_development" {
		t.Fatalf("state from the joined plan: %q", c.State)
	}
	if len(c.Alt) != 4 || c.Alt[0] != sp+"specs/2026-01-01-big-design.md" {
		t.Fatalf("Alt covers the spec and every joined plan: %v", c.Alt)
	}
	_, left, err := ScanWithLeftOut(root, nil)
	if err != nil || len(left.Older) != 2 {
		t.Fatalf("older versions listed: %v %v", left.Older, err)
	}
}

func TestScanSuperpowersSpecStatusWinsState(t *testing.T) {
	// F-0541 crit. 3
	root := spTree(t, map[string]string{
		sp + "specs/2026-01-01-shipped-design.md": "# Shipped\n\n**Status:** implemented\n",
		sp + "plans/2026-01-02-shipped.md":        "# Shipped plan\n- [ ] a\n",
		sp + "specs/2026-01-01-gone-design.md":    "# Gone\n\nStatus: superseded by another\n",
		sp + "plans/2026-01-02-gone.md":           "# Gone plan\n- [x] a\n",
		sp + "specs/2026-01-01-plain-design.md":   "# Plain\n\nThe status: implemented is only prose? no, this is a sentence about work.\n",
		sp + "plans/2026-01-02-plain.md":          "# Plain plan\n- [ ] a\n",
		sp + "specs/2026-01-01-lone-design.md":    "# Lone\n\n**Status:** done\n",
	})
	cands, err := Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	for title, want := range map[string]string{"Shipped": "implemented", "Gone": "superseded", "Plain": "approved", "Lone": "implemented"} {
		if got := spByTitle(t, cands, title).State; got != want {
			t.Errorf("%s: state %q, want %q", title, got, want)
		}
	}
}

func TestPlanStateFencesAndNumberedBoxes(t *testing.T) {
	for name, tc := range map[string]struct{ plan, want string }{
		"tilde fence not closed by backticks": {"~~~\n```\n- [x] inside\n~~~\n- [ ] real\n", "approved"},
		"numbered boxes":                      {"1. [x] a\n2. [ ] b\n", "in_development"},
		"numbered all checked":                {"1. [x] a\n2) [X] b\n", "implemented"},
	} {
		if got := planState([]byte(tc.plan)); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
