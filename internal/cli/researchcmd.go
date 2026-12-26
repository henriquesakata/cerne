package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/verbs"
)

func newResearchCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "research",
		Short: "Record and list agent research (Q-): the question, method, findings and gaps",
		Long: "A research is a dated record of something an agent looked up: the question, how it searched, what it found and what it " +
			"looked for and did not find. It has no lifecycle: its text stays as it was, so a later research on the same question can " +
			"compare with it, complement it or contradict it (--follows). A mistake in the record itself takes a dated erratum " +
			"('cerne research errata'). Before researching, look for earlier ones: 'cerne search' " +
			"and 'cerne research list'.",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(verbs.MarkChatTool(newResearchNewCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newResearchListCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newResearchRetagCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newResearchErrataCmd(&dir)))
	return cmd
}

// newResearchErrataCmd is the erratum of the other kinds, for a research only
// (F-0751): no steps, and an id of another kind is refused.
func newResearchErrataCmd(dir *string) *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "errata <id> [text]",
		Short: "Append a dated erratum to a research, without rewriting its text",
		Long: "Corrects a mistake in the record itself: a source it says it read and did not, a wrong number, a version. The " +
			"question and the body stay as they were; the erratum is dated, signed and read after them ('cerne show Q-NNNN'), and " +
			"'cerne search' finds it. When new evidence changes the conclusion, record a new research instead: 'cerne research new' " +
			"with --follows Q-NNNN:contradicts. The text comes from the argument, --file or standard input.",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if id := domain.CanonicalID(args[0]); !strings.HasPrefix(id, "Q-") {
				return fmt.Errorf("%s is not a research (Q-); each kind has its own command, like 'cerne note errata'", id)
			}
			return runErrata(cmd, *dir, args, file, "", false)
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "read the erratum text from a file (or stdin)")
	return cmd
}

func newResearchNewCmd(dir *string) *cobra.Command {
	var sources, informs, file, facet, component string
	var follows []string
	cmd := &cobra.Command{
		Use:   "new <question>",
		Short: "Record a research: question, method, findings and gaps (Q-)",
		Long: "Records a research in one commit. The question is the title; the body (--file or standard input) needs real content under " +
			"the three sections of the documents' language (Method, Findings, Gaps; \"none\" is a valid gap) and is refused without them, " +
			"showing the model. --sources R-…,R-… links the references that moved the conclusion (each gains this research in its informs; " +
			"other pages go as URLs in the body). --follows Q-…:<relation> (repeatable; complements, confirms or contradicts) ties it to an " +
			"earlier research, which stays untouched. --informs takes the same targets as a note (F-/E-/T-/B-/D-/RB-/N-/I-) plus the work (W-) whose investigation it concludes; --facet and " +
			"--component tag it like a note. A similar earlier question is only a warning on stderr: redoing a research is legitimate.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runResearchNew(cmd, *dir, args[0], file, sources, informs, facet, component, follows)
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "file with the research body (defaults to piped stdin)")
	cmd.Flags().StringVar(&sources, "sources", "", "comma-separated R- ids of the references that are this research's sources")
	cmd.Flags().StringArrayVar(&follows, "follows", nil, "earlier research this one follows, Q-NNNN:complements|confirms|contradicts (repeatable)")
	cmd.Flags().StringVar(&informs, "informs", "", "comma-separated F-/E-/T-/B-/D-/RB-/N-/I-/W- ids this research informs (W-: the work it concludes)")
	cmd.Flags().StringVar(&facet, "facet", "", "facets (comma-separated; closed set: infra,code,data,process,auth)")
	cmd.Flags().StringVar(&component, "component", "", "components (comma-separated subsystem/tool tags, e.g. gitea,kpack)")
	return cmd
}

func runResearchNew(cmd *cobra.Command, dir, question, file, sources, informs, facet, component string, follows []string) error {
	var specs []string
	for _, f := range follows {
		specs = append(specs, splitInforms(f)...)
	}
	links, err := app.ParseResearchFollows(specs)
	if err != nil {
		return err
	}
	body, err := readOptionalBody(cmd, file)
	if err != nil {
		return err
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	notice := componentNotice(cmd, ctx.repoDir, component)
	untagged := untaggedNotice(cmd, facet, component)
	r, similar, err := app.CreateResearch(ctx.repoDir, ctx.projDir, app.ResearchInput{
		Title: question, Body: body, Sources: splitInforms(sources), Follows: links,
		Informs: splitInforms(informs), Facets: splitInforms(facet), Components: splitInforms(component),
	})
	if err != nil {
		return err
	}
	notice()
	for _, m := range similar {
		fmt.Fprintf(cmd.ErrOrStderr(), "cerne: similar earlier research: %s %s — consider --follows %s:complements|confirms|contradicts\n", m.ID, m.Title, m.ID)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "✓ %s recorded — already synced. Read it with 'cerne show %s'.\n", r.ID, r.ID)
	untagged(r.ID)
	return nil
}

func newResearchListCmd(dir *string) *cobra.Command {
	var asJSON bool
	var component string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List research, newest first",
		Long: "Lists the recorded research, newest first: id, date, question, how many references are its sources and the earlier " +
			"research it follows, and \"has errata\" on the ones corrected since. --component keeps the ones with any of the components (CSV). --json for structured output.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runResearchList(cmd, *dir, asJSON, component)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	cmd.Flags().StringVar(&component, "component", "", "filter by components, any of them (CSV)")
	return cmd
}

func runResearchList(cmd *cobra.Command, dir string, asJSON bool, component string) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	all, err := store.LoadAllResearch(ctx.repoDir)
	if err != nil {
		return err
	}
	compQ := domain.NormalizeComponents(splitInforms(component))
	var shown []store.Research
	for _, r := range all {
		if len(compQ) == 0 || slices.ContainsFunc(r.Components, func(c string) bool { return slices.Contains(compQ, c) }) {
			shown = append(shown, r)
		}
	}
	slices.SortStableFunc(shown, func(a, b store.Research) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	refs, err := store.LoadAllReferences(ctx.repoDir)
	if err != nil {
		return err
	}
	nsrc := map[string]int{}
	for _, ref := range refs {
		for _, id := range ref.Informs {
			nsrc[id]++
		}
	}
	corrected := map[string]bool{}
	for _, r := range shown {
		errata, err := store.LoadErrata(ctx.repoDir, r.ID)
		if err != nil {
			return err
		}
		corrected[r.ID] = errata != ""
	}
	w := cmd.OutOrStdout()
	if asJSON {
		type item struct {
			store.Research
			Sources   int  `json:"sources"`
			HasErrata bool `json:"has_errata,omitempty"`
		}
		items := make([]item, len(shown))
		for i, r := range shown {
			items[i] = item{r, nsrc[r.ID], corrected[r.ID]}
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Research []item `json:"research"`
		}{items})
	}
	for _, r := range shown {
		line := fmt.Sprintf("%s  %s  %s  [%d source", r.ID, r.CreatedAt.Format("2006-01-02"), r.Title, nsrc[r.ID])
		if nsrc[r.ID] != 1 {
			line += "s"
		}
		line += "]"
		for _, l := range r.Follows {
			line += fmt.Sprintf("  follows %s:%s", l.ID, l.Relation)
		}
		if corrected[r.ID] {
			line += "  has errata"
		}
		fmt.Fprintln(w, line)
	}
	return nil
}

func newResearchRetagCmd(dir *string) *cobra.Command {
	var facet, component string
	var force bool
	cmd := &cobra.Command{
		Use:   "retag <id>",
		Short: "Reset the tags (facet/component) of a research",
		Long: "Sets or replaces the tag axes of a research (F-0670), like 'cerne note retag': only the axis passed changes " +
			"('--facet \"\"' clears the facets), a component close to an existing one is refused without --force, and the " +
			"question, body, follows and informs stay as they were.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			setFacets, setComponents := cmd.Flags().Changed("facet"), cmd.Flags().Changed("component")
			if !setFacets && !setComponents {
				return fmt.Errorf("provide at least --facet or --component")
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			notice := componentNotice(cmd, ctx.repoDir, component)
			r, err := app.RetagResearch(ctx.repoDir, ctx.projDir, args[0],
				splitInforms(facet), splitInforms(component), setFacets, setComponents, force)
			if err != nil {
				return err
			}
			notice()
			fmt.Fprintf(cmd.OutOrStdout(), "%s retagged — facets: [%s] · components: [%s]\n",
				r.ID, strings.Join(r.Facets, ", "), strings.Join(r.Components, ", "))
			return nil
		},
	}
	cmd.Flags().StringVar(&facet, "facet", "", "new facets (CSV; closed set) — empty clears")
	cmd.Flags().StringVar(&component, "component", "", "new components (CSV) — empty clears")
	cmd.Flags().BoolVar(&force, "force", false, forceComponentHelp)
	return cmd
}
