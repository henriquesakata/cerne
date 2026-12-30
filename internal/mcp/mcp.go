// Package mcp serves cerne's reading commands as MCP tools (F-0363), and the
// commands that record a note, a reference or a runbook (F-0530). Each tool
// runs the matching CLI command through an injected Exec (a read with --json)
// and returns its stdout untouched, so a tool's answer cannot drift from the
// command's: there is one builder, the command itself.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
)

// Exec runs one cerne command line (e.g. ["brief", "--json"]) with stdin as
// the command's standard input (a write tool's body; "" for a read) and
// returns its stdout. internal/cli provides it; the indirection keeps this
// package from importing internal/cli and lets tests inject a fake.
type Exec func(args []string, stdin string) ([]byte, error)

// ErrBadArgument is a tool argument refused at the boundary, before any
// command runs.
var ErrBadArgument = errors.New("invalid argument")

// ErrGoldenPath refuses an MCP write that would create or change a golden-path
// note (F-0530): a person may promote those to agent skills (F-0663), so a write
// with no human in the loop must not reach them. The CLI keeps writing them.
var ErrGoldenPath = errors.New("golden-path notes are not changed through MCP; a golden-path note can be promoted to an agent skill only through the CLI")

// ErrBusy refuses a call while an earlier one that timed out is still running.
var ErrBusy = errors.New("busy: an earlier call is still running; retry later")

// callTimeout bounds one tool call. 60 s is far above a normal read (the
// slowest, a first search/ask that builds the index, takes seconds) and short
// enough that a client is never stuck behind a hung clone lock. A var so
// tests can shorten it.
var callTimeout = 60 * time.Second

// gate serializes the commands (cli.Root keeps package-level state) and
// remembers when the running one outlived its caller's deadline.
type gate struct {
	sem   chan struct{}
	mu    sync.Mutex
	stuck bool
}

// run executes args under the gate, bounded by ctx and callTimeout. A command
// cannot be interrupted (Exec takes no context), so on timeout it keeps
// running in the background and holds the gate: later calls get ErrBusy at
// once until it returns.
// ponytail: an abandoned command runs to completion; pass a context through
// Exec if commands ever learn to honour cancellation.
func (g *gate) run(ctx context.Context, exec Exec, args []string, stdin string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	g.mu.Lock()
	stuck := g.stuck
	g.mu.Unlock()
	if stuck {
		return nil, ErrBusy
	}
	select {
	case g.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("%w (%v)", ErrBusy, ctx.Err())
	}
	var (
		out      []byte
		err      error
		finished bool // guarded by g.mu, set together with stuck=false
	)
	fin := make(chan struct{})
	go func() {
		defer func() {
			if p := recover(); p != nil { // a panicking command must not take the server down
				err = fmt.Errorf("%s: internal error: %v", args[0], p)
			}
			g.mu.Lock()
			g.stuck, finished = false, true
			g.mu.Unlock()
			<-g.sem
			close(fin)
		}()
		out, err = exec(args, stdin)
	}()
	select {
	case <-fin:
		return out, err
	case <-ctx.Done():
		g.mu.Lock()
		if !finished {
			g.stuck = true
		}
		g.mu.Unlock()
		return nil, fmt.Errorf("%s timed out after %v: %w", args[0], callTimeout, ctx.Err())
	}
}

// idPattern is cerne's entity id shape (prefix + at least four digits), the
// same pattern internal/store checks; anything else never reaches `show`.
const idPattern = `^[A-Z]+-\d{4,}$`

var idRe = regexp.MustCompile(idPattern)

// baseIDPattern also takes the id of a linked base (plat:N-0136): show reads
// it, and a write tool forwards it so the command's refusal names the project
// that owns it (F-0763).
const baseIDPattern = `^([a-z][a-z0-9-]*:)?[A-Z]+-\d{4,}$`

var baseIDRe = regexp.MustCompile(baseIDPattern)

// showIDPattern also takes an id of the project a promoted note came from
// (origin:N-0006), which show answers by saying whose it is (F-0791).
const showIDPattern = `^([a-z][a-z0-9-]*:)?(origin:([a-z][a-z0-9-]*:)*)?[A-Z]+-\d{4,}$`

var showIDRe = regexp.MustCompile(showIDPattern)

// baseNameRe is the name of a linked base, as the id pattern takes it.
var baseNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

type noArgs struct{}

type statusArgs struct {
	Active bool `json:"active,omitempty" jsonschema:"only active work: also counts the implemented cards waiting for acceptance instead of listing them; wins over all"`
	All    bool `json:"all,omitempty" jsonschema:"every card, done and history included, instead of the open ones and the counts"`
}

type briefArgs struct {
	All bool `json:"all,omitempty" jsonschema:"everything, history included, instead of the live entities and the counts"`
}

type gapsArgs struct {
	Days *int `json:"days,omitempty" jsonschema:"window in days, 1 to 365 (default 7)"`
}

type searchArgs struct {
	Query string `json:"query" jsonschema:"full-text query over every document"`
	Limit *int   `json:"limit,omitempty" jsonschema:"maximum number of results, 1 to 50 (default: 5 after the entries in force that open the answer; 10 with details)"`
	// Details asks for the second step (F-0720).
	Details bool   `json:"details,omitempty" jsonschema:"the whole answer as JSON: snippets, matching documents and works; ask only when the summary is not enough"`
	History bool   `json:"history,omitempty" jsonschema:"also what the project abandoned: superseded, rejected, obsolete and retired entities"`
	Base    string `json:"base,omitempty" jsonschema:"name of one linked base: search only what it has in force, without the 3-line limit; not with history"`
}

type showArgs struct {
	ID      string `json:"id" jsonschema:"entity id, e.g. F-0363, D-0001, N-0028, R-0061, RB-0001, or plat:N-0136 for a document of the linked base plat"`
	Doc     string `json:"doc,omitempty" jsonschema:"a card only: that document whole (the experience is its rework, critic findings and learnings)"`
	Details bool   `json:"details,omitempty" jsonschema:"everything as JSON, every document of a card; ask only when the text is not enough"`
}

const showDescription = "Read one entity by id, as `cerne show` prints it: its metadata and, for a card, the document of its stage. A delivered card (implemented or done) comes summarised: its Result section, its experience and a line per document. Give doc for one document whole; details returns everything as JSON, ask for it only when the text is not enough."

// showDocNames are the documents the show tool takes in doc (F-0778).
var showDocNames = []string{"spec", "plan", "result", "experience"}

func showShape(p map[string]*jsonschema.Schema) {
	p["id"].Pattern = showIDPattern
	for _, name := range showDocNames {
		p["doc"].Enum = append(p["doc"].Enum, name)
	}
}

// showArgv is the command of the show tool: the plain show, whose text the
// command chooses by the entity's kind and state; only doc and details change it.
func showArgv(in showArgs) ([]string, error) {
	if !showIDRe.MatchString(in.ID) {
		return nil, fmt.Errorf("id %q is not a cerne id (e.g. F-0363): %w", in.ID, ErrBadArgument)
	}
	args := []string{"show", in.ID}
	if in.Doc != "" {
		if !slices.Contains(showDocNames, in.Doc) {
			return nil, fmt.Errorf("doc %q is not one of %s: %w", in.Doc, strings.Join(showDocNames, ", "), ErrBadArgument)
		}
		args = append(args, "--doc", in.Doc)
	}
	if in.Details {
		args = append(args, "--json")
	}
	return args, nil
}

type contextArgs struct {
	ID     string   `json:"id,omitempty" jsonschema:"feature, epic, task or bug id, e.g. F-0363, T-0017; give it or about, never both"`
	About  []string `json:"about,omitempty" jsonschema:"before a card exists, 2 to 4 short questions: what the base knows about them"`
	File   []string `json:"file,omitempty" jsonschema:"with about, files of the project whose notes to add, each path relative to the project root or absolute"`
	Budget *int     `json:"budget,omitempty" jsonschema:"ceiling in estimated tokens, 1 to 200000 (default 8000)"`
	All    bool     `json:"all,omitempty" jsonschema:"also the notes the package leaves out: those delivered cards called noise (listed in left_out), those that wait for their file or command and, with file, those a check covers"`
}

type askArgs struct {
	Question string `json:"question" jsonschema:"natural-language question; returns the retrieved sources, no LLM call"`
}

type guideArgs struct {
	Query string `json:"query" jsonschema:"what you want to do or know about cerne, in English; returns the matching skill, help and FAQ sections"`
}

type noteNewArgs struct {
	Title      string   `json:"title" jsonschema:"the knowledge in one line"`
	Body       string   `json:"body" jsonschema:"the note in markdown: the gotcha, invariant or convention, and why"`
	Components []string `json:"components,omitempty" jsonschema:"subsystem or tool tags, e.g. gitea; a new name close to one in use is refused"`
	Facets     []string `json:"facets,omitempty" jsonschema:"closed set: infra, code, data, process, auth"`
	Informs    []string `json:"informs,omitempty" jsonschema:"ids of the entities the note informs, e.g. F-0363, D-0001"`
	Gist       string   `json:"gist,omitempty" jsonschema:"the one line (at most 160 characters) an agent needs when the note shows up: what to do or avoid"`
}

type noteSupersedeArgs struct {
	ID     string  `json:"id" jsonschema:"the active note to supersede, e.g. N-0028"`
	Reason string  `json:"reason" jsonschema:"why it no longer holds"`
	By     string  `json:"by,omitempty" jsonschema:"an existing note that replaces it; not with body"`
	Title  string  `json:"title,omitempty" jsonschema:"title of the successor body creates (default: the body's # heading, else the old title)"`
	Body   *string `json:"body,omitempty" jsonschema:"the corrected content: creates the successor, which keeps the old note's tags; with neither body nor by the note is retired"`
	Gist   string  `json:"gist,omitempty" jsonschema:"with body: the successor's one line (at most 160 characters) an agent needs when the note shows up; the old gist is not carried over"`
}

type referenceNewArgs struct {
	Title      string   `json:"title,omitempty" jsonschema:"the source's title; required unless fetch is set, which defaults it to the page's title"`
	URL        string   `json:"url" jsonschema:"the source's URL; a live reference with the same URL is refused"`
	Body       string   `json:"body,omitempty" jsonschema:"what the source says that matters to this project: a summary or the relevant excerpt; required unless fetch is set, and not allowed with it"`
	Fetch      bool     `json:"fetch,omitempty" jsonschema:"download the URL and record its text as the body (a GitHub repository's root gives its README); video URLs are refused"`
	Components []string `json:"components,omitempty" jsonschema:"subsystem or tool tags, e.g. gitea; a new name close to one in use is refused"`
	Facets     []string `json:"facets,omitempty" jsonschema:"closed set: infra, code, data, process, auth"`
	Informs    []string `json:"informs,omitempty" jsonschema:"ids of the entities the source motivated, e.g. F-0363, D-0001"`
}

type researchNewArgs struct {
	Question   string   `json:"question" jsonschema:"the research question; it is the title"`
	Body       string   `json:"body" jsonschema:"markdown with real content under three sections: Method, Findings and Gaps (pt-BR projects: Método, Achados, Lacunas); the method says the strategy you tested, if any; the gaps are what was searched for and not found, and the strategies you did not test that could change the result"`
	Sources    []string `json:"sources,omitempty" jsonschema:"R- ids of the references that moved the conclusion, e.g. R-0068; each gains this research in its informs"`
	Follows    []string `json:"follows,omitempty" jsonschema:"earlier research this one follows, each as Q-NNNN:complements, Q-NNNN:confirms or Q-NNNN:contradicts"`
	Components []string `json:"components,omitempty" jsonschema:"subsystem or tool tags, e.g. gitea; a new name close to one in use is refused"`
	Facets     []string `json:"facets,omitempty" jsonschema:"closed set: infra, code, data, process, auth"`
	Informs    []string `json:"informs,omitempty" jsonschema:"ids of the entities the research informs, e.g. F-0363, I-0016, or W-0042 for the work whose investigation it concludes"`
}

type runbookNewArgs struct {
	Body       string   `json:"body" jsonschema:"the procedure in markdown, step by step"`
	Title      string   `json:"title,omitempty" jsonschema:"the runbook's title (default: the body's # heading)"`
	Components []string `json:"components,omitempty" jsonschema:"subsystem or tool tags, e.g. gitea; a new name close to one in use is refused"`
	Facets     []string `json:"facets,omitempty" jsonschema:"closed set: infra, code, data, process, auth"`
}

// ToolNames lists the tools NewServer serves, in order: the one list a client
// config that must name its tools (Copilot's .mcp.json, F-0444) copies. A test
// keeps it equal to what the server announces.
var ToolNames = []string{"status", "brief", "next", "search", "show", "context", "ask", "guide", "tags", "gaps"}

// WriteToolNames lists the tools NewServer serves after ToolNames when writes
// are on (F-0530), in order.
var WriteToolNames = []string{"note_new", "note_supersede", "reference_new", "runbook_new", "research_new"}

// NewServer registers the tools on an MCP server named cerne: the reading
// tools, then, with write, the ones that record knowledge.
func NewServer(version string, exec Exec, write bool) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "cerne", Version: version}, nil)
	addProjectTools(s, exec, write)
	return s
}

// contextArgv is the command of the context tool: the package of one card, or
// of some questions. A value goes glued to its flag, so it never reads as one.
func contextArgv(in contextArgs) ([]string, error) {
	var args []string
	switch {
	case in.ID != "" && len(in.About) > 0, in.ID == "" && len(in.About) == 0:
		return nil, fmt.Errorf("give exactly one of id and about: %w", ErrBadArgument)
	case len(in.About) == 0 && len(in.File) > 0:
		return nil, fmt.Errorf("file only goes with about: %w", ErrBadArgument)
	case len(in.About) == 0:
		if !idRe.MatchString(in.ID) {
			return nil, fmt.Errorf("id %q is not a cerne id (e.g. T-0017): %w", in.ID, ErrBadArgument)
		}
		args = []string{"context", in.ID, "--json"}
	default:
		args = []string{"context", "--json"}
		for _, q := range in.About {
			args = append(args, "--about="+q)
		}
		for _, f := range in.File {
			args = append(args, "--file="+f)
		}
	}
	if in.Budget != nil {
		if *in.Budget < 1 || *in.Budget > 200000 {
			return nil, fmt.Errorf("budget %d is outside 1..200000: %w", *in.Budget, ErrBadArgument)
		}
		args = append(args, "--budget", strconv.Itoa(*in.Budget))
	}
	if in.All {
		args = append(args, "--all")
	}
	return args, nil
}

// addProjectTools registers the reading tools, and with write the recording
// ones, on s. A tool already there (the guide) is replaced.
func addProjectTools(s *sdk.Server, exec Exec, write bool) {
	g := &gate{sem: make(chan struct{}, 1)}
	add(s, g, exec, "status", "Open cards and open epics with their state, finished ones counted, plus the caveats (CV-) in force. all returns every card.", nil,
		func(in statusArgs) ([]string, error) {
			switch {
			case in.Active:
				return []string{"status", "--json", "--open", "--active"}, nil
			case in.All:
				return []string{"status", "--json"}, nil
			}
			return []string{"status", "--json", "--open"}, nil
		})
	add(s, g, exec, "brief", "The live project map as id, state and title per entity (open cards, decisions, runbooks, notes, caveats), no paths; done cards, references and research are counted. The cheapest map of the project. all lists everything, history included.", nil,
		func(in briefArgs) ([]string, error) {
			if in.All {
				return []string{"brief", "--json", "--all"}, nil
			}
			return []string{"brief", "--json"}, nil
		})
	add(s, g, exec, "next", "What to do next: active features grouped by their next action, plus the documentation debts lint finds.", nil,
		func(noArgs) ([]string, error) { return []string{"next", "--json"}, nil })
	add(s, g, exec, "search", "Find entities and documents by subject (full-text). What the project abandoned is left out and counted, with what replaced it; history true brings it. Answers a summary, one line per entity: up to 3 entries in force, then the best other results of any kind, then what else is in force; when that knowledge covers little of the query, the other results come first and the answer says so. Read one with show; call again with details true for snippets and the whole answer. With linked bases, each one with an answer gets its own group, ids as <base>:<id>; base searches that one alone.",
		func(p map[string]*jsonschema.Schema) {
			p["query"].MinLength = jsonschema.Ptr(1)
			p["limit"].Type, p["limit"].Types = "integer", nil
			p["limit"].Minimum, p["limit"].Maximum = jsonschema.Ptr(1.0), jsonschema.Ptr(50.0)
		},
		func(in searchArgs) ([]string, error) {
			if err := plainText("query", in.Query); err != nil {
				return nil, err
			}
			args := []string{"search", in.Query}
			if in.Details { // --details marks the query log (F-0720)
				args = append(args, "--json", "--details")
			}
			if in.History {
				args = append(args, "--history")
			}
			if in.Base != "" {
				if !baseNameRe.MatchString(in.Base) {
					return nil, fmt.Errorf("base %q is not the name of a linked base: %w", in.Base, ErrBadArgument)
				}
				args = append(args, "--base="+in.Base)
			}
			if in.Limit != nil {
				if *in.Limit < 1 || *in.Limit > 50 {
					return nil, fmt.Errorf("limit %d is outside 1..50: %w", *in.Limit, ErrBadArgument)
				}
				args = append(args, "--limit", strconv.Itoa(*in.Limit))
			}
			return args, nil
		})
	add(s, g, exec, "show", showDescription, showShape, showArgv)
	add(s, g, exec, "context", "The task package: a feature's stage document (the spec, then the plan, in development) whole with its errata, its epic, and the notes, decisions and sources that inform it (the linked notes and decisions with their body and errata, the rest as id, title and one-line gist), within a token budget. Linked bases add `linked`, one note of each, up to five. Start a task here. With about instead of id, before a card exists: the notes, decisions and runbooks in force that answer each question, up to three delivered cards like each question, titles of what else search shows, and what nothing answers.",
		func(p map[string]*jsonschema.Schema) {
			p["id"].Pattern = idPattern
			p["budget"].Type, p["budget"].Types = "integer", nil
			p["budget"].Minimum, p["budget"].Maximum = jsonschema.Ptr(1.0), jsonschema.Ptr(200000.0)
		},
		contextArgv)
	add(s, g, exec, "ask", "Retrieve the sources that answer a question, ranked, with snippets. Makes no LLM call: you answer from the sources.",
		func(p map[string]*jsonschema.Schema) { p["question"].MinLength = jsonschema.Ptr(1) },
		func(in askArgs) ([]string, error) {
			if err := plainText("question", in.Question); err != nil {
				return nil, err
			}
			return []string{"ask", in.Question, "--json"}, nil
		})
	addGuide(s, g, exec)
	add(s, g, exec, "tags", "The components in use, with how many entities of each kind carry each, plus the closed set of facets (infra, code, data, process, auth). Read it before tagging a note or a reference, and before creating a component.", nil,
		func(noArgs) ([]string, error) { return []string{"tags", "--json"}, nil })
	add(s, g, exec, "gaps", "The searches of the last days that found nothing and have not found anything since, grouped by text with how many times and when, from this machine's query log only. Search again before recording an answer with note_new.",
		func(p map[string]*jsonschema.Schema) {
			p["days"].Type, p["days"].Types = "integer", nil
			p["days"].Minimum, p["days"].Maximum = jsonschema.Ptr(1.0), jsonschema.Ptr(365.0)
		},
		func(in gapsArgs) ([]string, error) {
			args := []string{"gaps", "--json"}
			if in.Days != nil {
				if *in.Days < 1 || *in.Days > 365 {
					return nil, fmt.Errorf("days %d is outside 1..365: %w", *in.Days, ErrBadArgument)
				}
				args = append(args, "--days", strconv.Itoa(*in.Days))
			}
			return args, nil
		})
	if write {
		addWriteTools(s, g, exec)
	}
}

// addWriteTools registers the tools that record knowledge (F-0530). Each runs
// the CLI command of the same name, body on stdin, with every flag value as
// --flag=value so a value never becomes a flag. None creates or moves a
// feature, epic, task, bug or decision, and none passes --force, --file, --when
// or --no-archive: the command's refusals reach the client as they are.
func addWriteTools(s *sdk.Server, g *gate, exec Exec) {
	addWrite(s, g, exec, "note_new", false, "Record durable project knowledge (a gotcha, an invariant, a convention) as an active note, like `cerne note new` with the body on stdin. Returns the line with the created id. A live note with a similar title is refused: correct that one with note_supersede instead. Read the tags tool before creating a component.",
		func(in noteNewArgs) ([]string, string, error) {
			in.Title = strings.TrimSpace(in.Title) // checked as forwarded
			if err := plainText("title", in.Title); err != nil {
				return nil, "", err
			}
			if err := oneLine("title", in.Title, "gist", in.Gist); err != nil {
				return nil, "", err
			}
			if err := required("body", in.Body); err != nil {
				return nil, "", err
			}
			if hasGoldenPath(in.Components) {
				return nil, "", fmt.Errorf("components: %w", ErrGoldenPath)
			}
			args, err := tagFlags([]string{"note", "new", in.Title}, in.Components, in.Facets, in.Informs)
			if err != nil {
				return nil, "", err
			}
			if in.Gist != "" {
				args = append(args, "--gist="+in.Gist)
			}
			return args, in.Body, nil
		})
	addWrite(s, g, notGoldenPath(exec), "note_supersede", true, "Correct or retire an active note, like `cerne note supersede`. With body, one call creates the corrected successor and supersedes the note by it: the successor inherits the old note's facets, components, informs and when, takes its title from title, the body's # heading or the old note, and gist sets its one-line summary (the old gist is not carried over); the answer lists what the successor carries. With by, an existing note replaces it; with neither, it is retired. The old note stays as searchable history. The answer also lists the project files and live documents that still cite it: fix those citations.",
		func(in noteSupersedeArgs) ([]string, string, error) {
			// Checked as forwarded. The command trims the title too, and an
			// empty one means the body's heading: so does a blank one here.
			in.Reason, in.Title = strings.TrimSpace(in.Reason), strings.TrimSpace(in.Title)
			if !baseIDRe.MatchString(in.ID) {
				return nil, "", fmt.Errorf("id %q is not a cerne id (e.g. N-0028): %w", in.ID, ErrBadArgument)
			}
			if err := required("reason", in.Reason); err != nil {
				return nil, "", err
			}
			if err := oneLine("reason", in.Reason, "title", in.Title, "gist", in.Gist); err != nil {
				return nil, "", err
			}
			args := []string{"note", "supersede", in.ID, "--reason=" + in.Reason}
			if in.By != "" {
				if !baseIDRe.MatchString(in.By) {
					return nil, "", fmt.Errorf("by %q is not a cerne id (e.g. N-0029): %w", in.By, ErrBadArgument)
				}
				args = append(args, "--by="+in.By)
			}
			if in.Title != "" {
				args = append(args, "--title="+in.Title)
			}
			if in.Gist != "" {
				args = append(args, "--gist="+in.Gist)
			}
			var body string
			if in.Body != nil {
				if err := required("body", *in.Body); err != nil { // a blank body would retire the note instead
					return nil, "", err
				}
				if err := derivedTitleOneLine(in.Title, *in.Body); err != nil {
					return nil, "", err
				}
				body = *in.Body
			}
			return args, body, nil
		})
	addWrite(s, g, exec, "reference_new", false, "Register an external source (article, doc, spec) as a reference with its URL and what it says that matters here, like `cerne reference new`; search and ask then cite it. With fetch, the cerne downloads the page (or a GitHub repository's README) and records its text, and its title when none is given, so send no body; a video URL is refused (register a video from a transcript as the body). Returns the line with the created id. Read the tags tool before creating a component.",
		func(in referenceNewArgs) ([]string, string, error) {
			in.Title, in.URL = strings.TrimSpace(in.Title), strings.TrimSpace(in.URL) // checked as forwarded
			if in.Title != "" || !in.Fetch {                                          // with fetch, no title means the page's
				if err := plainText("title", in.Title); err != nil {
					return nil, "", err
				}
			}
			if err := required("url", in.URL); err != nil {
				return nil, "", err
			}
			if err := oneLine("title", in.Title, "url", in.URL); err != nil {
				return nil, "", err
			}
			if !in.Fetch { // with fetch the command refuses a body itself
				if err := required("body", in.Body); err != nil {
					return nil, "", err
				}
			}
			// Only notes and runbooks load as skills today; one rule for every
			// tool keeps a later loader from meeting an MCP-written golden-path.
			if hasGoldenPath(in.Components) {
				return nil, "", fmt.Errorf("components: %w", ErrGoldenPath)
			}
			args := []string{"reference", "new"}
			if in.Title != "" {
				args = append(args, in.Title)
			}
			if in.Fetch {
				args = append(args, "--fetch")
			}
			args, err := tagFlags(append(args, "--url="+in.URL), in.Components, in.Facets, in.Informs)
			return args, in.Body, err
		})
	addWrite(s, g, exec, "runbook_new", false, "Create an active runbook (an operational procedure) from its body, like `cerne runbook new`. Without title, the body must open with a # heading. Returns the line with the created id. Read the tags tool before creating a component.",
		runbookNewCommand)
	addWrite(s, g, exec, "research_new", false, "Record a research (F-0548) like `cerne research new`, the body on stdin: the question, how it was searched, what it found and what it looked for and did not find. Look for earlier ones first with search or `cerne research list`; link the sources with sources (references) and an earlier research with follows. The body is refused without real content under the three sections. A similar question is only a warning. Returns the line with the created id. Read the tags tool before creating a component.",
		func(in researchNewArgs) ([]string, string, error) {
			in.Question = strings.TrimSpace(in.Question) // checked as forwarded
			if err := plainText("question", in.Question); err != nil {
				return nil, "", err
			}
			if err := oneLine("question", in.Question); err != nil {
				return nil, "", err
			}
			if err := required("body", in.Body); err != nil {
				return nil, "", err
			}
			if hasGoldenPath(in.Components) {
				return nil, "", fmt.Errorf("components: %w", ErrGoldenPath)
			}
			args, err := csvFlag([]string{"research", "new", in.Question}, "sources", in.Sources)
			if err != nil {
				return nil, "", err
			}
			for _, f := range in.Follows { // repeatable: one --follows= each
				if strings.TrimSpace(f) == "" || strings.Contains(f, ",") || strings.HasPrefix(strings.TrimSpace(f), "-") {
					return nil, "", fmt.Errorf("follows item %q must be Q-NNNN:<relation>, without a comma and not start with \"-\": %w", f, ErrBadArgument)
				}
				args = append(args, "--follows="+strings.TrimSpace(f))
			}
			args, err = tagFlags(args, in.Components, in.Facets, in.Informs)
			return args, in.Body, err
		})
}

// notGoldenPath wraps note_supersede's Exec (F-0530): it reads the note with
// `show <id> --json` and refuses one that carries golden-path before running
// the write, both under the one gate slot of the call. args is note_supersede's
// argv, ["note", "supersede", <id>, ...]. A show that fails or that cannot be
// read refuses too.
// ponytail: a CLI retag to golden-path between the read and the write is not
// seen; move the check into the command's critical section if that ever matters.
func notGoldenPath(exec Exec) Exec {
	return func(args []string, stdin string) ([]byte, error) {
		id := args[2]
		// --no-read-log: this read is cerne's check, not the agent's (F-0602).
		out, err := exec([]string{"show", id, "--json", "--no-read-log"}, "")
		if err != nil {
			return nil, err
		}
		var shown struct {
			Kind   string `json:"kind"`
			Entity *struct {
				Components []string `json:"components"`
			} `json:"entity"`
		}
		if err := json.Unmarshal(out, &shown); err != nil {
			return nil, fmt.Errorf("note %s: cannot read its components: %w", id, err)
		}
		if shown.Kind != "note" || shown.Entity == nil { // fail closed: only a note read whole goes on
			return nil, fmt.Errorf("%s did not read as a note (kind %q): %w", id, shown.Kind, ErrBadArgument)
		}
		if slices.Contains(shown.Entity.Components, domain.GoldenPathComponent) {
			return nil, fmt.Errorf("%s: %w", id, ErrGoldenPath)
		}
		return exec(args, stdin)
	}
}

// runbookNewCommand maps runbook_new onto cerne runbook new and its stdin.
func runbookNewCommand(in runbookNewArgs) ([]string, string, error) {
	in.Title = strings.TrimSpace(in.Title) // checked as forwarded; a blank one means the body's heading
	if err := required("body", in.Body); err != nil {
		return nil, "", err
	}
	if hasGoldenPath(in.Components) {
		return nil, "", fmt.Errorf("components: %w", ErrGoldenPath)
	}
	args := []string{"runbook", "new"}
	if err := derivedTitleOneLine(in.Title, in.Body); err != nil {
		return nil, "", err
	}
	if in.Title != "" {
		if err := plainText("title", in.Title); err != nil {
			return nil, "", err
		}
		if err := oneLine("title", in.Title); err != nil {
			return nil, "", err
		}
		args = append(args, in.Title)
	}
	args, err := tagFlags(args, in.Components, in.Facets, nil)
	return args, in.Body, err
}

// tagFlags appends the --component, --facet and --informs lists, each joined
// by commas; an item must be non-blank, comma-free and not start with "-".
func tagFlags(args []string, components, facets, informs []string) ([]string, error) {
	for _, l := range []struct {
		flag  string
		items []string
	}{{"component", components}, {"facet", facets}, {"informs", informs}} {
		var err error
		if args, err = csvFlag(args, l.flag, l.items); err != nil {
			return nil, err
		}
	}
	return args, nil
}

// csvFlag appends --flag=a,b for a non-empty list; each item must be
// non-blank, comma-free and not start with "-".
func csvFlag(args []string, flag string, items []string) ([]string, error) {
	if len(items) == 0 {
		return args, nil
	}
	for _, it := range items {
		if strings.TrimSpace(it) == "" || strings.Contains(it, ",") || strings.HasPrefix(strings.TrimSpace(it), "-") {
			return nil, fmt.Errorf("%s item %q must be non-blank, without a comma and not start with \"-\": %w", flag, it, ErrBadArgument)
		}
	}
	return append(args, "--"+flag+"="+strings.Join(trimmed(items), ",")), nil
}

// trimmed is a list as the command reads it: each item trimmed (splitInforms).
func trimmed(items []string) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = strings.TrimSpace(it)
	}
	return out
}

// hasGoldenPath reports whether components, normalized exactly as the command
// normalizes them (each item trimmed, then domain.NormalizeComponents), carry
// golden-path: checking the raw items let "golden-path " pass as golden-path-.
func hasGoldenPath(components []string) bool {
	return slices.Contains(domain.NormalizeComponents(trimmed(components)), domain.GoldenPathComponent)
}

// noProjectInstructions reach the model at initialize when cerne mcp runs
// outside a cerne project (F-0456).
const noProjectInstructions = "cerne keeps a project's living documentation (features and their lifecycle, decisions, notes) " +
	"as structured data for AI coding agents. This folder is not a cerne project (no .cernerc), so only the guide tool " +
	"is served: ask it how to use cerne. Running `cerne init` in the project root starts a cerne project; " +
	"restart this MCP server afterwards to get the project tools."

// NewGuideServer is the server for a folder that is not a cerne project
// (F-0456): only the offline guide tool, plus instructions saying how to start
// a project. It runs where the project tools could only fail.
func NewGuideServer(version string, exec Exec) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "cerne", Version: version}, &sdk.ServerOptions{Instructions: noProjectInstructions})
	addGuide(s, &gate{sem: make(chan struct{}, 1)}, exec)
	return s
}

// rootsInstructions reach the model at initialize, before the roots are asked:
// one text for both outcomes of NewRootsServer.
const rootsInstructions = "cerne keeps a project's living documentation (features and their lifecycle, decisions, notes) " +
	"as structured data for AI coding agents. The project tools are served for the workspace folder that is a cerne project " +
	"(it has a .cernerc); when none is, only the guide tool is served: ask it how to use cerne. " +
	"Running `cerne init` in the project root starts a cerne project; restart this MCP server afterwards to get the project tools."

// NewRootsServer is the server a plugin starts in its own folder (F-0626): it
// is born serving only the guide, which also makes it announce the tools
// capability. On the first tools/list or tools/call it asks the client for its
// roots (roots/list) and hands their URIs to serve; when serve returns an Exec,
// the project tools join the guide on that Exec. A client with no roots, or no
// root serve accepts, keeps the guide alone, without error.
//
// ponytail: the first resolution holds for the session; a roots/list_changed
// is ignored (restart the server after changing the workspace).
func NewRootsServer(version string, guideExec Exec, write bool, serve func(roots []string) (Exec, bool)) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "cerne", Version: version}, &sdk.ServerOptions{Instructions: rootsInstructions})
	addGuide(s, &gate{sem: make(chan struct{}, 1)}, guideExec)
	var once sync.Once
	s.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if method == "tools/list" || method == "tools/call" {
				once.Do(func() {
					ss, ok := req.GetSession().(*sdk.ServerSession)
					if !ok {
						return
					}
					res, err := ss.ListRoots(ctx, nil)
					if err != nil {
						return // a client without roots (or one on protocol 2026-07-28, which forbids it mid-request): the guide only
					}
					var uris []string
					for _, r := range res.Roots {
						uris = append(uris, r.URI)
					}
					if exec, ok := serve(uris); ok {
						addProjectTools(s, exec, write)
					}
				})
			}
			return next(ctx, method, req)
		}
	})
	return s
}

func addGuide(s *sdk.Server, g *gate, exec Exec) {
	add(s, g, exec, "guide", "Ask how to use cerne itself: returns up to 3 sections (title, source, text) from the skill, the command help and a FAQ, with the exact command. Offline, no LLM call.",
		func(p map[string]*jsonschema.Schema) { p["query"].MinLength = jsonschema.Ptr(1) },
		func(in guideArgs) ([]string, error) {
			if err := plainText("query", in.Query); err != nil {
				return nil, err
			}
			return []string{"guide", "--json", in.Query}, nil
		})
}

// required refuses a blank value.
func required(field, v string) error {
	if strings.TrimSpace(v) == "" {
		return fmt.Errorf("%s is empty: %w", field, ErrBadArgument)
	}
	return nil
}

// oneLine refuses a line break or any other control character in the one-line
// fields of a write, given as name, value pairs (F-0530): a title, reason, gist
// or URL with one would inject lines into CONTEXT.md or the commit message.
func oneLine(pairs ...string) error {
	for p := 0; p+1 < len(pairs); p += 2 {
		for i, r := range pairs[p+1] {
			if unicode.IsControl(r) {
				return fmt.Errorf("%s has the control character %U at byte %d: it must be one line: %w", pairs[p], r, i, ErrBadArgument)
			}
		}
	}
	return nil
}

// derivedTitleOneLine runs oneLine on the title the command derives from the
// body's "# " heading (doccheck.BodyTitle, the commands' own reader) when no
// title is given: it is stored like an explicit one. title must arrive
// trimmed, since the command trims it before choosing the heading.
func derivedTitleOneLine(title, body string) error {
	if title != "" {
		return nil
	}
	return oneLine("title (the body's # heading)", doccheck.BodyTitle([]byte(body)))
}

// plainText refuses a blank value or one that cobra would parse as a flag.
func plainText(field, v string) error {
	if err := required(field, v); err != nil {
		return err
	}
	if strings.HasPrefix(v, "-") {
		return fmt.Errorf("%s %q starts with \"-\": %w", field, v, ErrBadArgument)
	}
	return nil
}

// add registers one read-only tool whose handler turns the typed input into a
// command line and returns the command's stdout as text.
// shape, when set, adds the boundary rules to the schema inferred from In, so
// the client sees them; argv still enforces them.
func add[In any](s *sdk.Server, g *gate, exec Exec, name, desc string, shape func(props map[string]*jsonschema.Schema), argv func(In) ([]string, error)) {
	register(s, g, exec, &sdk.ToolAnnotations{ReadOnlyHint: true}, name, desc, shape, func(in In) ([]string, string, error) {
		args, err := argv(in)
		return args, "", err
	})
}

// addWrite registers one tool that writes the backend (F-0530); argv also
// returns the command's stdin. destructive marks a tool that takes a live entity
// out of the current state (note_supersede), even though it stays as history;
// the others only add. Its schema carries the boundary rules of writeShape.
func addWrite[In any](s *sdk.Server, g *gate, exec Exec, name string, destructive bool, desc string, argv func(In) ([]string, string, error)) {
	register(s, g, exec, &sdk.ToolAnnotations{DestructiveHint: jsonschema.Ptr(destructive)}, name, desc, writeShape, argv)
}

// writeShape publishes the write tools' boundary rules: required texts are
// non-empty, ids follow cerne's pattern, list items carry no comma nor a
// leading "-".
func writeShape(p map[string]*jsonschema.Schema) {
	for name, s := range p {
		switch name {
		case "title", "body", "url", "reason":
			s.MinLength = jsonschema.Ptr(1)
			if name == "body" { // noteSupersedeArgs.Body is a pointer: absent, not null
				s.Type, s.Types = "string", nil
			}
		case "id", "by":
			s.Pattern = baseIDPattern
		case "components", "facets", "informs":
			if s.Items != nil {
				s.Items.Pattern = `^[^,\-][^,]*$`
			}
		}
	}
}

// register adds one tool whose handler turns the typed input into a command
// line and its stdin, and returns the command's stdout as text.
func register[In any](s *sdk.Server, g *gate, exec Exec, ann *sdk.ToolAnnotations, name, desc string, shape func(props map[string]*jsonschema.Schema), argv func(In) ([]string, string, error)) {
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		panic(fmt.Sprintf("tool %s: %v", name, err)) // a programming error in the In type
	}
	if shape != nil {
		shape(schema.Properties)
	}
	tool := &sdk.Tool{Name: name, Description: desc, InputSchema: schema, Annotations: ann}
	sdk.AddTool(s, tool, func(ctx context.Context, _ *sdk.CallToolRequest, in In) (*sdk.CallToolResult, any, error) {
		args, stdin, err := argv(in)
		if err != nil {
			return nil, nil, err
		}
		out, err := g.run(ctx, exec, args, stdin)
		if err != nil {
			return nil, nil, err
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(out)}}}, nil, nil
	})
}
