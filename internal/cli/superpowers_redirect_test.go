package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSuperpowersRedirect(t *testing.T) {
	proj := t.TempDir()
	existing := filepath.Join(proj, "docs", "superpowers", "plans", "old.md")
	if err := os.MkdirAll(filepath.Dir(existing), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	sp := func(rel string) string { return filepath.Join(proj, filepath.FromSlash(rel)) }
	locked := filepath.Join(proj, "docs", "superpowers", "specs", "locked")
	lockedOK := false
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.MkdirAll(locked, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
		lockedOK = true
	}
	cases := []struct {
		name  string
		paths []string
		want  []string // substrings of the reason; nil means allow
	}{
		// F-0540 crit. 2
		{"new spec", []string{sp("docs/superpowers/specs/2026-12-01-x-design.md")}, []string{"specs/2026-12-01-x-design.md", "cerne feature new", "cerne idea new", "--origin agent", "literal", "never invent"}},
		// F-0540 crit. 2
		{"new plan", []string{sp("docs/superpowers/plans/p.md")}, []string{"plans/p.md", "plan.md", "cerne push", "cerne feature new", "--origin agent", "literal"}},
		// F-0540 crit. 2
		{"plan in subfolder", []string{sp("docs/superpowers/plans/a/b.md")}, []string{"cerne push"}},
		// F-0540 crit. 2
		{"patch with one new spec", []string{sp("main.go"), sp("docs/superpowers/specs/n.md")}, []string{"cerne feature new"}},
		// F-0540 crit. 3
		{"existing file", []string{existing}, nil},
		// F-0540 crit. 3
		{"other superpowers folder", []string{sp("docs/superpowers/reports/x.md")}, nil},
		// F-0540 crit. 3
		{"outside the project", []string{filepath.Join(t.TempDir(), "docs", "superpowers", "specs", "x.md")}, nil},
		// F-0540 crit. 2: case-insensitive disks
		{"mixed-case spec", []string{sp("Docs/Superpowers/Specs/x.md")}, []string{"cerne feature new"}},
	}
	if lockedOK { // any stat error but "not exist" fails open (N-0021)
		cases = append(cases, struct {
			name  string
			paths []string
			want  []string
		}{"unreadable parent", []string{filepath.Join(locked, "x.md")}, nil})
	}
	for _, c := range cases {
		got := superpowersRedirect(proj, c.paths)
		if c.want == nil {
			if got != "" {
				t.Errorf("%s: want allow, got %q", c.name, got)
			}
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: reason %q lacks %q", c.name, got, w)
			}
		}
	}
}
