package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/guide"
)

// guideRef names a section for the query log: <origin>:<title>, the origin
// being faq, skill or help (a reference file is part of the skill).
func guideRef(s guide.Section) string {
	origin, _, _ := strings.Cut(s.Source, ":")
	if origin == "reference" {
		origin = "skill"
	}
	return origin + ":" + s.Title
}

// recordGuide appends the question to the project's query log (F-0666): its
// text, the number of sections and the first three. Outside a project, or
// under a read-only MCP server, nothing is written; a failure is swallowed
// inside app.RecordSessionQuery.
func recordGuide(cmd *cobra.Command, q string, found []guide.Section) {
	channel, actor, ok := caller(cmd)
	if !ok {
		return
	}
	cacheDir := callCacheDir(cmd, nil)
	if cacheDir == "" {
		return
	}
	top := make([]string, 0, 3)
	for _, s := range found {
		top = append(top, guideRef(s))
	}
	app.RecordSessionQuery(cacheDir, time.Now(), app.ClaudeSession(), "guide", channel, actor, q, len(found), top)
}

func newGuideCmd() *cobra.Command {
	var asJSON, topics bool
	var limit int
	cmd := &cobra.Command{
		Use:   "guide [question]",
		Short: "Ask how to use cerne: the matching skill, help and FAQ sections",
		Long: "Answers a question about cerne itself from the binary's own corpus: the embedded " +
			"cerne-authoring skill, the help of every command and a FAQ. Offline and deterministic: it " +
			"reads no backend and calls no model. Prints up to --limit sections (default 3), each with " +
			"its title, source and text. With no question it prints the catalog of what cerne can do, " +
			"grouped by area and built from the command tree; with no match, or --topics, it lists the topics. " +
			"--json for structured output. Inside a project, the question, the number of sections and their titles go " +
			"to the project's local query log, never to the backend.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 1 {
				return fmt.Errorf("--limit must be at least 1, got %d", limit)
			}
			q := ""
			if len(args) == 1 {
				q = strings.TrimSpace(args[0])
			}
			corpus := guide.Corpus(cmd.Root())
			if topics {
				printTopics(cmd.OutOrStdout(), corpus)
				return nil
			}
			if q == "" && !asJSON {
				fmt.Fprint(cmd.OutOrStdout(), guide.Catalog(cmd.Root()))
				return nil
			}
			found := guide.Search(corpus, q, limit)
			if q != "" {
				recordGuide(cmd, q, found)
			}
			out := cmd.OutOrStdout()
			if asJSON {
				if found == nil {
					found = []guide.Section{}
				}
				b, err := json.MarshalIndent(struct {
					Query    string          `json:"query"`
					Sections []guide.Section `json:"sections"`
				}{q, found}, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(out, string(b))
				return nil
			}
			if len(found) == 0 {
				if q != "" {
					fmt.Fprintf(out, "No guide section matches %q.\n\n", q)
				}
				printTopics(out, corpus)
				return nil
			}
			for i, s := range found {
				if i > 0 {
					fmt.Fprintln(out)
				}
				fmt.Fprintf(out, "## %s  (%s)\n%s\n", s.Title, s.Source, s.Text)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	cmd.Flags().BoolVar(&topics, "topics", false, "list the topics instead of the catalog")
	cmd.Flags().IntVar(&limit, "limit", 3, "maximum number of sections")
	// cerne mcp appends --dir <project> to every command it runs; the guide
	// reads only the binary, so the flag only says whose query log to write.
	var dir string
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (only to find the query log: the guide reads only the binary)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

// printTopics lists what a question can be about: the skill sections and the
// FAQ questions. The command sections are left out; `cerne --help` lists them.
func printTopics(out io.Writer, corpus []guide.Section) {
	fmt.Fprintln(out, "Topics (ask with: cerne guide \"<topic>\"; any command: cerne guide \"<command name>\"):")
	for _, s := range corpus {
		if strings.HasPrefix(s.Source, "skill: ") || strings.HasPrefix(s.Source, "reference: ") || s.Source == "faq" {
			fmt.Fprintf(out, "  %s  (%s)\n", s.Title, s.Source)
		}
	}
}
