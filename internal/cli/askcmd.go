package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/ask"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// askOpts groups the ask flags that shape retrieval and output, so runAsk keeps
// a short signature as the set grows.
type askOpts struct {
	history    bool
	noPreamble bool
	asJSON     bool
	maxSources int
	maxSnippet int
	warm       bool
}

// The refusals of `cerne ask --warm` (F-0533): both keys are the project
// owner's (HumanOnly), so the command never turns the search on itself.
var (
	errWarmSemanticOff = errors.New("ask.semantic is off for this project: only the project owner turns semantic search on (cerne settings set ask.semantic true --scope project)")
	errWarmNoModel     = errors.New("ask.embed_model is not set: only the project owner chooses the embedding model (cerne settings set ask.embed_model <model> --scope project)")
)

func newAskCmd() *cobra.Command {
	var dir string
	var opts askOpts
	cmd := &cobra.Command{
		Use:   "ask <question>",
		Short: "Q&A over current state, diving into history (LLM layer)",
		Long: "Assembles the context (wiki + FTS index), current-first, each source tagged by " +
			"state. With no llm.mode set, the model is the subscription CLI found on PATH, and " +
			"delegation when there is none. In delegation mode it prints the assembled prompt for the " +
			"host agent to answer inline; in the other modes it prints the answer and says on stderr " +
			"which model answered and the tokens. ask.model (cerne settings, owner only) chooses the " +
			"model of ask alone. Use --history to include superseded/obsolete entities (tagged). " +
			"To save tokens: --max-sources N (limits the number of sources), --max-snippet N (truncates each " +
			"snippet), --no-preamble (omits the answer instruction), --json (emits just the sources, structured). " +
			"With semantic search on, --warm takes no question and embeds every passage still without a vector, " +
			"in batches sized by the measured speed to last about the ask budget, with one progress line each, so a slow machine fills the cache in one run; " +
			"interrupted, it keeps what it stored and the next --warm resumes.",
		Args: func(cmd *cobra.Command, args []string) error {
			if opts.warm {
				if len(args) > 0 {
					return fmt.Errorf("--warm takes no question")
				}
				return nil
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) == 1 {
				query = args[0]
			}
			return runAsk(cmd, dir, query, opts)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().BoolVar(&opts.history, "history", false, "include superseded/rejected/obsolete entities (state-tagged)")
	cmd.Flags().IntVar(&opts.maxSources, "max-sources", 0, "limit of sources in the context (0 = all)")
	cmd.Flags().IntVar(&opts.maxSnippet, "max-snippet", 0, "limit of characters per snippet (0 = whole)")
	cmd.Flags().BoolVar(&opts.noPreamble, "no-preamble", false, "omit the answer instruction (saves tokens)")
	cmd.Flags().BoolVar(&opts.asJSON, "json", false, "emit just the retrieved sources, in JSON")
	cmd.Flags().BoolVar(&opts.warm, "warm", false, "embed every passage still without a vector now, with no question (semantic search on)")
	for _, f := range []string{"json", "history", "no-preamble", "max-sources", "max-snippet"} {
		cmd.MarkFlagsMutuallyExclusive("warm", f) // they shape an answer --warm never prints
	}
	return cmd
}

// askJSON is the --json shape of an ask.
type askJSON struct {
	Sources       []ask.Snippet   `json:"sources"`
	Ideas         *app.IdeaNotice `json:"ideas,omitempty"` // F-0809: ideas on the subject, never among the sources
	IndexSyncedAt *string         `json:"index_synced_at"`
}

func runAsk(cmd *cobra.Command, dir, query string, opts askOpts) error {
	query = strings.TrimSpace(query)
	if query == "" && !opts.warm {
		return fmt.Errorf("the question cannot be empty")
	}
	// Offline by design, like search: reads the cached clone and local index.
	ctx, err := resolvePaths(dir)
	if err != nil {
		return err
	}
	dbPath, err := project.IndexPath(ctx.cfg.ProjectID)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	building := out
	if opts.asJSON {
		building = io.Discard // --json keeps stdout pure JSON
	}
	if err := ensureIndex(building, ctx.repoDir, dbPath); err != nil {
		return err
	}
	if opts.warm {
		return runAskWarm(cmd, ctx.projDir, ctx.cfg.ProjectID, dbPath)
	}
	synced := indexSyncedAt(dbPath, ctx.repoDir)
	if !opts.asJSON {
		noteIndexAge(cmd.ErrOrStderr(), ctx.cfg.Backend, synced)
	}
	snippets, err := ask.RetrieveWith(ctx.repoDir, dbPath, query, opts.history, 10, app.AskRetrieveOptions(ctx.projDir, ctx.cfg.ProjectID, cmd.ErrOrStderr()))
	if err != nil {
		return err
	}
	snippets = ask.Trim(snippets, opts.maxSources, opts.maxSnippet)
	top := make([]string, 0, 3)
	for i := 0; i < len(snippets) && i < 3; i++ {
		top = append(top, snippets[i].Source)
	}
	recordQuery(cmd, ctx.repoDir, "ask", query, len(snippets), top)
	recordAnsweredNotes(cmd, ctx.repoDir, snippets[:len(top)])
	ideas := app.RelatedIdeas(ctx.projDir, ctx.repoDir, query)
	defer printIdeaNotice(out, opts.asJSON, ideas)

	// --json: emit the retrieved sources structured, with no LLM call — the
	// caller wants the context, not a synthesized answer.
	if opts.asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(askJSON{snippets, ideas, syncedAtJSON(synced)})
	}

	prompt := ask.BuildAskPrompt(store.DocsLanguage(ctx.repoDir), query, snippets, !opts.noPreamble)
	// A provider mode calls the model and prints the answer. Delegation
	// (default) prints the assembled prompt for the host agent to answer inline.
	if llm.ResolveMode(ctx.cfg.LLM.Mode) != llm.ModeDelegation {
		return answerAsk(cmd, ctx, prompt)
	}
	fmt.Fprint(out, prompt)
	return nil
}

// recordAnsweredNotes counts as read the notes among the sources an ask prints
// or answers from, --json too: the MCP ask tool runs with it (F-0824).
func recordAnsweredNotes(cmd *cobra.Command, repoDir string, sources []ask.Snippet) {
	for _, s := range sources {
		if s.Kind == "note" {
			recordNoteUse(cmd, repoDir, s.Source)
		}
	}
}

// answerAsk asks the model and prints its answer on stdout, then what it spent
// on stderr and in the answer log (F-0828).
func answerAsk(cmd *cobra.Command, ctx projCtx, prompt string) error {
	// F-0346: a model failure (login, network, quota, missing key) must not
	// lose the sources already found — fall back to the delegation output.
	var answer string
	var usage llm.Usage
	model := project.AskModel(ctx.projDir)
	prov, err := llm.NewAskProvider(ctx.cfg.LLM, model)
	if err == nil {
		answer, usage, err = llm.CompleteAsk(cmd.Context(), prov, ask.OneShotRule+prompt)
	}
	if errors.Is(err, context.Canceled) {
		return err // Ctrl-C is not a model failure: scripts must see it
	}
	if err != nil {
		from := ""
		if model != "" { // outside the cut: it may be why, cerne cannot tell
			from = fmt.Sprintf("; the model asked for, %q, comes from ask.model", model)
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "cerne ask: the model failed (%s)%s; here are the sources to answer from\n", askFailureCause(err), from)
		fmt.Fprint(cmd.OutOrStdout(), prompt)
		return nil
	}
	fmt.Fprintln(cmd.OutOrStdout(), answer)
	fmt.Fprintf(cmd.ErrOrStderr(), "cerne ask: answered by %s\n", spentLine(usage))
	app.RecordAnswer(filepath.Dir(ctx.repoDir), time.Now(), "cli", usage)
	return nil
}

// spentLine is the model and the tokens of one answer; no tokens reported is
// "not measured", never zero.
func spentLine(u llm.Usage) string {
	model := u.Model
	if model == "" {
		model = "an unknown model"
	}
	if u.InputTokens+u.OutputTokens == 0 {
		return model + " (tokens not measured)"
	}
	return fmt.Sprintf("%s (%d input tokens with cache, %d output tokens)", model, u.InputTokens, u.OutputTokens)
}

// askFailureCause is the first non-empty line of err, trimmed and cut to 200
// runes; "unknown error" when there is none.
func askFailureCause(err error) string {
	for _, l := range strings.Split(err.Error(), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			if r := []rune(l); len(r) > 200 {
				l = string(r[:200])
			}
			return l
		}
	}
	return "unknown error"
}

// runAskWarm fills the vector cache at once (F-0533) with the options a plain
// ask uses, so the model and the address come only from the owner's settings.
// Ctrl-C cancels between batches: what was stored stays for the next run.
func runAskWarm(cmd *cobra.Command, projDir, projectID, dbPath string) error {
	opts := app.AskRetrieveOptions(projDir, projectID, cmd.ErrOrStderr())
	switch {
	case opts.Embed == nil:
		return project.WithElsewhere(errWarmSemanticOff, projDir, "ask.semantic")
	case opts.Model == "":
		return errWarmNoModel
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
	defer stop()
	return ask.Warm(ctx, dbPath, opts, cmd.OutOrStdout())
}
