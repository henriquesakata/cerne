// Package ask assembles the deterministic half of `cerne ask`: it retrieves
// state-tagged context (compiled wiki + the FTS index) and renders the prompt.
// The answer itself comes from the host agent (delegation) or a Provider.
package ask

import (
	"github.com/henriquesakata/cerne/internal/promptdata"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/wiki"
)

// Snippet is one retrieved piece of context. State travels with every snippet
// so the answer can never present a superseded source as current. The json tags
// back `cerne ask --json`, which emits the retrieved sources structured.
type Snippet struct {
	Source string `json:"source"`          // entity ID, or "wiki:<rel>" for a compiled page
	Kind   string `json:"kind"`            // feature | decision | reference | wiki
	State  string `json:"state"`           // lifecycle state; "current" for wiki pages
	Title  string `json:"title,omitempty"` // entity title; empty for wiki pages
	URL    string `json:"url,omitempty"`   // source URL for external references; empty otherwise
	// Doc is "experience" when the source is a delivered card's experience
	// document (F-0697), cited as <Source>/experience; empty otherwise.
	Doc  string `json:"doc,omitempty"`
	Text string `json:"text"`
	// Historical marks a source that records the past rather than the present:
	// any terminal-state entity, and delivered-feature prose (spec/plan/result
	// describe the world at implementation time, not the current state).
	Historical bool `json:"historical,omitempty"`
	// Passages are the whole windows Text is made of, when the source was
	// retrieved by passage (F-0532); empty on the plain snippet path.
	Passages []Passage `json:"passages,omitempty"`
}

// Passage is one delivered window of a source: its text, where it starts in
// the document (in words) and how it was found.
type Passage struct {
	Text  string `json:"text"`
	Pos   int    `json:"pos"`
	Match string `json:"match"` // keyword
}

// passageGap joins the windows of one source in Snippet.Text.
const passageGap = "\n[…]\n"

// RetrieveOptions turns on the F-0532 retrieval of Retrieve; the zero value is
// the plain Retrieve.
type RetrieveOptions struct {
	Passages bool // deliver whole passages instead of the 12-token snippet
	// Embed, when set, also orders by embedding similarity (fused with the
	// keyword order) with Model's vectors cached at VecPath, completed within
	// Budget; a failure falls back to keyword only with one line on Warn.
	Embed   index.EmbedFunc
	Model   string
	VecPath string
	Budget  time.Duration
	Warn    io.Writer
	// Now is the clock --warm measures each batch's speed with (nil:
	// time.Now); tests pass a fake one so the sizing never reads real time.
	Now func() time.Time
}

var terminalStates = map[string]bool{"superseded": true, "rejected": true, "obsolete": true, "retired": true}

// delivered reports a feature already built, accepted (done) or still waiting
// for the accept (implemented).
func delivered(kind, state string) bool {
	return kind == "feature" && (state == string(domain.StateImplemented) || state == string(domain.StateDone))
}

// historical reports whether a (kind, state) pair is a historical record: every
// terminal state, plus delivered-feature prose — a spec/plan/result is a
// snapshot of its implementation moment, never an authority on the present.
func historical(kind, state string) bool {
	return terminalStates[state] || delivered(kind, state)
}

// vigencyTier ranks a source by how authoritative it is on the present, so a
// strong BM25 match on old prose never outranks a live decision/runbook/note:
// 0 = live non-feature entities, 1 = live features, 2 = delivered-feature
// prose, 3 = terminal states (present only with --history).
func vigencyTier(kind, state string) int {
	switch {
	case terminalStates[state]:
		return 3
	case delivered(kind, state):
		return 2
	case kind == "feature":
		return 1
	default:
		return 0
	}
}

// Retrieve gathers context for the query: the FTS index hits (current-first;
// terminal entities only when history is true) plus the compiled wiki pages
// relevant to the hits — the project page (when present), the decisions page
// when any hit is a decision, the references page when any hit is a reference,
// and the module pages of the feature hits. Every snippet carries its state.
func Retrieve(repoDir, dbPath, query string, history bool, limit int) ([]Snippet, error) {
	return RetrieveWith(repoDir, dbPath, query, history, limit, RetrieveOptions{})
}

// RetrieveWith is Retrieve with the options of F-0532.
func RetrieveWith(repoDir, dbPath, query string, history bool, limit int, opts RetrieveOptions) ([]Snippet, error) {
	// One source per entity, ranked by keyword coverage (F-0367): the same
	// retrieval as `cerne search`'s broadened path.
	var sem []index.VectorHit
	semantic := false
	if opts.Passages && opts.Embed != nil {
		sem, semantic = semanticHits(dbPath, query, opts)
	}
	rank := limit
	if semantic {
		rank = max(limit, semanticPool) // the fusion needs a deeper keyword list
	}
	hits, err := index.RankEntities(dbPath, query, rank)
	if err != nil {
		return nil, err
	}
	inKeyword := map[string]bool{}
	for _, h := range hits {
		inKeyword[h.EntityID] = true
	}
	if semantic {
		if hits, inKeyword, err = fuseEntities(dbPath, hits, sem, limit); err != nil {
			return nil, err
		}
	}

	var entitySnips []Snippet
	modules := map[string]bool{}
	var sawDecision, sawReference bool
	for _, h := range hits {
		if !history && terminalStates[h.State] {
			continue
		}
		snip := Snippet{Source: h.EntityID, Kind: h.Kind, State: h.State, Title: h.Title, Text: h.Snippet, Historical: historical(h.Kind, h.State)}
		if h.Doc == "experience" {
			snip.Doc = h.Doc
		}
		switch h.Kind {
		case "feature":
			if f, err := store.LoadFeature(repoDir, h.EntityID); err == nil && f.Module != "" {
				modules[f.Module] = true
			}
		case "decision":
			sawDecision = true
		case "reference":
			sawReference = true
			// External references carry their source URL so the answer can cite it.
			if r, err := store.LoadReference(repoDir, h.EntityID); err == nil && r.External {
				snip.URL = r.URL
			}
		}
		if opts.Passages {
			if ps, err := entityPassages(dbPath, h.EntityID, query, inKeyword[h.EntityID], sem, semantic); err == nil && len(ps) > 0 {
				snip.Passages = ps
				snip.Text = joinPassages(ps)
			}
		}
		entitySnips = append(entitySnips, snip)
	}

	// Precedence by vigency (stable, so the coverage/BM25 order survives inside each tier):
	// the present must outrank the past regardless of match strength, and a
	// later Trim then drops historical prose before live sources.
	sort.SliceStable(entitySnips, func(i, j int) bool {
		return vigencyTier(entitySnips[i].Kind, entitySnips[i].State) < vigencyTier(entitySnips[j].Kind, entitySnips[j].State)
	})

	// Wiki context first (high-level synthesis), then the entity hits. Order
	// among wiki pages: project (when present), decisions, references, modules.
	// The lessons page of a component the question names comes before them all
	// (F-0752); one only found by its words stays among the hits.
	rels := append(namedLessons(repoDir, query), "project")
	entitySnips = slices.DeleteFunc(entitySnips, func(s Snippet) bool { return slices.Contains(rels, strings.TrimPrefix(s.Source, "wiki:")) })
	if sawDecision {
		rels = append(rels, "decisions")
	}
	if sawReference {
		rels = append(rels, "references")
	}
	mods := make([]string, 0, len(modules))
	for m := range modules {
		mods = append(mods, m)
	}
	sort.Strings(mods)
	for _, m := range mods {
		rels = append(rels, "modules/"+m)
	}
	return append(readWiki(repoDir, rels), entitySnips...), nil
}

// namedLessons is the lessons pages, "lessons/<component>", whose component is
// a word of the question.
func namedLessons(repoDir, query string) (rels []string) {
	words := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' })
	for _, rel := range lessonsPages(repoDir) {
		name := strings.TrimPrefix(rel, "lessons/")
		if slices.Contains(words, name) || strings.Contains(name, "-") && strings.Contains(" "+strings.Join(words, " ")+" ", " "+strings.ReplaceAll(name, "-", " ")+" ") {
			rels = append(rels, rel)
		}
	}
	return rels
}

// lessonsPages is the rel of every lessons page.
func lessonsPages(repoDir string) (rels []string) {
	files, _ := filepath.Glob(filepath.Join(repoDir, "content", "wiki", "lessons", "*.md"))
	for _, f := range files {
		rels = append(rels, "lessons/"+strings.TrimSuffix(filepath.Base(f), ".md"))
	}
	return rels
}

// maxPassages is the cap of windows delivered per entity.
const maxPassages = 3

func joinPassages(ps []Passage) string {
	texts := make([]string, len(ps))
	for i, p := range ps {
		texts[i] = p.Text
	}
	return strings.Join(texts, passageGap)
}

// ReadWikiPage loads a compiled page body (rel without extension, e.g.
// "project" or "modules/finance"), stripping its provenance frontmatter. ok is
// false when the page does not exist. Exported so the server can serve the same
// pages the ask retrieval reads.
func ReadWikiPage(repoDir, rel string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(repoDir, "content", "wiki", filepath.FromSlash(rel)+".md"))
	if err != nil {
		return "", false
	}
	return stripFrontmatter(string(data)), true
}

// readWiki loads the compiled pages among rels (without extension, e.g.
// "project" or "modules/finance") as state-tagged Snippets for the prompt. A
// page with no source left is not delivered: it describes what is gone, and
// the next compile removes it (F-0716).
func readWiki(repoDir string, rels []string) []Snippet {
	var snips []Snippet
	for _, rel := range rels {
		if body, ok := ReadWikiPage(repoDir, rel); ok {
			snips = append(snips, Snippet{Source: "wiki:" + rel, Kind: "wiki", State: "current", Text: body})
		}
	}
	if len(snips) == 0 {
		return nil
	}
	live, err := LiveWikiPages(repoDir)
	if err != nil { // fail open: the page is an extra, never a reason to lose the answer
		return snips
	}
	return slices.DeleteFunc(snips, func(s Snippet) bool { return !live[strings.TrimPrefix(s.Source, "wiki:")] })
}

// LiveWikiPages names the wiki pages (rel, without extension) that have at
// least one source: the same rule as compile.Pages, which this package cannot
// import (compile sits above app, app above ask). A test in compile holds the
// two together.
func LiveWikiPages(repoDir string) (map[string]bool, error) {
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
	live := map[string]bool{}
	for _, rel := range lessonsPages(repoDir) { // a person accepted it: no source takes it out (F-0752)
		live[rel] = true
	}
	for _, f := range features {
		switch {
		case !wiki.SourceState(f.State):
		case len(proj.Modules) == 0:
			live["project"] = true
		case slices.Contains(proj.Modules, f.Module):
			live["modules/"+f.Module] = true
		}
	}
	for _, d := range decisions {
		if d.State == domain.DecisionActive {
			live["decisions"] = true
		}
	}
	for _, r := range references {
		if r.State == domain.ReferenceCurrent {
			live["references"] = true
		}
	}
	return live, nil
}

// stripFrontmatter removes a leading "---" block so the synthesis body alone
// reaches the prompt.
func stripFrontmatter(s string) string {
	if !strings.HasPrefix(strings.TrimLeft(s, " \t\n"), "---") {
		return s
	}
	lines := strings.Split(s, "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == "---" {
			start = i
			break
		}
	}
	for i := start + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return strings.TrimLeft(strings.Join(lines[i+1:], "\n"), "\n")
		}
	}
	return s
}

// OneShotRule opens a prompt answered by a one-shot provider: every isolated
// mode runs with NO tools, so the model must not announce or write one (B-0009).
// Delegation prompts never carry it — the host agent does have tools.
const OneShotRule = "This answer has NO tools: you cannot read files, run commands or browse. " +
	"Answer only from the cerne sources below, citing their ids. " +
	"If the question asks you to read a file, run something or fetch a URL, say so in one line (in the answer's language) and still answer the rest from the sources. " +
	"Never write a tool call as text.\n\n"

// BuildAskPrompt renders the question plus every state-tagged source. When
// preamble is true it also emits the instruction to cite sources and respect
// each source's state; callers that drive their own synthesis (the host agent
// via `ask --no-preamble`) can drop it to save tokens.
func BuildAskPrompt(l doclang.Lang, query string, snippets []Snippet, preamble bool) string {
	var b strings.Builder
	b.WriteString("Question: " + query + "\n\n")
	// F-0623: the data line is protection, not scaffolding — it stays with
	// --no-preamble, like the language line below.
	b.WriteString(promptdata.DataLine + "\n\n")
	if preamble {
		b.WriteString("Answer using only the sources below and cite them (IDs/pages). ")
		b.WriteString("Respect the state of each source: do not treat something superseded/rejected/obsolete as current. ")
		b.WriteString("Sources marked as a historical record describe the state at the time they were written; ")
		b.WriteString("for the current state, active decisions/runbooks/notes and the wiki pages take precedence.\n\n")
	}
	for _, s := range snippets {
		header := "## " + s.Source
		if s.Doc != "" {
			header += "/" + s.Doc
		}
		if s.Title != "" {
			header += " — " + s.Title
		}
		header += " (" + s.Kind + ", " + s.State
		if s.Historical {
			header += " — historical record"
		}
		if s.URL != "" {
			header += ", external reference: " + s.URL
		}
		b.WriteString(header + ")\n")
		b.WriteString(promptdata.Wrap(s.Kind, s.Source, strings.TrimSpace(s.Text)) + "\n\n")
	}
	// The language line stays without the preamble: it is not scaffolding, it
	// is what the host agent's answer is written in.
	b.WriteString(doclang.Reply(l))
	return b.String()
}

// Trim caps retrieved context for token budget: it keeps at most maxSources
// snippets (0 = all; order preserved, so the high-level wiki pages survive
// first) and truncates each snippet's Text to maxSnippetRunes runes (0 = full),
// appending an ellipsis when it cuts. It returns a new slice and does not mutate
// the input.
func Trim(snippets []Snippet, maxSources, maxSnippetRunes int) []Snippet {
	if maxSources > 0 && len(snippets) > maxSources {
		snippets = snippets[:maxSources]
	}
	out := make([]Snippet, len(snippets))
	for i, s := range snippets {
		if maxSnippetRunes > 0 && len(s.Passages) > 0 {
			// Cut each window, not the joined text.
			s.Passages = slices.Clone(s.Passages)
			for j := range s.Passages {
				s.Passages[j].Text = cutRunes(s.Passages[j].Text, maxSnippetRunes)
			}
			s.Text = joinPassages(s.Passages)
		} else if maxSnippetRunes > 0 {
			if r := []rune(s.Text); len(r) > maxSnippetRunes {
				s.Text = strings.TrimRight(string(r[:maxSnippetRunes]), " ") + "…"
			}
		}
		out[i] = s
	}
	return out
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimRight(string(r[:n]), " ") + "…"
	}
	return s
}
