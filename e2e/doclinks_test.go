package e2e_test

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	mdLink     = regexp.MustCompile(`\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	htmlLink   = regexp.MustCompile(`(?:href|src)="([^"]+)"`)
	srcsetAttr = regexp.MustCompile(`srcset="([^"]+)"`)
	codeSpan   = regexp.MustCompile("`[^`\n]*`")
	headingRe  = regexp.MustCompile(`^#{1,6}\s+(.*?)\s*#*\s*$`)
	headingMd  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	slugDrop   = regexp.MustCompile(`[^\p{L}\p{N}\s_-]`)
	lineAnchor = regexp.MustCompile(`^L\d+(C\d+)?(-L\d+(C\d+)?)?$`)
)

// proseLines returns the lines of a markdown file that are not inside a fenced
// code block, with inline code spans blanked.
func proseLines(src string) []string {
	var out []string
	fence := false
	for _, l := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
			continue
		}
		if !fence {
			out = append(out, codeSpan.ReplaceAllString(l, ""))
		}
	}
	return out
}

// githubSlugs lists the anchors GitHub gives the headings of a markdown file:
// lowercase, punctuation dropped, spaces to hyphens, -1, -2 on repeats.
func githubSlugs(src string) map[string]bool {
	slugs := map[string]bool{}
	seen := map[string]int{}
	for _, l := range proseLines(src) {
		m := headingRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		txt := headingMd.ReplaceAllString(m[1], "$1")
		txt = strings.NewReplacer("`", "", "*", "").Replace(txt)
		s := strings.ReplaceAll(strings.ToLower(slugDrop.ReplaceAllString(strings.ToLower(txt), "")), " ", "-")
		if n := seen[s]; n > 0 {
			slugs[s+"-"+strconv.Itoa(n)] = true
		} else {
			slugs[s] = true
		}
		seen[s]++
	}
	return slugs
}

// publicDocs lists the markdown files a reader meets: the README, the install
// guide and everything under docs/, the founding case included.
func publicDocs(t *testing.T, root string) []string {
	t.Helper()
	files := []string{"README.md", "INSTALL.md"}
	err := filepath.WalkDir(filepath.Join(root, "docs"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".md") {
			rel, _ := filepath.Rel(root, p)
			files = append(files, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// F-0579 crit. 6
func TestDocLinksResolve(t *testing.T) {
	root := ".."
	slugCache := map[string]map[string]bool{}
	for _, f := range publicDocs(t, root) {
		b, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Fatal(err)
		}
		var targets []string
		for _, l := range proseLines(string(b)) {
			for _, m := range mdLink.FindAllStringSubmatch(l, -1) {
				targets = append(targets, m[1])
			}
			for _, m := range htmlLink.FindAllStringSubmatch(l, -1) {
				targets = append(targets, m[1])
			}
			for _, m := range srcsetAttr.FindAllStringSubmatch(l, -1) {
				for _, c := range strings.Split(m[1], ",") {
					if parts := strings.Fields(c); len(parts) > 0 {
						targets = append(targets, parts[0])
					}
				}
			}
		}
		for _, tg := range targets {
			if strings.HasPrefix(tg, "http://") || strings.HasPrefix(tg, "https://") || strings.HasPrefix(tg, "mailto:") {
				continue
			}
			path, anchor, _ := strings.Cut(tg, "#")
			if anchor != "" {
				if a, err := url.PathUnescape(anchor); err == nil {
					anchor = a
				}
			}
			dest := f
			if path != "" {
				p, err := url.PathUnescape(path)
				if err != nil {
					p = path
				}
				dest = filepath.Join(filepath.Dir(f), p)
				if _, err := os.Stat(filepath.Join(root, dest)); err != nil {
					t.Errorf("%s: link %q points to a file that does not exist", f, tg)
					continue
				}
			}
			if anchor == "" || lineAnchor.MatchString(anchor) || !strings.HasSuffix(dest, ".md") {
				continue
			}
			slugs, ok := slugCache[dest]
			if !ok {
				db, err := os.ReadFile(filepath.Join(root, dest))
				if err != nil {
					t.Errorf("%s: link %q: %v", f, tg, err)
					continue
				}
				slugs = githubSlugs(string(db))
				slugCache[dest] = slugs
			}
			if !slugs[strings.ToLower(anchor)] {
				t.Errorf("%s: link %q points to a heading that does not exist in %s", f, tg, dest)
			}
		}
	}
}

// F-0579 crit. 4: the Quickstart lives in its tutorial page, with the block
// the quickstart workflow runs (release.yml calls that workflow).
func TestDocFixedPaths(t *testing.T) {
	const tutorial = "docs/tutorials/quickstart.md"
	page, err := os.ReadFile(filepath.Join("..", tutorial))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "<!-- quickstart -->") {
		t.Errorf("%s lost its <!-- quickstart --> block, which quickstart.yml runs", tutorial)
	}
	flow, err := os.ReadFile("../.github/workflows/quickstart.yml")
	if err != nil {
		t.Fatal(err)
	}
	var loop string
	for _, l := range strings.Split(string(flow), "\n") {
		if strings.Contains(l, "for f in ") {
			loop = l
		}
	}
	if !strings.Contains(loop, tutorial) {
		t.Errorf("the quickstart.yml loop %q does not run %s", loop, tutorial)
	}
	if !strings.Contains(string(flow), "paths: [") || !strings.Contains(string(flow), tutorial+",") {
		t.Errorf("quickstart.yml paths do not list %s", tutorial)
	}
	for _, f := range []string{"docs/first-week.md", "docs/provider-parity.md", "INSTALL.md"} {
		if _, err := os.Stat(filepath.Join("..", f)); err != nil {
			t.Errorf("%s moved: the binary, a golden test or the installers pin that path", f)
		}
	}
}
