package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// B-0102: in English one correction is an "erratum", several are "errata" —
// never "an errata", "errata(s)" or "erratas". The guard reads every string
// literal of the non-test Go files under internal/ and cmd/ (CLI output, help,
// server errors, English LLM prompts) and every Markdown file there (the
// cerne-authoring skill, the guide FAQ). "errata" stays right as a noun
// adjunct ("an errata entry") and in pt-BR, where it is the singular.
var (
	erratumArticleRe = regexp.MustCompile(`(?i)\b(an|a new|a concise|a correcting|an additive) \**errata\**(?: ([\w-]+))?`)
	erratumPluralRe  = regexp.MustCompile(`(?i)errata\(s\)|\berratas\b`)
	errataAdjunct    = map[string]bool{
		"entry": true, "entries": true, "item": true, "items": true, "block": true, "document": true,
		"file": true, "prompt": true, "draft": true, "command": true, "path": true, "marker": true,
		"text": true, "section": true, "target": true, "message": true,
	}
)

func erratumMisuses(text string) []string {
	var bad []string
	for _, m := range erratumArticleRe.FindAllStringSubmatch(text, -1) {
		if !errataAdjunct[strings.ToLower(m[2])] {
			bad = append(bad, m[0])
		}
	}
	return append(bad, erratumPluralRe.FindAllString(text, -1)...)
}

func TestErratumMisusesDetector(t *testing.T) {
	for text, want := range map[string]int{
		"append an errata instead":           1,
		"Append an **errata** instead":       1,
		"fix with a new errata.":             1,
		"write a concise errata — what":      1,
		"%d errata(s) applied":               1,
		"folds erratas in":                   1,
		"append an errata entry":             0,
		"an errata item of a runbook":        0,
		"append an erratum instead":          0,
		"the errata of F-0001":               0,
		"cerne feature errata F-0001 --file": 0,
	} {
		if got := len(erratumMisuses(text)); got != want {
			t.Errorf("%q: %d misuses, want %d", text, got, want)
		}
	}
}

func TestEnglishTextSaysErratum(t *testing.T) {
	fset := token.NewFileSet()
	for _, root := range []string{"..", filepath.Join("..", "..", "cmd")} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			var texts []string
			switch {
			case strings.HasSuffix(path, ".md"):
				b, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				texts = []string{string(b)}
			case strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go"):
				f, err := parser.ParseFile(fset, path, nil, 0)
				if err != nil {
					return err
				}
				ast.Inspect(f, func(n ast.Node) bool {
					if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						if s, err := strconv.Unquote(lit.Value); err == nil {
							texts = append(texts, s)
						}
					}
					return true
				})
			}
			for _, s := range texts {
				for _, bad := range erratumMisuses(s) {
					t.Errorf("%s: %q — one correction is an erratum, several are errata (B-0102)", path, bad)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
