package e2e_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0585: the README opens with a product block (the problem, the lifecycle,
// a conversation and the quickstart) between the dashboard caption and the
// documentation map.

// readmeSection returns the body of the first heading whose line is exactly
// heading, up to the next heading of the same or a higher level.
func readmeSection(t *testing.T, src, heading string) string {
	t.Helper()
	level := strings.Index(heading, " ")
	lines := strings.Split(src, "\n")
	fence := false
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
		}
		if fence || l != heading {
			continue
		}
		var body []string
		inner := false
		for _, m := range lines[i+1:] {
			if strings.HasPrefix(strings.TrimSpace(m), "```") {
				inner = !inner
			}
			if !inner {
				if h := headingRe.FindString(m); h != "" && strings.Index(m, " ") <= level {
					break
				}
			}
			body = append(body, m)
		}
		return strings.Join(body, "\n")
	}
	t.Fatalf("README has no %q", heading)
	return ""
}

// fenced returns the lines inside the first fenced block opened by open.
func fenced(t *testing.T, body, open string) []string {
	t.Helper()
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != open {
			continue
		}
		for j, m := range lines[i+1:] {
			if strings.TrimSpace(m) == "```" {
				return lines[i+1 : i+1+j]
			}
		}
	}
	t.Fatalf("no %s block in:\n%s", open, body)
	return nil
}

// F-0585 crit. 1, F-0585 crit. 8: the product block sits between the caption and
// the map, in order, and no heading repeats (a repeat gets a -1 anchor).
func TestReadmeProductBlockOrder(t *testing.T) {
	src := readDoc(t, "..", "README.md")
	lines := unfencedLines(src)
	pos := func(pred func(string) bool, what string) int {
		for i, l := range lines {
			if pred(l) {
				return i
			}
		}
		t.Fatalf("README has no %s", what)
		return -1
	}
	at := func(prefix string) int {
		return pos(func(l string) bool { return strings.HasPrefix(l, prefix) }, prefix)
	}
	order := []int{
		at("*cerne's own dashboard"),
		at("What sets cerne apart"),
		at("## The problem"),
		at("## How it works"),
		at("## See it running"),
		at("## Quickstart"),
		at("## Where to start"),
	}
	if !slices.IsSorted(order) {
		t.Errorf("README product block out of order (caption, What sets cerne apart, The problem, How it works, See it running, Quickstart, Where to start): lines %v", order)
	}
	seen := map[string]bool{}
	for _, l := range lines {
		if m := headingRe.FindStringSubmatch(l); m != nil {
			if seen[m[1]] {
				t.Errorf("README repeats the heading %q; GitHub gives the second one a -1 anchor", m[1])
			}
			seen[m[1]] = true
		}
	}
}

// F-0585 crit. 2: The problem contrasts life without and with cerne, three to
// four items each, and its "Why…" link leads to the explanation page.
func TestReadmeProblemContrast(t *testing.T) {
	body := readmeSection(t, readDoc(t, "..", "README.md"), "## The problem")
	for _, list := range []string{"**Without cerne**", "**With cerne**"} {
		i := strings.Index(body, list)
		if i < 0 {
			t.Fatalf("The problem has no %s list", list)
		}
		n := 0
		for _, l := range strings.Split(strings.TrimLeft(body[i+len(list):], "\n"), "\n") {
			if !strings.HasPrefix(l, "- ") {
				break
			}
			n++
		}
		if n < 3 || n > 4 {
			t.Errorf("The problem: %s has %d items, want 3 or 4", list, n)
		}
	}
	if !regexp.MustCompile(`Why[^\[\]]*\[[^\]]*\]\(docs/explanation/the-problem\.md\)`).MatchString(body) {
		t.Error(`The problem does not end in a "Why…" link to docs/explanation/the-problem.md`)
	}
}

var mermaidLabel = regexp.MustCompile(`\|[^|]*\|`)

// F-0585 crit. 3: How it works draws the feature lifecycle in Mermaid with the
// domain's states only, and marks approve and accept as the person's.
func TestReadmeLifecycleDiagram(t *testing.T) {
	body := readmeSection(t, readDoc(t, "..", "README.md"), "## How it works")
	valid, _ := domain.ValidStates("feature")
	var states, labels []string
	for _, l := range fenced(t, body, "```mermaid") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "flowchart") || strings.HasPrefix(l, "linkStyle") || strings.HasPrefix(l, "%%") {
			continue
		}
		labels = append(labels, mermaidLabel.FindAllString(l, -1)...)
		for _, tok := range strings.Fields(strings.ReplaceAll(mermaidLabel.ReplaceAllString(l, " "), "-->", " ")) {
			if !slices.Contains(valid, tok) {
				t.Errorf("the lifecycle diagram names %q, which is not a feature state (%v)", tok, valid)
			}
			states = append(states, tok)
		}
	}
	for _, s := range []string{"candidate", "approved", "in_development", "implemented", "done"} {
		if !slices.Contains(states, s) {
			t.Errorf("the lifecycle diagram lacks the state %s", s)
		}
	}
	for _, gate := range []string{"you approve", "you accept"} {
		if !slices.ContainsFunc(labels, func(l string) bool { return strings.Contains(strings.ToLower(l), gate) }) {
			t.Errorf("the lifecycle diagram does not mark %q as the person's", gate)
		}
	}
}

// F-0585 crit. 4: How it works shows the board and a feature page, and holds
// the comparison table.
func TestReadmeShowsBoardAndComparison(t *testing.T) {
	body := readmeSection(t, readDoc(t, "..", "README.md"), "## How it works")
	for _, want := range []string{"docs/assets/ui-kanban.png", "docs/assets/ui-feature.png", "\n### Compared with other approaches\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("How it works lacks %q", strings.TrimSpace(want))
		}
	}
}

// tableAfter returns the table rows that follow the heading.
func tableAfter(t *testing.T, src, heading string) []string {
	t.Helper()
	i := strings.Index(src, "\n"+heading+"\n")
	if i < 0 {
		t.Fatalf("no %q", heading)
	}
	var rows []string
	for _, l := range strings.Split(strings.TrimLeft(src[i+len(heading)+2:], "\n"), "\n") {
		if !strings.HasPrefix(l, "|") {
			break
		}
		rows = append(rows, l)
	}
	if len(rows) == 0 {
		t.Fatalf("no table after %q", heading)
	}
	return rows
}

// lineStarting returns the first line of src that starts with prefix.
func lineStarting(t *testing.T, src, prefix, where string) string {
	t.Helper()
	for _, l := range strings.Split(src, "\n") {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	t.Fatalf("%s has no line starting %q", where, prefix)
	return ""
}

// F-0585 crit. 5: the paragraph and the table the README copies from a page
// stay identical to the page.
func TestReadmeCopiesMatchPages(t *testing.T) {
	readme := readDoc(t, "..", "README.md")
	problem := readDoc(t, "..", "docs/explanation/the-problem.md")
	const apart = "What sets cerne apart"
	if got, want := lineStarting(t, readme, apart, "README"), lineStarting(t, problem, apart, "the-problem.md"); got != want {
		t.Errorf("the README's %q paragraph differs from docs/explanation/the-problem.md:\nREADME: %s\npage:   %s", apart, got, want)
	}
	how := readDoc(t, "..", "docs/explanation/how-it-works.md")
	got := tableAfter(t, readme, "### Compared with other approaches")
	want := tableAfter(t, how, "## Compared with other approaches")
	if !slices.Equal(got, want) {
		t.Errorf("the README's comparison table differs from docs/explanation/how-it-works.md:\nREADME: %q\npage:   %q", got, want)
	}
}

var (
	cerneCall = regexp.MustCompile(`\bcerne((?:\s[^\s].*?)?)(?:\s{3,}|$)`)
	cmdWord   = regexp.MustCompile(`^[a-z][a-z-]*$`)
)

// F-0585 crit. 6: See it running is a conversation: the person asks, approves
// and accepts; every cerne command the agent runs exists, with its flags.
func TestReadmeConversationCommandsExist(t *testing.T) {
	body := readmeSection(t, readDoc(t, "..", "README.md"), "## See it running")
	block := fenced(t, body, "```text")
	var you []string
	calls := 0
	for _, l := range block {
		if strings.HasPrefix(l, "You:") {
			you = append(you, l)
		}
		for _, m := range cerneCall.FindAllStringSubmatch(l, -1) {
			fields := strings.Fields(m[1])
			n := 0
			for n < len(fields) && cmdWord.MatchString(fields[n]) {
				n++
			}
			path := fields[:n]
			cmd, _, err := cli.Root().Find(path)
			if err != nil || cmd.CommandPath() != strings.Join(append([]string{"cerne"}, path...), " ") {
				t.Errorf("the conversation runs `cerne %s`, which is not a cerne command", strings.Join(path, " "))
				continue
			}
			calls++
			for _, f := range fields[n:] {
				name, ok := strings.CutPrefix(f, "--")
				if !ok {
					continue
				}
				name, _, _ = strings.Cut(name, "=")
				if cmd.Flags().Lookup(name) == nil && cmd.InheritedFlags().Lookup(name) == nil {
					t.Errorf("the conversation passes --%s to `%s`, which has no such flag", name, cmd.CommandPath())
				}
			}
		}
	}
	if calls < 3 {
		t.Errorf("the conversation shows %d cerne commands, want at least 3", calls)
	}
	joined := strings.Join(you, "\n")
	for _, act := range []string{"Approve", "Accept"} {
		if !strings.Contains(joined, act) {
			t.Errorf("in the conversation the person never says %q", act)
		}
	}
	if len(you) < 3 {
		t.Errorf("the person speaks %d times, want the request, the approval and the acceptance", len(you))
	}
}

// F-0585 crit. 7: the Quickstart sends installing to INSTALL.md, runs init and
// ui in a quickstart block, ends at the tutorial, and the quickstart workflow
// runs the README again.
func TestReadmeQuickstart(t *testing.T) {
	body := readmeSection(t, readDoc(t, "..", "README.md"), "## Quickstart")
	for _, want := range []string{"](INSTALL.md)", "](docs/tutorials/quickstart.md)", "<!-- quickstart -->\n```bash\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("the Quickstart lacks %q", want)
		}
	}
	qs := strings.Index(body, "<!-- quickstart -->")
	if qs < 0 {
		return
	}
	block := strings.Join(fenced(t, body[qs:], "```bash"), "\n")
	for _, c := range []string{"cerne init", "cerne ui"} {
		if !strings.Contains(block, c) {
			t.Errorf("the Quickstart block does not run %q", c)
		}
	}
	wf := readDoc(t, "..", ".github/workflows/quickstart.yml")
	i := strings.Index(wf, "for f in ")
	if i < 0 {
		t.Fatal("quickstart.yml has no loop over the quickstart pages")
	}
	if loop, _, _ := strings.Cut(wf[i:], "\n"); !strings.Contains(loop, " README.md") {
		t.Errorf("quickstart.yml does not run the README's blocks: %s", loop)
	}
}

// F-0585 crit. 9: the dashboard caption cites the measured reduction, its
// date and the page that measured it.
func TestReadmeCaptionCitesMeasuredReduction(t *testing.T) {
	caption := lineStarting(t, readDoc(t, "..", "README.md"), "*cerne's own dashboard", "README")
	for _, want := range []string{"96.4%", "2026-11-16", "](docs/reference/layers-and-roles.md"} {
		if !strings.Contains(caption, want) {
			t.Errorf("the dashboard caption lacks %q: %s", want, caption)
		}
	}
	if !strings.Contains(readDoc(t, "..", "docs/reference/layers-and-roles.md"), "96.4% of the stored documentation") {
		t.Error("docs/reference/layers-and-roles.md no longer measures 96.4%; the README caption cites it")
	}
}

var (
	emoji = regexp.MustCompile(`[\x{1F300}-\x{1FAFF}\x{2600}-\x{27BF}\x{2B50}\x{2705}\x{274C}]`)
	badge = regexp.MustCompile(`<img[^>]+src="[^"]*(?:shields\.io|badge\.svg)[^"]*"`)
)

// F-0585 crit. 10: no emoji headings, no wall of badges, no star history.
func TestReadmeNoShowroomExcess(t *testing.T) {
	src := readDoc(t, "..", "README.md")
	for _, l := range unfencedLines(src) {
		if headingRe.MatchString(l) && emoji.MatchString(l) {
			t.Errorf("README heading with an emoji: %s", l)
		}
	}
	if n := len(badge.FindAllString(src, -1)); n > 4 {
		t.Errorf("README shows %d badges, want at most the four it had", n)
	}
	if strings.Contains(strings.ToLower(src), "star-history") {
		t.Error("README shows a star history chart")
	}
}

var codeCall = regexp.MustCompile("`(cerne [^`]+)`")

// F-0586 crit. 1, F-0586 crit. 2, F-0586 crit. 4, F-0586 crit. 5, F-0586 crit. 6:
// the Quickstart shows how to install, for each system, and how to update,
// before init; the install blocks are not run by the quickstart check.
func TestReadmeInstallAndUpdate(t *testing.T) {
	body := readmeSection(t, readDoc(t, "..", "README.md"), "## Quickstart")
	initAt := strings.Index(body, "<!-- quickstart -->\n```bash\ncerne init")
	if initAt < 0 {
		t.Fatal("the Quickstart has no <!-- quickstart --> block starting with cerne init")
	}
	install := body[:initAt]
	for _, b := range []struct{ system, block string }{
		{"macOS or Linux", "```bash\nbrew install henriquesakata/tap/cerne\n```"},
		{"install script", "```bash\ncurl -fsSL https://raw.githubusercontent.com/henriquesakata/cerne/main/install.sh | sh\n```"},
		{"Windows", "```powershell\nirm https://raw.githubusercontent.com/henriquesakata/cerne/main/install.ps1 | iex\n```"},
	} {
		i := strings.Index(install, b.block)
		if i < 0 {
			t.Errorf("the Quickstart does not show, before cerne init, the block:\n%s", b.block)
			continue
		}
		if !strings.Contains(install[:i], b.system) {
			t.Errorf("no line before the block %q says it is for %s", strings.Split(b.block, "\n")[1], b.system)
		}
	}
	for _, want := range []string{"`cerne update`", "](INSTALL.md#updating)", "Scoop", "](INSTALL.md)"} {
		if !strings.Contains(install, want) {
			t.Errorf("the Quickstart lacks %q before cerne init", want)
		}
	}
	for _, m := range codeCall.FindAllStringSubmatch(install, -1) {
		fields := strings.Fields(m[1])[1:]
		n := 0
		for n < len(fields) && cmdWord.MatchString(fields[n]) {
			n++
		}
		cmd, _, err := cli.Root().Find(fields[:n])
		if err != nil || cmd.CommandPath() != strings.Join(append([]string{"cerne"}, fields[:n]...), " ") {
			t.Errorf("the Quickstart cites `%s`, which is not a cerne command", m[1])
			continue
		}
		cmd.InitDefaultVersionFlag() // cobra adds --version only on Execute
		for _, f := range fields[n:] {
			if name, ok := strings.CutPrefix(f, "--"); ok && cmd.Flags().Lookup(name) == nil && cmd.InheritedFlags().Lookup(name) == nil {
				t.Errorf("the Quickstart passes --%s to `%s`, which has no such flag", name, cmd.CommandPath())
			}
		}
	}
	if strings.Contains(install, "<!-- quickstart -->") {
		t.Error("an install block is marked <!-- quickstart -->; only the init and ui block runs in the quickstart check")
	}
	// F-0587 crit. 1, F-0587 crit. 2: the README says what cerne update does
	// outside a project, and stays tied to the command's own --help.
	update, _, err := cli.Root().Find([]string{"update"})
	if err != nil {
		t.Fatalf("cerne update: %v", err)
	}
	if help := strings.Join(strings.Fields(update.Long), " "); !strings.Contains(help, "Outside a project it updates the binary alone") {
		t.Error("cerne update --help no longer says it updates the binary alone outside a project; review the README's Update")
	}
	if !strings.Contains(readmeSection(t, body, "### Update"), "Outside a project, it updates the binary alone.") {
		t.Error("the README's Update does not say that, outside a project, cerne update updates the binary alone")
	}
}
