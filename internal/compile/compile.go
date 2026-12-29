// Package compile builds the deterministic half of `cerne compile`: the set
// of wiki pages a project should have, which of them are stale (input-hash),
// and the prompt that synthesizes each. The non-deterministic half — the
// synthesis text — is produced by the host agent (delegation) or a Provider.
package compile

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/henriquesakata/cerne/internal/promptdata"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/wiki"
)

// EntitySource is one live entity feeding a wiki page, with the content the
// prompt needs and the state every consumer must respect.
type EntitySource struct {
	ID      string
	Kind    string // feature | decision | reference
	State   string
	Title   string
	Content string // ORIGINAL source content — what InputHash hashes (dirty-tracking); of a delivered feature, only what the prompt carries (F-0716)
	// promptContent is Content with references to superseded entities resolved to
	// their terminal successor ("D-0002 (formerly D-0003)"); it feeds the prompt only,
	// so the rewrite never changes InputHash. Empty means "use Content unchanged".
	promptContent string
}

// Page is one synthesis page: a module's live features, the active-decisions
// page, the current-references page, or — only when the project declares no
// modules — the cross-cutting "project" page holding every live entity.
type Page struct {
	Name    string // module name, "decisions", "references", or "project"
	Rel     string // path under content/wiki without extension ("modules/x" | "decisions" | "references" | "project")
	Sources []EntitySource
	// LeftOut is how many of the page's features did not fit maxPagePromptChars
	// (F-0716). They are no source: a change in one does not mark the page.
	LeftOut int
}

// Pages computes the deterministic page set for the backend at repoDir:
//   - one page per declared module (its live features), in proj.Modules order;
//   - a "decisions" page (active decisions), only when at least one exists;
//   - a "references" page (current references), only when at least one exists;
//   - a "project" page, ONLY when the project declares no modules, holding
//     every live entity (the small-project fallback).
//
// When the project HAS modules, live features without a declared module are
// synthesized in NO page — they are covered by CONTEXT.md / search instead
// (see ModulelessSkipped). Page order is deterministic: modules, decisions,
// references, project.
func Pages(repoDir string) ([]Page, error) {
	proj, err := store.LoadProject(repoDir)
	if err != nil {
		return nil, err
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, err
	}
	decisions, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return nil, err
	}
	references, err := store.LoadAllReferences(repoDir)
	if err != nil {
		return nil, err
	}

	features = slices.DeleteFunc(features, func(f store.Feature) bool { return !wiki.SourceState(f.State) })
	if err := sortForPage(repoDir, features); err != nil {
		return nil, err
	}
	resolve := supersededResolver(repoDir)

	var pages []Page
	for _, m := range proj.Modules {
		p := Page{Name: m, Rel: "modules/" + m}
		p.addFeatures(repoDir, features, func(f store.Feature) bool { return f.Module == m }, resolve)
		pages = append(pages, p)
	}

	// decisions page: active decisions, only when at least one exists.
	var dsrcs []EntitySource
	for _, d := range decisions {
		if d.State == domain.DecisionActive {
			src := decisionSource(repoDir, d)
			src.promptContent = rewriteSupersededRefs(src.Content, resolve)
			dsrcs = append(dsrcs, src)
		}
	}
	if len(dsrcs) > 0 {
		pages = append(pages, Page{Name: "decisions", Rel: "decisions", Sources: dsrcs})
	}

	// references page: current references, only when at least one exists.
	var rsrcs []EntitySource
	for _, r := range references {
		if r.State == domain.ReferenceCurrent {
			src := referenceSource(repoDir, r)
			src.promptContent = rewriteSupersededRefs(src.Content, resolve)
			rsrcs = append(rsrcs, src)
		}
	}
	if len(rsrcs) > 0 {
		pages = append(pages, Page{Name: "references", Rel: "references", Sources: rsrcs})
	}

	// project page: the small-project fallback, only when no modules are
	// declared. It holds every live/implemented feature. With modules, the
	// module-less features are deliberately omitted from the wiki.
	if len(proj.Modules) == 0 {
		p := Page{Name: "project", Rel: "project"}
		p.addFeatures(repoDir, features, func(store.Feature) bool { return true }, resolve)
		pages = append(pages, p)
	}
	return pages, nil
}

// maxPagePromptChars is the ceiling of a module or project page's prompt,
// about 42 thousand tokens in Portuguese, however many features the project has
// (F-0716).
const maxPagePromptChars = 100_000

// sortForPage orders the features as a page takes them: what is not delivered
// yet, by id, then the deliveries from the newest to the oldest. The delivery
// date is the last feature.completed; an imported card has none and counts by
// its creation (UpdatedAt would move with a retag).
func sortForPage(repoDir string, features []store.Feature) error {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return err
	}
	at := map[string]time.Time{}
	for _, e := range events {
		if e.Type == "feature.completed" && e.At.After(at[e.EntityID]) {
			at[e.EntityID] = e.At
		}
	}
	date := func(f store.Feature) time.Time {
		if !delivered(f) {
			return time.Time{}
		}
		if t, ok := at[f.ID]; ok {
			return t
		}
		return f.CreatedAt
	}
	slices.SortFunc(features, func(a, b store.Feature) int {
		switch da, db := delivered(a), delivered(b); {
		case !da && !db:
			return strings.Compare(a.ID, b.ID)
		case !da:
			return -1
		case !db:
			return 1
		}
		return cmp.Or(date(b).Compare(date(a)), strings.Compare(b.ID, a.ID))
	})
	return nil
}

func delivered(f store.Feature) bool {
	return f.State == domain.StateImplemented || f.State == domain.StateDone
}

// addFeatures fills the page with the features it takes, in the order given,
// until the next one would push the prompt past maxPagePromptChars; the rest is
// only counted, and never read.
func (p *Page) addFeatures(repoDir string, features []store.Feature, takes func(store.Feature) bool, resolve func(string) (string, bool)) {
	size := utf8.RuneCountInString(BuildPagePrompt(store.DocsLanguage(repoDir), *p))
	for _, f := range features {
		if !takes(f) {
			continue
		}
		if p.LeftOut == 0 {
			src := featureSource(repoDir, f)
			src.promptContent = rewriteSupersededRefs(src.Content, resolve)
			size += utf8.RuneCountInString(promptBlock(src))
			if size <= maxPagePromptChars {
				p.Sources = append(p.Sources, src)
				continue
			}
		}
		p.LeftOut++
	}
}

// supersededResolver answers the terminal successor of a superseded entity, for
// the promptContent of a source; Content (and thus InputHash) keeps the
// original reference.
func supersededResolver(repoDir string) func(id string) (string, bool) {
	return func(id string) (string, bool) {
		succ, ok, err := app.TerminalSuccessor(repoDir, id)
		return succ, err == nil && ok
	}
}

// ModulelessSkipped reports how many live (wiki-source) features the wiki
// deliberately omits because they have no declared module. It is 0 when the
// project declares no modules — there every live feature is synthesized on the
// project page, so nothing is skipped. A feature whose module is not among the
// declared modules counts as skipped (it lands in no module page). The compile
// command surfaces this count so the omission is never silent.
func ModulelessSkipped(repoDir string) (int, error) {
	proj, err := store.LoadProject(repoDir)
	if err != nil {
		return 0, err
	}
	if len(proj.Modules) == 0 {
		return 0, nil
	}
	moduleSet := make(map[string]bool, len(proj.Modules))
	for _, m := range proj.Modules {
		moduleSet[m] = true
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range features {
		if wiki.SourceState(f.State) && !moduleSet[f.Module] {
			n++
		}
	}
	return n, nil
}

// InputHash is the digest of the page's sources for dirty-tracking.
func (p Page) InputHash() string {
	ws := make([]wiki.Source, 0, len(p.Sources))
	for _, s := range p.Sources {
		ws = append(ws, wiki.Source{ID: s.ID, State: s.State, ContentHash: contentHash(s.Content)})
	}
	return wiki.InputHash(ws)
}

// Dirty returns the pages that need recompilation: those whose compiled page
// is missing or whose recorded input_hash differs from the current one. With
// force, every page is returned.
func Dirty(repoDir string, pages []Page, force bool) ([]Page, error) {
	var dirty []Page
	for _, p := range pages {
		if force {
			dirty = append(dirty, p)
			continue
		}
		data, err := os.ReadFile(pagePath(repoDir, p))
		if errors.Is(err, fs.ErrNotExist) {
			dirty = append(dirty, p)
			continue
		}
		if err != nil {
			return nil, err
		}
		if wiki.ParseProvenance(data).InputHash != p.InputHash() {
			dirty = append(dirty, p)
		}
	}
	return dirty, nil
}

// Compilable keeps the pages worth compiling: those with at least one
// source, optionally restricted to a single module by scope.
func Compilable(pages []Page, scope string) []Page {
	var out []Page
	for _, p := range pages {
		if len(p.Sources) == 0 {
			continue
		}
		if scope != "" && p.Name != scope {
			continue
		}
		out = append(out, p)
	}
	return out
}

// Orphans are the compiled pages with no source left: the module lost its last
// feature or left the project, or the project gained modules (F-0716). There is
// nothing to synthesize them from, so `cerne compile` removes them. A file with
// no cerne stamp is somebody else's and is never listed.
func Orphans(repoDir string, pages []Page) ([]Page, error) {
	live := map[string]bool{}
	for _, p := range pages {
		live[p.Rel] = len(p.Sources) > 0
	}
	var out []Page
	for _, pattern := range []string{"*.md", "modules/*.md"} {
		files, err := filepath.Glob(filepath.Join(repoDir, "content", "wiki", filepath.FromSlash(pattern)))
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			name := strings.TrimSuffix(filepath.Base(file), ".md")
			rel := strings.TrimSuffix(pattern, "*.md") + name
			if live[rel] {
				continue
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return nil, err
			}
			if wiki.ParseProvenance(data).Page != "" {
				out = append(out, Page{Name: name, Rel: rel})
			}
		}
	}
	return out, nil
}

// Stale is the wiki's freshness signal (F-0316): the pages a plain
// `cerne compile` would recompile — compilable and Dirty — or remove
// (Orphans), so it empties exactly when that compile finishes.
func Stale(repoDir string) ([]Page, error) {
	pages, err := Pages(repoDir)
	if err != nil {
		return nil, err
	}
	stale, err := Dirty(repoDir, Compilable(pages, ""), false)
	if err != nil {
		return nil, err
	}
	orphans, err := Orphans(repoDir, pages)
	return append(stale, orphans...), err
}

// LockPath is the single-flight compile lock (F-0286). It sits NEXT TO the
// backend clone (repoDir is <cache>/<id>/repo), never inside a worktree.
func LockPath(repoDir string) string { return repoDir + ".compile.lock" }

// LockStaleAfter bounds ONE page's synthesis, not a whole run: the holder
// touches the lock after every page. A wiki page is a full LLM call and
// routinely takes minutes, so this window is far wider than gitback's — but a
// crashed holder still frees the wiki within it instead of wedging the project.
const LockStaleAfter = 30 * time.Minute

// Running reports whether a live compile holds the lock: it exists and its
// holder touched it within LockStaleAfter — a lock a new compile would neither
// take nor steal (F-0316's busy probe).
func Running(repoDir string) bool {
	info, err := os.Stat(LockPath(repoDir))
	return err == nil && time.Since(info.ModTime()) < LockStaleAfter
}

// maxSourceExcerptChars bounds each source's content in the synthesis prompt so
// a page aggregating many entities (e.g. the cross-cutting project page) stays
// within one LLM call. It bounds only the PROMPT text — InputHash still hashes
// the source's whole Content (see InputHash), so deep edits keep marking dirty.
const maxSourceExcerptChars = 800

// maxResultExcerptChars bounds the result section of a delivered feature: the
// median section fits whole, and some 200 deliveries fit a page (F-0716).
const maxResultExcerptChars = 400

func excerpt(content string) string { return clip(content, maxSourceExcerptChars) }

// clip returns content unchanged when within limit, otherwise its first limit
// runes (cut on a rune boundary, preferring the last newline within the cap)
// followed by a truncation marker.
func clip(content string, limit int) string {
	r := []rune(content)
	if len(r) <= limit {
		return content
	}
	head := string(r[:limit])
	if nl := strings.LastIndexByte(head, '\n'); nl > 0 {
		head = head[:nl]
	}
	return head + "\n…(content truncated)"
}

// BuildPagePrompt renders the deterministic synthesis prompt for a page, in
// English, closed by the reply-language line of the project (F-0447): the
// instruction plus every source with its state and a bounded excerpt of its
// content. The text the LLM returns is the page body; cerne stamps the
// provenance frontmatter on ingest. The instruction states the output contract
// ValidatePageBody enforces on the way back in (F-0287).
func BuildPagePrompt(l doclang.Lang, p Page) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Synthesize the project's wiki page \"%s\" from the current sources below.\n", p.Name)
	b.WriteString("Write markdown: an overview + how the parts relate today. ")
	b.WriteString("Respect the state of each source and do not invent what is not in the sources.\n")
	// F-0287: this prompt is answered by a Claude Code session, not by a bare
	// completion endpoint. Say what the answer IS, or it may answer with a
	// report about having produced it elsewhere.
	b.WriteString("Return ONLY the page's markdown on standard output, starting with a \"# \" title. ")
	b.WriteString("Do not write files, do not use tools and do not report what you did.\n")
	b.WriteString(promptdata.DataLine + "\n\n")
	for _, s := range p.Sources {
		b.WriteString(promptBlock(s))
	}
	b.WriteString(doclang.Reply(l))
	return b.String()
}

// promptBlock is one source as the prompt shows it.
func promptBlock(s EntitySource) string {
	content := s.Content
	if s.promptContent != "" {
		content = s.promptContent
	}
	return fmt.Sprintf("## %s — %s (%s, %s)\n\n%s\n\n", s.ID, s.Title, s.Kind, s.State, promptdata.Wrap(s.Kind, s.ID, excerpt(strings.TrimSpace(content))))
}

// featureSource reads a feature. A delivered one speaks by what it delivered,
// its result section: the start of its documents is the spec's problem, which
// the delivery ended (F-0716). With no filled section it reads as the others.
func featureSource(repoDir string, f store.Feature) EntitySource {
	content := ""
	if delivered(f) {
		content = resultSection(repoDir, f.ID)
	}
	if content == "" {
		content = readFeatureContent(repoDir, f.ID)
	}
	return EntitySource{ID: f.ID, Kind: "feature", State: string(f.State), Title: f.Title,
		Content: withErrata(repoDir, f.ID, content)}
}

// resultSection is the bounded text of the feature's result section.
func resultSection(repoDir, id string) string {
	_, body := ResultSection(readFile(filepath.Join(repoDir, "content", "features", id, "result.md")))
	return clip(body, maxResultExcerptChars)
}

// ResultSection is the heading line and the body of the section of a result
// that says what was delivered, in any documentation language, without the
// template's comments nor cerne's marked-criteria line; "" when it has none.
// It ends at the next heading of its level, so the blocks cerne writes under
// their own ("## Entrega", "## Custo") stay out.
func ResultSection(result string) (heading, body string) {
	var lines []string
	var fence doccheck.Fence
	in := false
	text := string(doccheck.StripHTMLComments([]byte(result)))
	for _, line := range strings.Split(doclang.WithoutMarkedTestLines(text), "\n") {
		if !fence.Line(line) && (strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ")) {
			if in {
				break
			}
			if in = doclang.IsResultSection(strings.TrimPrefix(line, "## ")); in {
				heading = strings.TrimSpace(line)
			}
			continue
		}
		if in {
			lines = append(lines, line)
		}
	}
	return heading, strings.TrimSpace(strings.Join(lines, "\n"))
}

func decisionSource(repoDir string, d store.Decision) EntitySource {
	return EntitySource{ID: d.ID, Kind: "decision", State: string(d.State), Title: d.Title,
		Content: withErrata(repoDir, d.ID, readFile(filepath.Join(repoDir, "content", "decisions", d.ID+".md")))}
}

func referenceSource(repoDir string, r store.Reference) EntitySource {
	return EntitySource{ID: r.ID, Kind: "reference", State: string(r.State), Title: r.Title,
		Content: withErrata(repoDir, r.ID, readFile(filepath.Join(repoDir, "content", "references", r.ID+".md")))}
}

// withErrata appends the entity's errata (if any) to its content, so a correction
// on a concluded, immutable entity reaches the synthesis prompt AND the input
// hash (so the page re-synthesizes). The errata's own frontmatter is dropped —
// only the dated entries feed the page.
func withErrata(repoDir, id, content string) string {
	er, err := store.LoadErrata(repoDir, id)
	if err != nil {
		return content
	}
	er = strings.TrimSpace(stripFrontmatter(er))
	if er == "" {
		return content
	}
	return content + "\n\n" + er
}

// readFeatureContent concatenates the feature's existing lifecycle documents
// in spec→plan→result order.
func readFeatureContent(repoDir, id string) string {
	var b strings.Builder
	for _, name := range []string{"spec.md", "plan.md", "result.md"} {
		if c := readFile(filepath.Join(repoDir, "content", "features", id, name)); c != "" {
			b.WriteString(c)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func readFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func contentHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// pagePath is the backend path of a page's compiled markdown file.
func pagePath(repoDir string, p Page) string {
	return filepath.Join(repoDir, "content", "wiki", filepath.FromSlash(p.Rel)+".md")
}
