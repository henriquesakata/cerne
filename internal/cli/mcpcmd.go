package cli

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/mcp"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/telemetry"
	"github.com/henriquesakata/cerne/internal/version"
)

func newMCPCmd() *cobra.Command {
	var dir string
	var files, readOnly bool
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve the project's state, search and reading, and note, reference, runbook and research writing, as MCP tools over stdio",
		Long: "Speaks MCP on stdin/stdout for an MCP client. Register it with command \"cerne\" and args [\"mcp\"] in a\n" +
			"project-scoped config (the client starts it in the project root), or args [\"mcp\", \"--dir\", \"/path/to/project\"]\n" +
			"in a global one.\n" +
			"Tools: status, brief, next, search, show, context, ask, guide, tags, gaps, note_new, note_supersede, reference_new, runbook_new, research_new.\n" +
			"The first ten read: each runs the command of the same name with --json and returns its output unchanged (search and show return its text).\n" +
			"The last five write the backend as cerne note new, note supersede, reference new, runbook new and research new do, with the\n" +
			"body on stdin and the same refusals; none passes --force, and none creates or moves a feature or a decision.\n" +
			"They neither create nor change a golden-path note (a person can promote one to an agent skill only through the CLI), and they record\n" +
			"an agent as the actor (CERNE_ACTOR=agent) unless the environment sets CERNE_ACTOR.\n" +
			"--read-only serves only the ten reading tools.\n" +
			"Outside a cerne project it serves only guide, and its instructions say that cerne init starts a project.\n" +
			"Started without --dir inside PLUGIN_ROOT (a plugin's own folder), it serves the first root the client announces\n" +
			"that is a cerne project, never the plugin folder's own .cernerc; with no such root, only guide.\n" +
			"There, a COPILOT_SESSION_CWD outside the plugin folder comes first: the cerne project found from it, climbing to its .cernerc.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// The root --dir gate skips mcp (F-0456): the checks are here, so a
			// --dir still names the project itself and never climbs.
			if files {
				if dir == "" {
					return errors.New("--project-files requires --dir")
				}
				if err := project.RequireConfigAt(dir); err != nil {
					return err
				}
				tree, err := gitback.ProjectTree(dir)
				if err != nil {
					return err
				}
				return mcp.NewProjectFileServer(version.Short(), tree).Run(cmd.Context(), &sdk.StdioTransport{})
			}
			if dir == "" && inPluginRoot() { // F-0626
				// Copilot CLI announces no roots (MCP 2026-07-28) but sets the
				// session directory in the environment: serve its project first.
				if sc := os.Getenv("COPILOT_SESSION_CWD"); sc != "" && !insidePluginRoot(sc) {
					if ctx, err := resolvePaths(sc); err == nil {
						if os.Getenv("CERNE_ACTOR") == "" {
							if err := os.Setenv("CERNE_ACTOR", "agent"); err != nil {
								return err
							}
						}
						return mcp.NewServer(version.Short(), jsonExec(ctx.projDir, readOnly), !readOnly).Run(cmd.Context(), &sdk.StdioTransport{})
					}
				}
				return mcp.NewRootsServer(version.Short(), jsonExec("", true), !readOnly, clientRootProject(readOnly)).Run(cmd.Context(), &sdk.StdioTransport{})
			}
			var err error
			if dir != "" {
				err = project.RequireConfigAt(dir)
			}
			var ctx projCtx
			if err == nil {
				ctx, err = resolvePaths(dir)
			}
			if errors.Is(err, project.ErrNoProject) {
				// Outside a project, the offline guide instead of a refusal the
				// client shows as a failed server (F-0456, replacing F-0363's
				// criterion 3). Any other error still refuses.
				return mcp.NewGuideServer(version.Short(), jsonExec("", true)).Run(cmd.Context(), &sdk.StdioTransport{})
			}
			if err != nil {
				return err
			}
			// The client behind the server is an agent, and client configs set no
			// actor: without this a write would be recorded as the human (F-0530).
			// A CERNE_ACTOR the environment does set is kept.
			if os.Getenv("CERNE_ACTOR") == "" {
				if err := os.Setenv("CERNE_ACTOR", "agent"); err != nil {
					return err
				}
			}
			return mcp.NewServer(version.Short(), jsonExec(ctx.projDir, readOnly), !readOnly).Run(cmd.Context(), &sdk.StdioTransport{})
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory to serve (defaults to the current directory); use it in a global MCP client config")
	cmd.Flags().BoolVar(&files, "project-files", false, "serve only committed project file lookup and reading")
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "serve only the reading tools: no note, reference or runbook writes")
	return cmd
}

// inPluginRoot reports a process started inside PLUGIN_ROOT, the folder an
// Agent Plugins client runs a plugin's MCP server in (F-0626).
func inPluginRoot() bool {
	wd, err := os.Getwd()
	return err == nil && insidePluginRoot(wd)
}

// insidePluginRoot reports whether wd is PLUGIN_ROOT or below it.
func insidePluginRoot(wd string) bool {
	root := os.Getenv("PLUGIN_ROOT")
	if root == "" {
		return false
	}
	for _, p := range []*string{&root, &wd} {
		if r, err := filepath.EvalSymlinks(*p); err == nil {
			*p = r
		}
	}
	rel, err := filepath.Rel(root, wd)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// clientRootProject picks, among the roots a client announces (file URIs), the
// first that holds a .cernerc itself (no climbing, like --dir) and resolves,
// and returns the Exec that serves it; the actor is the agent, as in cerne mcp.
func clientRootProject(readOnly bool) func(roots []string) (mcp.Exec, bool) {
	return func(roots []string) (mcp.Exec, bool) {
		for _, uri := range roots {
			u, err := url.Parse(uri)
			if err != nil || u.Scheme != "file" {
				continue
			}
			path := u.Path
			if regexp.MustCompile(`^/[A-Za-z]:`).MatchString(path) { // file:///C:/…
				path = path[1:]
			}
			path = filepath.FromSlash(path)
			if project.RequireConfigAt(path) != nil {
				continue
			}
			ctx, err := resolvePaths(path)
			if err != nil {
				continue
			}
			if os.Getenv("CERNE_ACTOR") == "" {
				if os.Setenv("CERNE_ACTOR", "agent") != nil {
					continue
				}
			}
			return jsonExec(ctx.projDir, readOnly), true
		}
		return nil, false
	}
}

// jsonExec runs one cerne command line in a fresh Root against projDir (none
// when projDir is "") with stdin as its input, and returns its stdout. The
// command never touches the process stdout (the MCP channel) nor stdin: a body
// comes in as the injected cobra In. internal/mcp serializes the calls: Root
// keeps package-level state (lastProject, write notice) that concurrent runs
// would race on.
func jsonExec(projDir string, readOnly bool) mcp.Exec {
	return func(args []string, stdin string) ([]byte, error) {
		root := Root()
		var out, errOut bytes.Buffer
		root.SetIn(strings.NewReader(stdin))
		root.SetOut(&out)
		root.SetErr(&errOut)
		args = append([]string(nil), args...)
		if projDir != "" { // "" = no project: only the guide runs, and it needs none
			args = append(args, "--dir", projDir)
		}
		root.SetArgs(args)
		defer app.ReadOnlyCache(readOnly)() // a read-only server writes nothing (F-0530 crit. 8)
		start := callClock()
		meter := telemetry.StartMeter()
		cmd, err := root.ExecuteContextC(mcpContext(readOnly))
		measures := meter.Stop()
		took, res, refused := callClock().Sub(start), out.Bytes(), error(nil)
		if err != nil {
			res, refused = nil, mcpRefusal(err)
		}
		// a read-only server records nothing (F-0530 crit. 8)
		recordCall(cmd, err, args, took, responseSize(res, refused), &measures)
		return res, refused
	}
}

// responseSize is the bytes of what the tool gets back: the output, or the
// refusal's text.
func responseSize(out []byte, refused error) int64 {
	if refused != nil {
		return int64(len(refused.Error()))
	}
	return int64(len(out))
}

// mcpRefused is a CLI refusal reworded for an MCP client; it still matches the
// refusal it replaces by errors.Is.
type mcpRefused struct {
	msg string
	err error
}

func (e *mcpRefused) Error() string { return e.msg }
func (e *mcpRefused) Unwrap() error { return e.err }

// mcpRefusal rewrites the two refusals that end in --force or in a command the
// MCP client lacks (F-0537): it has neither --force (F-0530) nor a reference
// retire tool, so the message names the step it can take. The CLI keeps its
// own text. Any other error comes back as it is.
func mcpRefusal(err error) error {
	var sim *app.SimilarExistsError
	var near *app.NearComponentError
	if len(app.Refusals(err)) > 1 {
		return mcpRefusedList(err)
	}
	switch {
	case errors.As(err, &sim) && len(sim.Live) > 0:
		var b strings.Builder
		b.WriteString(app.ErrSimilarExists.Error() + ":\n")
		for _, m := range sim.Live {
			fmt.Fprintf(&b, "  %s  [%s]  %s\n", m.ID, m.State, m.Title)
		}
		id := sim.Live[0].ID
		fmt.Fprintf(&b, "it is already recorded: read it with the show tool (id %s)", id)
		if strings.HasPrefix(id, "N-") {
			fmt.Fprintf(&b, "; to correct it, call note_supersede with id %s and the new body", id)
		}
		b.WriteString("\nan MCP client cannot pass --force: if this is a distinct one, ask a human to register it from the CLI")
		return &mcpRefused{b.String(), err}
	case errors.As(err, &near):
		msg := fmt.Sprintf("component %q is close to the existing %q — use %q", near.Component, near.Near, near.Near)
		if near.BothNew {
			msg = fmt.Sprintf("component %q is close to %q, also new in this call — keep one", near.Component, near.Near)
		}
		msg += "\nan MCP client cannot pass --force: if it is a different thing, ask a human to add it from the CLI"
		return &mcpRefused{msg, err}
	}
	return err
}

// mcpRefusedList keeps every line of a list of problems (F-0775) and, when one
// of them offers --force, says the client has none (F-0537).
func mcpRefusedList(err error) error {
	if !errors.Is(err, app.ErrSimilarExists) && !errors.Is(err, app.ErrNearComponent) {
		return err
	}
	return &mcpRefused{err.Error() + "\nan MCP client cannot pass --force: if it is a different thing, ask a human to register it from the CLI", err}
}
