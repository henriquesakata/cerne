package importer

import (
	"os"
	"path/filepath"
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
