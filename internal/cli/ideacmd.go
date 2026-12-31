package cli

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/verbs"
)

func newIdeaCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "idea",
		Short: "Capture and triage ideas (I-): raw material outside the demand funnel",
		Long: "An idea is raw material nobody has evaluated yet: a title, an optional body and optional tags, no spec, " +
			"no gates, no origin. It never appears in lint, next, status, stats, the wiki or the board — a candidate " +
			"is a demand already judged worth evaluating, an idea is not. Like a pending it has a lifecycle: resolve " +
			"it when something else already took care of it, drop it (kept, with an optional reason), or promote or " +
			"link it to a feature — from then on it follows that feature (its accept resolves the idea, a reject " +
			"reopens it, a 'supersede' moves it to the successor).",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(verbs.MarkChat(newIdeaNewCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newIdeaListCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newIdeaShowCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newIdeaResolveCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newIdeaDropCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newIdeaLinkCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newIdeaUnlinkCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newIdeaUnpromoteCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newIdeaMigrateCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newIdeaPromoteCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newIdeaRetagCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newIdeaEditCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newIdeaRestoreCmd(&dir)))
	return cmd
}

func newIdeaNewCmd(dir *string) *cobra.Command {
	var facet, component, file string
	var force bool
	cmd := &cobra.Command{
		Use:   "new <title…>",
		Short: "Capture an idea: the title is all it takes (body and tags optional)",
		Long: "Captures the words given as the idea's one-line title (quoting is optional). The optional body " +
			"(markdown) comes from --file or piped stdin. A title that starts with a dash goes after '--': " +
			"cerne idea new -- \"-x is an idea\".",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body, err := readOptionalBody(cmd, file)
			if err != nil {
				return err
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			notice := componentNotice(cmd, ctx.repoDir, component)
			// One token per invocation, reused by the one internal retry: a
			// failure after the push lands (snapshot, unconfirmed head) is
			// retried without minting a twin (C2).
			token := rand.Text()
			create := func() (store.Idea, error) {
				return app.CreateIdea(ctx.repoDir, ctx.projDir, strings.Join(args, " "), body, splitInforms(facet), splitInforms(component), token, force)
			}
			i, err := create()
			if err != nil && !errors.Is(err, app.ErrIdeaTitleRequired) && !errors.Is(err, app.ErrIdeaTitleMultiline) && !errors.Is(err, domain.ErrUnknownFacet) && !errors.Is(err, app.ErrNearComponent) {
				i, err = create()
			}
			if err != nil {
				return err
			}
			notice()
			fmt.Fprintf(cmd.OutOrStdout(), "%s created (%s) — %s\n", i.ID, i.State, ideaFirstLine(i.Title))
			return nil
		},
	}
	cmd.Flags().StringVar(&facet, "facet", "", "facets (CSV; closed set: infra,code,data,process,auth)")
	cmd.Flags().StringVar(&component, "component", "", "components (CSV)")
	cmd.Flags().BoolVar(&force, "force", false, forceComponentHelp)
	cmd.Flags().StringVar(&file, "file", "", "file with the idea's body (defaults to piped stdin)")
	// A dash-leading title parses as a flag: say how to pass it (C15).
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return fmt.Errorf("%w — a title that starts with a dash goes after '--': cerne idea new -- \"<title>\"", err)
	})
	return cmd
}

func newIdeaListCmd(dir *string) *cobra.Command {
	var all, asJSON bool
	var state, component, search string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List ideas — active by default, newest first: id, date, state, title",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if all {
				if cmd.Flags().Changed("state") && state != "all" {
					return fmt.Errorf("--all and --state %q contradict each other: use one of them", state)
				}
				state = "all"
			}
			if !app.ValidIdeaState(state) { // before the project, as always
				return fmt.Errorf("--state %q: %w", state, app.ErrIdeaStateInvalid)
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			ideas, err := app.ListIdeas(ctx.repoDir, app.IdeaFilter{State: state, Component: component, Search: search})
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				enc := json.NewEncoder(w)
				enc.SetIndent("", "  ")
				return enc.Encode(struct {
					Ideas []store.Idea `json:"ideas"`
				}{ideas})
			}
			for _, i := range ideas {
				line := fmt.Sprintf("%s  %s  %s  %s", i.ID, i.CreatedAt.Format(time.DateOnly), i.State, ideaFirstLine(i.Title))
				switch {
				case i.PromotedTo != "":
					line += "  → " + i.PromotedTo
				case i.Reason != "":
					line += "  — " + i.Reason
				}
				fmt.Fprintln(w, line)
			}
			if len(ideas) == 0 { // names the filter in force, as the pendings' list does
				if state == "all" {
					fmt.Fprintln(w, "No ideas.")
				} else {
					fmt.Fprintf(w, "No %s ideas.\n", state)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&state, "state", string(domain.IdeaActive), "active, resolved, dropped, promoted or all (each line shows its own state)")
	cmd.Flags().BoolVar(&all, "all", false, "same as --state all")
	cmd.Flags().StringVar(&component, "component", "", "only ideas tagged with this component")
	cmd.Flags().StringVar(&search, "search", "", "only ideas whose title or body contains every word of this term, in any order (case- and accent-insensitive)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return cmd
}

// ideaFirstLine is the first non-blank line of an idea's text, capped at 100
// runes — what one list line shows.
func ideaFirstLine(text string) string {
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			if r := []rune(l); len(r) > 100 {
				return string(r[:100]) + "…"
			}
			return l
		}
	}
	return ""
}

func newIdeaShowCmd(dir *string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show <id>",
		Short: "Show one idea (same as 'cerne show I-NNNN')",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := app.CanonicalIdeaID(args[0])
			if err != nil {
				return err
			}
			return runShow(cmd, *dir, id, "", asJSON, false)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return cmd
}

func newIdeaResolveCmd(dir *string) *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   "resolve <id>",
		Short: "Close an active idea that something else already took care of (active -> resolved, --reason optional)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			i, err := app.ResolveIdea(ctx.repoDir, ctx.projDir, args[0], reason)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s -> %s\n", i.ID, domain.IdeaActive, i.State)
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "what took care of it (optional)")
	return cmd
}

func newIdeaLinkCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "link <I-id> <card-id>",
		Short: "Point an active idea at a live feature that carries it (active -> promoted)",
		Long: "Links an active idea to a card still live — any kind the board shows (" + domain.FeaturePrefixesText() +
			"), candidate, approved or in_development — as promote " +
			"links the one it creates; an implemented, done, rejected or superseded feature is refused. From then " +
			"on the idea follows the feature: its accept resolves it, a reject reopens it, a 'supersede' moves " +
			"it to the successor. 'cerne idea unlink' undoes the link.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			i, err := app.LinkIdea(ctx.repoDir, ctx.projDir, args[0], args[1])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s -> %s (%s)\n", i.ID, domain.IdeaActive, i.State, i.PromotedTo)
			return nil
		},
	}
}

func newIdeaUnlinkCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "unlink <I-id>",
		Short: "Take an idea back from the feature it points at (promoted -> active)",
		Long: "Returns a promoted idea to active and clears promoted_to: the way out when a live feature " +
			"will not carry it. An idea of an implemented feature waits for the accept (or reject) instead.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			i, err := app.UnlinkIdea(ctx.repoDir, ctx.projDir, args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s -> %s\n", i.ID, domain.IdeaPromoted, i.State)
			return nil
		},
	}
}

func newIdeaUnpromoteCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "unpromote <I-id>",
		Short: "Undo a promotion: reject the candidate it created and return the idea to active",
		Long: "Undoes an 'idea promote' while its card is still a candidate: the card is rejected with the reason " +
			"'promotion of I-NNNN undone' and the idea returns to active, in one commit. An idea imported from an " +
			"issue takes its link back, so the issue is left as it is. A card past candidate is refused (reject it " +
			"with 'cerne feature reject'), and so is an idea linked to a card it did not create ('cerne idea unlink').",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			i, f, err := app.UnpromoteIdea(ctx.repoDir, ctx.projDir, args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s -> %s\n%s: %s -> %s\n", i.ID, domain.IdeaPromoted, i.State, f.ID, domain.StateCandidate, f.State)
			return nil
		},
	}
}

func newIdeaMigrateCmd(dir *string) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Rewrite the ideas stored as plain text into title + body (one commit, idempotent)",
		Long: "Ideas captured before F-0419 hold a single text. They stay readable (title = first non-blank line, " +
			"body = the rest), and this command rewrites them in the new format in one commit, recording " +
			"idea.migrated for each. A second run finds nothing to do. --dry-run lists the ideas without writing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			ids, err := app.MigrateIdeas(ctx.repoDir, ctx.projDir, dryRun)
			if err != nil {
				return err
			}
			noun, verb := "ideas", "migrated"
			if len(ids) == 1 {
				noun = "idea"
			}
			if dryRun {
				verb = "would be migrated (dry run)"
			}
			line := fmt.Sprintf("%d %s %s", len(ids), noun, verb)
			if len(ids) > 0 {
				line += ": " + strings.Join(ids, ", ")
			}
			fmt.Fprintln(cmd.OutOrStdout(), line)
			return nil
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list the ideas that would be migrated without writing")
	return cmd
}

func newIdeaDropCmd(dir *string) *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   "drop <id>",
		Short: "Discard an active idea without deleting it (active -> dropped, --reason optional)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			i, err := app.DropIdea(ctx.repoDir, ctx.projDir, args[0], reason)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s -> %s\n", i.ID, domain.IdeaActive, i.State)
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why the idea is discarded (optional)")
	return cmd
}

func newIdeaPromoteCmd(dir *string) *cobra.Command {
	var title, module, facet, component, capability, onBehalf string
	var force, allowIncomplete, hold bool
	cmd := &cobra.Command{
		Use:   "promote <id>",
		Short: "Turn an active idea into a candidate feature (active -> promoted), linked both ways",
		Long: "Creates a candidate feature titled by the idea's title, with its body as the spec's context; the spec " +
			"links back with '**Origem:** ideia [[I-NNNN]]' and the idea records promoted_to. Classify the card in the " +
			"same act: --facet/--component replace the idea's tags on the axis passed (the other axis is inherited) and " +
			"--capability links it. A card that would be born with no tag, or with no capability while the project " +
			"curates a taxonomy, is refused unless --allow-incomplete. From there the candidate follows the regular " +
			"funnel: write its spec. The idea follows the candidate (its accept resolves the idea).",
		Example: "  cerne idea promote I-0053 --facet code --component cli --capability C-0004",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			notice := componentNotice(cmd, ctx.repoDir, component)
			i, f, err := app.PromoteIdea(ctx.repoDir, ctx.projDir, args[0], app.PromoteOptions{
				Title: title, Module: module, Force: force,
				Facets: splitInforms(facet), SetFacets: cmd.Flags().Changed("facet"),
				Components: splitInforms(component), SetComponents: cmd.Flags().Changed("component"),
				Capabilities: splitInforms(capability), RequireComplete: !allowIncomplete,
				Hold: holdAsk(cmd, hold, ""), OnBehalf: onBehalf,
			})
			if err != nil {
				return err
			}
			notice()
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s -> %s (%s)\n", i.ID, domain.IdeaActive, i.State, f.ID)
			// The candidate is a stub: same block as feature new (F-0426).
			related := printRelated(cmd.OutOrStdout(), ctx, f, f.Title+"\n"+i.Body, []string{i.ID})
			imps := printApproveReadiness(cmd.OutOrStdout(), ctx.repoDir, ctx.projDir, f.ID)
			printNewCardNextStep(cmd.OutOrStdout(), ctx, f, true, related, imps)
			return nil
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "the feature's title (default: the idea's title) — for an idea that reads exactly like a live feature")
	cmd.Flags().StringVar(&module, "module", "", "module of the created feature (required when the project has 2+ modules)")
	cmd.Flags().StringVar(&facet, "facet", "", "the card's facets (CSV; closed set: infra,code,data,process,auth) — replaces the idea's")
	cmd.Flags().StringVar(&component, "component", "", "the card's components (CSV; subsystem/tool, see 'cerne tags') — replaces the idea's")
	cmd.Flags().StringVar(&capability, "capability", "", "capability ids to link the card to (CSV of C- ids, see 'cerne capability list --tree')")
	cmd.Flags().BoolVar(&hold, "hold", false, holdFlagHelp)
	addHoldTextFlags(cmd)
	cmd.Flags().StringVar(&onBehalf, "on-behalf", "", onBehalfHelp)
	cmd.Flags().BoolVar(&allowIncomplete, "allow-incomplete", false, "create the card even with no tag, or with no capability while the project curates a taxonomy")
	cmd.Flags().BoolVar(&force, "force", false, "bypass the created feature's duplicate-registration guard (F-0147), and accept a component near an existing one (E-0005; check 'cerne tags' first)")
	return cmd
}

func newIdeaRetagCmd(dir *string) *cobra.Command {
	var facet, component string
	var force bool
	cmd := &cobra.Command{
		Use:   "retag <id>",
		Short: "Reset the tags (facet/component) of an idea, in any state",
		Long: "Sets or replaces the tag axes of an idea in any state, closed ones included; state and links stay as they were. " +
			"Changes only the axis passed: 'retag I-0001 --component gitea' keeps the facets; '--facet \"\"' clears the facets. " +
			"A facet outside the closed set (infra,code,data,process,auth) is rejected.",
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
			e, err := app.RetagIdea(ctx.repoDir, ctx.projDir, args[0], splitInforms(facet), splitInforms(component), setFacets, setComponents, force)
			if err != nil {
				return err
			}
			notice()
			fmt.Fprintf(cmd.OutOrStdout(), "%s retagged — facets: [%s] · components: [%s]\n",
				e.ID, strings.Join(e.Facets, ", "), strings.Join(e.Components, ", "))
			return nil
		},
	}
	cmd.Flags().StringVar(&facet, "facet", "", "new facets (CSV; closed set) — empty clears")
	cmd.Flags().StringVar(&component, "component", "", "new components (CSV) — empty clears")
	cmd.Flags().BoolVar(&force, "force", false, forceComponentHelp)
	return cmd
}

func newIdeaEditCmd(dir *string) *cobra.Command {
	var title, file string
	cmd := &cobra.Command{
		Use:   "edit <id>",
		Short: "Change the title and/or body of an active idea",
		Long: "Rewrites the title (--title) and/or replaces the whole body (--file, or piped stdin, as in 'idea new') of an " +
			"ACTIVE idea. The old title stays in the idea.edited event. A promoted idea keeps its text in the feature's " +
			"spec, a resolved or dropped one is a closed record ('idea restore' a dropped one first). The same text " +
			"changes nothing. An idea mirrored from an issue is edited here only: the issue is not touched.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body, err := readOptionalBody(cmd, file)
			if err != nil {
				return err
			}
			titleSet, bodySet := cmd.Flags().Changed("title"), strings.TrimSpace(body) != ""
			if !titleSet && !bodySet {
				return fmt.Errorf("provide --title, or a new body with --file or stdin")
			}
			var t, b *string
			if titleSet {
				t = &title
			}
			if bodySet {
				b = &body
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			old, err := store.LoadIdea(ctx.repoDir, strings.ToUpper(strings.TrimSpace(args[0])))
			if err != nil {
				return err
			}
			e, err := app.EditIdea(ctx.repoDir, ctx.projDir, args[0], t, b, nil)
			if errors.Is(err, app.ErrIdeaUnchanged) {
				fmt.Fprintf(cmd.OutOrStdout(), "%s: nothing changed\n", old.ID)
				return nil
			}
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "%s edited\n", e.ID)
			if e.Title != old.Title {
				fmt.Fprintf(out, "  title: %q -> %q\n", old.Title, e.Title)
			}
			if e.Body != old.Body {
				fmt.Fprintln(out, "  body replaced")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "the new one-line title")
	cmd.Flags().StringVar(&file, "file", "", "file with the new body (markdown); otherwise piped stdin")
	return cmd
}

func newIdeaRestoreCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "restore <id>",
		Short: "Bring a dropped idea back to active",
		Long:  "Reopens a DROPPED idea as active and clears its drop reason. A resolved or promoted idea is refused.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			e, err := app.RestoreIdea(ctx.repoDir, ctx.projDir, args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s restored — active again\n", e.ID)
			return nil
		},
	}
}
