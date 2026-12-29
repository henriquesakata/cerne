package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// T-0006: a bug report (B-) is a feature-shaped card with a three-field spec
// and no approve step when a human asked for it.

// F-0611: a bug report carries a level, the way an approved feature does; the
// bug is born approved and never meets the approve, so bug new is the gate.
var (
	errBugLevelRequired = errors.New("a bug report needs a level: pass --level <light|standard|advanced> (or leve, padrao, avancado), or open the --file report with a Level line")
	errBugLevelInvalid  = errors.New("--level takes one of light, standard, advanced (or leve, padrao, avancado)")
	errBugLevelTwice    = errors.New("--level and the Level line of --file/stdin are mutually exclusive: the full report already carries the level")
)

func newBugCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "bug",
		Short: "Report corrections (B-) in the backend",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(verbs.MarkChat(newBugNewCmd(&dir)))
	cmd.AddCommand(verbs.MarkLifecycle(newBugVerifyCmd(&dir)))
	return cmd
}

func newBugNewCmd(dir *string) *cobra.Command {
	var module, fixes, facet, component, file, context, steps, expected, owner, priority, onBehalf, level string
	var force bool
	cmd := &cobra.Command{
		Use:   "new [title]",
		Short: "Report a bug; born approved when a human asked for it",
		Long: "Creates a bug report (B-): a lightweight correction card with a three-section spec (Context, " +
			"Steps to reproduce, Expected × actual) and the regression-test bar already filled. When the origin " +
			"is a human — you at a terminal, or an agent relaying their words with --on-behalf — the card is " +
			"born approved: start it right away. A bug an agent found by itself (no --on-behalf) is born " +
			"candidate: an independent agent checks it (cerne bug verify; cerne guide \"check a bug an agent found\"), and with gates.bug_check off it waits for a human approve. Completing needs a real result.md; accept stays human. " +
			"A bug is born without an approve, so this is where its level is charged: the command requires a level — --level, or a Level line in the --file report — and refuses without one. " +
			"--fixes links the delivered feature and inherits its facets, components and capabilities. The title argument may be omitted when the body (--file or stdin) opens with a `# ` heading: that heading becomes the title.",
		Example: "  cerne bug new \"<what breaks>\" --context \"<what happens, where>\" --steps \"<numbered steps>\" --expected \"<should happen × happened>\" --level <light|standard|advanced> --on-behalf \"<the human's words>\"\n" +
			"  cerne bug new \"<what breaks>\" --file report.md --level <light|standard|advanced> --fixes F-NNNN\n" +
			"  cerne feature start B-NNNN     # no plan gate, no approve when the report is human",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBugNew(cmd, *dir, args, module, fixes, facet, component, file, context, steps, expected, force, owner, priority, onBehalf, level)
		},
	}
	cmd.Flags().StringVar(&module, "module", "", "module the bug belongs to")
	cmd.Flags().StringVar(&fixes, "fixes", "", "delivered feature whose defect this corrects (F-0321); its tags are inherited")
	cmd.Flags().StringVar(&facet, "facet", "", "facets (CSV; closed set: infra,code,data,process,auth)")
	cmd.Flags().StringVar(&component, "component", "", "components (CSV; subsystem/tool, e.g. gitback,materialize)")
	cmd.Flags().StringVar(&file, "file", "", "file with the full report (defaults to piped stdin)")
	cmd.Flags().StringVar(&context, "context", "", "what happens and where (1-3 sentences), seeded into the Context section")
	cmd.Flags().StringVar(&steps, "steps", "", "numbered steps to the defect, seeded into the Steps to reproduce section")
	cmd.Flags().StringVar(&expected, "expected", "", "what should happen × what happened, seeded into the Expected × actual section")
	cmd.Flags().StringVar(&level, "level", "", "level of the fix, required unless the --file report has a Level line (closed set: light,standard,advanced; or leve,padrao,avancado)")
	cmd.Flags().BoolVar(&force, "force", false, "bypass the duplicate-registration guard (F-0147) for a consciously distinct problem, and accept a component near an existing one (E-0005; check 'cerne tags' first)")
	cmd.Flags().StringVar(&owner, "owner", "", "responsible handle (free text, F-0204)")
	cmd.Flags().StringVar(&priority, "priority", "", "priority (closed set: p0,p1,p2,p3, F-0204)")
	cmd.Flags().StringVar(&onBehalf, "on-behalf", "", onBehalfHelp)
	addOriginFlag(cmd)
	addLinkFlag(cmd)
	return cmd
}

func runBugNew(cmd *cobra.Command, dir string, args []string, module, fixes, facet, component, file, context, steps, expected string, force bool, owner, priority, onBehalf, level string) error {
	if err := requireFeatureFlowAt(dir); err != nil {
		return err
	}
	if cmd.Flags().Changed("on-behalf") && strings.TrimSpace(onBehalf) == "" {
		return app.ErrOnBehalfEmpty
	}
	onBehalf, err := checkOriginChoice(cmd, onBehalf)
	if err != nil {
		return err
	}
	if err := checkChatLink(cmd); err != nil {
		return err
	}
	body, err := readOptionalBody(cmd, file)
	if err != nil {
		return err
	}
	title, err := newTitle(args, body)
	if err != nil {
		return err
	}
	hasBody, hasContext := strings.TrimSpace(body) != "", strings.TrimSpace(context) != ""
	if hasBody && hasContext {
		return fmt.Errorf("--file/stdin and --context are mutually exclusive: the full report already carries the context")
	}
	if hasBody && (strings.TrimSpace(steps) != "" || strings.TrimSpace(expected) != "") {
		return fmt.Errorf("--file/stdin and --steps/--expected are mutually exclusive: the full report already carries them")
	}
	if !hasBody && !hasContext {
		return errFeatureContextRequired
	}
	if level = strings.TrimSpace(level); level != "" {
		l, ok := doccheck.NormalizeLevel(level)
		if !ok {
			return fmt.Errorf("%w: got %q", errBugLevelInvalid, level)
		}
		level = l
	}
	_, bodyHasLevel := doccheck.SpecLevel([]byte(body))
	switch {
	case hasBody && level != "" && bodyHasLevel:
		return errBugLevelTwice
	case level == "" && !bodyHasLevel:
		return errBugLevelRequired
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	lang := store.DocsLanguage(ctx.repoDir)
	specBody := body
	if hasContext {
		specBody = spectmpl.BugBodyIn(lang, context, steps, expected, level)
	} else if _, err := doccheck.SpecBarIn([]byte(body), lang); err != nil {
		// A born-approved report never meets the approve gate: give it the
		// regression-test exemption unless the file brought a valid bar.
		specBody = strings.TrimRight(body, "\n") + "\n\n" + spectmpl.BugBarIn(lang) + "\n"
	}
	if hasBody && level != "" {
		specBody = insertBeforeFirstSection(specBody, doccheck.LevelLine(lang, level))
	}
	notice := componentNotice(cmd, ctx.repoDir, component)
	links, _ := cmd.Flags().GetString("link")
	f, err := app.CreateBugWithSpec(ctx.repoDir, ctx.projDir, title, module, strings.TrimSpace(fixes),
		splitInforms(facet), splitInforms(component), specBody, force, owner, priority, onBehalf, app.DocAuthor{}, splitInforms(links))
	if err != nil {
		return err
	}
	notice()
	fmt.Fprintf(cmd.OutOrStdout(), "%s created (%s) with its report as the spec. Run 'cerne pull' to materialize it locally.\n", f.ID, f.State)
	printLinked(cmd.OutOrStdout(), links)
	related := printRelated(cmd.OutOrStdout(), ctx, f, app.ComparisonText(title, specBody, true), nil)
	if f.State == domain.StateApproved {
		fmt.Fprintf(cmd.OutOrStdout(), "Next step: the human report is the approval — run 'cerne feature start %s' now, no plan needed.\n", f.ID)
		return nil
	}
	imps := printApproveReadiness(cmd.OutOrStdout(), ctx.repoDir, ctx.projDir, f.ID)
	printNewCardNextStep(cmd.OutOrStdout(), ctx, f, hasContext, related, imps)
	return nil
}

func newBugVerifyCmd(dir *string) *cobra.Command {
	var c app.BugCheck
	var file string
	cmd := &cobra.Command{
		Use:   "verify <id>",
		Short: "Record the independent check of a candidate bug; a confirmed one approves it",
		Long: "Records what an independent agent answered about a candidate bug (gates.bug_check, on by default): the report " +
			"goes to the card's artifacts and, on confirmed, the card is approved in the same commit. not-a-bug and unsure leave " +
			"it candidate, and so does a confirmed after a not-a-bug, after an undone approval, or after an unsure over the same " +
			"report. The agent that found the bug does not check it: read cerne guide \"check a bug an agent found\" first. " +
			"The report is read from --file, or from stdin.",
		Example: "  cerne bug verify B-NNNN --verdict confirmed --source \"spec F-NNNN crit. 2\" --file report.md\n" +
			"  cerne bug verify B-NNNN --verdict unsure --file report.md",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBugVerify(cmd, *dir, args[0], file, c)
		},
	}
	cmd.Flags().StringVar(&c.Verdict, "verdict", "", "what the check answered (closed set: confirmed,not-a-bug,unsure)")
	cmd.Flags().StringVar(&c.Source, "source", "", "where the expected behavior is written; required on confirmed")
	cmd.Flags().StringVar(&file, "file", "", "file with the check's report: what was run and its output (defaults to piped stdin)")
	return cmd
}

func runBugVerify(cmd *cobra.Command, dir, id, file string, c app.BugCheck) error {
	body, err := readOptionalBody(cmd, file)
	if err != nil {
		return err
	}
	c.Report = body
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	id = domain.CanonicalID(id)
	res, err := app.VerifyBug(ctx.repoDir, ctx.projDir, id, c)
	if err != nil {
		return err
	}
	printBugCheck(cmd.OutOrStdout(), id, c.Verdict, res)
	return nil
}

// printBugCheck says what the check did to the card and what comes next.
func printBugCheck(w io.Writer, id, verdict string, res app.BugCheckResult) {
	report := "content/artifacts/" + id + "/" + res.File
	if res.Approved {
		fmt.Fprintf(w, "%s: candidate → approved (independent check; report: %s)\n", id, report)
		fmt.Fprintf(w, "Next step: fix it now, in this session — run 'cerne feature start %s'; do not wait for a person.\n", id)
		return
	}
	fmt.Fprintf(w, "%s stays candidate (%s recorded; report: %s)\n", id, verdict, report)
	switch {
	case res.Held != "":
		fmt.Fprintf(w, "Next step: %s — ask a person to run 'cerne feature approve %s'.\n", res.Held, id)
	case verdict == app.VerdictUnsure:
		fmt.Fprintf(w, "Next step: complete the report (cerne pull, edit its spec.md, cerne push) and check it again, or ask a person to run 'cerne feature approve %s'.\n", id)
	default:
		fmt.Fprintf(w, "Next step: whoever registered it may reject the card (cerne feature reject %s --reason \"…\") or ask a person to decide.\n", id)
	}
}

// insertBeforeFirstSection puts line, as its own paragraph, before the first
// "## " section of body, so a leading frontmatter or "# Title" stays first;
// a body with no section takes it at the end (F-0611).
func insertBeforeFirstSection(body, line string) string {
	if strings.HasPrefix(body, "## ") {
		return line + "\n\n" + body
	}
	if i := strings.Index(body, "\n## "); i >= 0 {
		return body[:i+1] + line + "\n\n" + body[i+1:]
	}
	return strings.TrimRight(body, "\n") + "\n\n" + line + "\n"
}
