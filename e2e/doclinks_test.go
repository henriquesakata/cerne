package e2e_test

import (
	"io/fs"
	"net/url"
	"os"
	"path"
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

// F-0579 crit. 6, F-0582 crit. 11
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

// B-0200: the last line of the installers links a README heading that exists.
func TestInstallersLinkAReadmeHeading(t *testing.T) {
	readme := githubSlugs(readDoc(t, "..", "README.md"))
	link := regexp.MustCompile(`https://github\.com/henriquesakata/cerne#([\w-]+)`)
	for _, f := range []string{"install.sh", "install.ps1"} {
		m := link.FindStringSubmatch(readDoc(t, "..", f))
		if m == nil {
			t.Errorf("%s links no README section", f)
		} else if !readme[m[1]] {
			t.Errorf("%s links #%s, a heading the README does not have", f, m[1])
		}
	}
}

// F-0579 crit. 4: the Quickstart lives in its tutorial page, with the block
// the quickstart workflow runs (release.yml calls that workflow).
// F-0582 crit. 11: the fixed paths and the quickstart loop still hold.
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

// contentPages lists the pages the README map sorts by type: the three fixed
// paths and every page of the four Diataxis folders (F-0582).
func contentPages(t *testing.T, root string) []string {
	t.Helper()
	pages := []string{"INSTALL.md", "docs/first-week.md", "docs/provider-parity.md"}
	for _, dir := range []string{"tutorials", "how-to", "reference", "explanation"} {
		matches, err := filepath.Glob(filepath.Join(root, "docs", dir, "*.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range matches {
			rel, _ := filepath.Rel(root, m)
			pages = append(pages, filepath.ToSlash(rel))
		}
	}
	return pages
}

// docType is the README map row a content page belongs to.
func docType(page string) string {
	switch {
	case page == "docs/first-week.md" || strings.HasPrefix(page, "docs/tutorials/"):
		return "Learn"
	case page == "INSTALL.md" || strings.HasPrefix(page, "docs/how-to/"):
		return "Do"
	case page == "docs/provider-parity.md" || strings.HasPrefix(page, "docs/reference/"):
		return "Look up"
	case strings.HasPrefix(page, "docs/explanation/"):
		return "Understand"
	}
	return ""
}

func readDoc(t *testing.T, root, page string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, page))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// unfencedLines are the lines outside fenced code blocks, code spans kept.
func unfencedLines(src string) []string {
	var out []string
	fence := false
	for _, l := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
			continue
		}
		if !fence {
			out = append(out, l)
		}
	}
	return out
}

// F-0582 crit. 2: every content page is on the README map, in its type's row,
// and no row links a page of another type.
func TestDocMapRowsMatchFolders(t *testing.T) {
	root := ".."
	rows := map[string][]string{}
	for _, l := range strings.Split(readDoc(t, root, "README.md"), "\n") {
		for _, row := range []string{"Learn", "Do", "Look up", "Understand"} {
			if strings.HasPrefix(l, "| **"+row+"** |") {
				for _, m := range mdLink.FindAllStringSubmatch(l, -1) {
					p, _, _ := strings.Cut(m[1], "#")
					rows[row] = append(rows[row], path.Clean(p))
				}
			}
		}
	}
	if len(rows) != 4 {
		t.Fatalf("README map: found rows %v, want Learn, Do, Look up and Understand", rows)
	}
	onRow := map[string]string{}
	for row, links := range rows {
		for _, p := range links {
			onRow[p] = row
			if typ := docType(p); typ != "" && typ != row {
				t.Errorf("README map: %s is on the %s row, but it is a %s page", p, row, typ)
			}
		}
	}
	for _, p := range contentPages(t, root) {
		if onRow[p] == "" {
			t.Errorf("README map: %s is on no row; it belongs on %s", p, docType(p))
		}
	}
}

// F-0582 crit. 4: no page teaches the AUR package, which is not published;
// INSTALL.md says so in one line.
func TestNoAURInstallCommands(t *testing.T) {
	root := ".."
	for _, p := range contentPages(t, root) {
		doc := readDoc(t, root, p)
		for _, bad := range []string{"yay -S cerne-bin", "yay -Syu cerne-bin", "makepkg", "aur.archlinux.org/cerne-bin.git"} {
			if strings.Contains(doc, bad) {
				t.Errorf("%s has %q, a command for an AUR package that is not published", p, bad)
			}
		}
	}
	if install := readDoc(t, root, "INSTALL.md"); !strings.Contains(install, "cerne-bin") || !strings.Contains(install, "not published") {
		t.Error("INSTALL.md does not say the cerne-bin AUR package is not published yet")
	}
}

// F-0582 crit. 5: the English pages write the bar line as `Bar:`; `Barra:`
// only appears as the Portuguese form, after `Bar:` in the same line.
func TestBarraOnlyBesideBar(t *testing.T) {
	root := ".."
	for _, p := range append(contentPages(t, root), "README.md") {
		for i, l := range strings.Split(readDoc(t, root, p), "\n") {
			at := strings.Index(l, "`Barra:`")
			if at >= 0 && !strings.Contains(l[:at], "`Bar:`") {
				t.Errorf("%s:%d writes `Barra:` without `Bar:` before it: %s", p, i+1, l)
			}
		}
	}
}

// F-0582 crit. 6: the install commands live in INSTALL.md only, and the
// Quickstart sends the reader there instead of repeating them or the manual
// flow of start-a-project. F-0586 crit. 3: the README is the one other page
// that shows them, and its copies are INSTALL.md's.
func TestInstallCommandsOnlyInInstallMD(t *testing.T) {
	root := ".."
	cmds := []string{
		"brew install henriquesakata/tap/cerne",
		"raw.githubusercontent.com/henriquesakata/cerne/main/install.sh",
		"raw.githubusercontent.com/henriquesakata/cerne/main/install.ps1",
	}
	readme := readDoc(t, root, "README.md")
	for _, c := range cmds {
		if !strings.Contains(readme, c) {
			t.Errorf("README.md lacks the install command %q that INSTALL.md shows", c)
		}
	}
	for _, p := range contentPages(t, root) {
		if p == "INSTALL.md" {
			continue
		}
		doc := readDoc(t, root, p)
		for _, c := range cmds {
			if strings.Contains(doc, c) {
				t.Errorf("%s repeats the install command %q; link INSTALL.md instead", p, c)
			}
		}
	}
	install := readDoc(t, root, "INSTALL.md")
	for _, c := range cmds {
		if !strings.Contains(install, c) {
			t.Errorf("INSTALL.md lacks the install command %q", c)
		}
	}
	quick := readDoc(t, root, "docs/tutorials/quickstart.md")
	if !strings.Contains(quick, "](../../INSTALL.md)") {
		t.Error("the Quickstart does not link INSTALL.md for the install step")
	}
	if strings.Contains(quick, "cerne push") {
		t.Error("the Quickstart still repeats the manual flow of start-a-project (cerne push)")
	}
}

var commitCernerc = regexp.MustCompile("(?i)\\bcommit\\b[^|]*\\.cernerc") // [^|]: a table cell that merely mentions .cernerc is not an instruction

// F-0582 crit. 7: the list of what to commit after init lives in
// what-init-writes; every page that tells you to commit links it, and every
// git add of .cernerc also adds the .claude files that page lists.
func TestCommitListOneSource(t *testing.T) {
	root := ".."
	const ref = "docs/reference/what-init-writes.md"
	for _, p := range contentPages(t, root) {
		doc := readDoc(t, root, p)
		for i, l := range strings.Split(doc, "\n") {
			if strings.Contains(l, "git add") && strings.Contains(l, ".cernerc") &&
				(!strings.Contains(l, ".claude/settings.json") || !strings.Contains(l, ".claude/hooks")) {
				t.Errorf("%s:%d adds .cernerc without .claude/settings.json and .claude/hooks: %s", p, i+1, l)
			}
		}
		if p == ref {
			continue
		}
		for _, l := range unfencedLines(doc) {
			if commitCernerc.MatchString(l) && !strings.Contains(doc, "what-init-writes.md") {
				t.Errorf("%s tells you to commit cerne's files but does not link %s", p, ref)
				break
			}
		}
	}
	list := readDoc(t, root, ref)
	if !strings.Contains(list, "## What to commit") {
		t.Fatalf("%s has no \"What to commit\" section", ref)
	}
	section := list[strings.Index(list, "## What to commit"):]
	for _, f := range []string{".cernerc", "docs.lock", ".gitattributes", ".gitignore", ".claude/settings.json", ".claude/hooks/", ".claude/skills/", ".docs/"} {
		if !strings.Contains(section, "`"+f+"`") {
			t.Errorf("%s \"What to commit\" does not list `%s`", ref, f)
		}
	}
}

var (
	whyLink  = regexp.MustCompile(`\[Why[^\]]*\]\(([^)\s]+)\)`)
	whyLabel = regexp.MustCompile(`(?:^|[.!?]\s+)Why[^:\[\]]*:\s*\[[^\]]*\]\(([^)\s]+)\)`)
)

// F-0582 crit. 9: a link labelled "Why…" leads to an explanation page.
func TestWhyLabelsLeadToExplanation(t *testing.T) {
	root := ".."
	for _, p := range append(contentPages(t, root), "README.md") {
		for _, l := range proseLines(readDoc(t, root, p)) {
			for _, re := range []*regexp.Regexp{whyLink, whyLabel} {
				for _, m := range re.FindAllStringSubmatch(l, -1) {
					target, _, _ := strings.Cut(m[1], "#")
					if target == "" {
						target = p
					} else {
						target = path.Clean(path.Join(path.Dir(p), target))
					}
					if !strings.HasPrefix(target, "docs/explanation/") {
						t.Errorf("%s: a \"Why\" label leads to %s, which is not an explanation page: %s", p, target, strings.TrimSpace(l))
					}
				}
			}
		}
	}
}
