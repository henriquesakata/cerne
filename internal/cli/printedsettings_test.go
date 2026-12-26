package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

var (
	// A key has a dot or an underscore, so "cerne settings set that applies it" is prose.
	printedSetting = regexp.MustCompile(`^(?:set|unset) ([a-z]+[._][a-z._]*[a-z])`)
	printedScope   = regexp.MustCompile(`--scope[ =]([a-z]*)`) // empty: a placeholder such as ${scope}
)

// printedSettingProblems checks every `cerne settings set|unset <key>` in text
// and returns how many it read and the ones that fail as written.
func printedSettingProblems(text string, scopes map[string][]string) (n int, problems []string) {
	for _, part := range strings.Split(text, "cerne settings ")[1:] {
		if i := strings.IndexAny(part, "`)\n"); i >= 0 {
			part = part[:i]
		}
		m := printedSetting.FindStringSubmatch(part)
		if m == nil {
			continue
		}
		n++
		scope := printedScope.FindStringSubmatch(part)
		switch {
		case scopes[m[1]] == nil:
			problems = append(problems, "unknown key: "+part)
		case scope == nil:
			problems = append(problems, "no --scope: "+part)
		case scope[1] != "" && !slices.Contains(scopes[m[1]], scope[1]):
			problems = append(problems, "the key does not take this scope: "+part)
		}
	}
	return n, problems
}

// B-0164: a settings command cerne shows runs as written: set and unset
// require --scope, and the key must accept the one given.
func TestEveryPrintedSettingsCommandCarriesAScope(t *testing.T) {
	scopes := map[string][]string{}
	for _, s := range project.ResolveSettings(t.TempDir()).Settings {
		scopes[s.ID] = s.Scopes
	}

	sample := "`cerne settings set dream.enabled true` (cerne settings unset pin_branch) `cerne settings set pin_branch x --scope host` " +
		"`cerne settings set no.such true --scope project` `cerne settings unset pin_branch --scope project` `cerne settings set` and the cerne settings set that applies it"
	if n, got := printedSettingProblems(sample, scopes); n != 5 || len(got) != 4 {
		t.Fatalf("read %d commands with problems %q, want 5 and 4", n, got)
	}

	total := 0
	for _, root := range []string{"cmd", "internal", "skills", "docs", "ui/src", "README.md", "INSTALL.md"} {
		err := filepath.WalkDir(filepath.Join("..", "..", root), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				// the bases of docs/benchmark are old documents kept as they were (F-0745)
				frozen, _ := filepath.Match("../../docs/benchmark/tasks/*/base", filepath.ToSlash(p))
				if d.Name() == "testdata" || frozen {
					return filepath.SkipDir
				}
				return nil
			}
			if ext := filepath.Ext(p); !slices.Contains([]string{".go", ".md", ".ts", ".tsx"}, ext) ||
				strings.HasSuffix(p, "_test.go") || strings.HasSuffix(p, ".test"+ext) {
				return nil
			}
			src, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			n, problems := printedSettingProblems(string(src), scopes)
			total += n
			for _, problem := range problems {
				t.Errorf("%s: %s", filepath.ToSlash(p), problem)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if total < 20 {
		t.Errorf("the scan read %d settings commands, want at least 20: is it looking in the right places?", total)
	}
}
