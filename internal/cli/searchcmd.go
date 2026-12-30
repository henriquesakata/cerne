package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
)

func newSearchCmd() *cobra.Command {
	var dir, base string
	var limit int
	var asJSON, perDoc, worksOnly, details, history bool
	cmd := &cobra.Command{
		Use:   "search <query>",
		Short: "Full-text search over what the project still follows (--history: what it abandoned too)",
		Long:  "Full-text search. What the project abandoned (superseded, rejected, obsolete, retired) is left out; when some of it matches,\none line says how much, what replaced it and the command that lists it: --history. Searching an id always finds it.\nThe answer is a summary: up to 3 entries in force, then the best other results of any kind (5, or --limit),\nthen what else is in force, one line each, and the active works. Read one with 'cerne show <id>'; --details prints snippets and the whole answer.\nMatching works (W-) are listed after the results; --works lists only them, so it answers \"is someone already on this?\".\nWith linked bases, each base that has an answer gets its own group of the notes, decisions, runbooks, references and research in force,\nup to 3 lines per base and 6 in all, ids as <base>:<id>; --base <name> searches that base alone, without those limits.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSearch(cmd, dir, args[0], base, limit, asJSON, perDoc, worksOnly, details, history)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().IntVar(&limit, "limit", defaultSearchLimit, "maximum number of results (entities; documents with --per-doc); the summary lists 5 unless it is given")
	cmd.Flags().BoolVar(&perDoc, "per-doc", false, "one line per document instead of per entity")
	cmd.Flags().BoolVar(&worksOnly, "works", false, "list only the works (W-) that match, up to 50: is someone already on this?")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	cmd.Flags().BoolVar(&details, "details", false, "the whole answer, with snippets, matching documents and every listed work")
	cmd.Flags().BoolVar(&history, "history", false, "also what the project abandoned (superseded, rejected, obsolete, retired), with its state and what replaced it")
	cmd.Flags().StringVar(&base, "base", "", "search one linked base only, with no limit on its lines")
	cmd.MarkFlagsMutuallyExclusive("details", "per-doc")
	cmd.MarkFlagsMutuallyExclusive("details", "works")
	return cmd
}

// searchHitJSON is the --json shape of a search hit. It mirrors the HTTP API's
// payload (internal/server's searchHit) so an agent gets the same JSON whether
// it queries via the CLI or the server.
type searchHitJSON struct {
	EntityID     string `json:"entity_id"`
	Kind         string `json:"kind"`
	Doc          string `json:"doc"`
	State        string `json:"state"`
	Title        string `json:"title"`
	Snippet      string `json:"snippet"`
	SupersededBy string `json:"superseded_by,omitempty"`
}

// entityHitJSON is the --json shape of an entity line (F-0367): a search hit
// plus the entity's matching documents, always present ([] when none).
type entityHitJSON struct {
	searchHitJSON
	Docs []string `json:"docs"`
}

// defaultSearchLimit is what --details, --json and --per-doc list; summaryLimit
// is the list of the summary, after the entries in force that open it (F-0720, F-0756).
const (
	defaultSearchLimit = 10
	summaryLimit       = app.SummaryLines
)

// maxWorkHits caps the works group (F-0408).
const maxWorkHits = 5

// maxWorksOnly caps the --works listing.
const maxWorksOnly = 50

// workHitJSON is the --json shape of a matching work.
type workHitJSON struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Actor string `json:"actor"`
	Title string `json:"title"`
}

// ensureIndex builds the local index when it is missing, or was built before
// works were indexed, saying so on out.
func ensureIndex(out io.Writer, repoDir, dbPath string) error {
	_, err := os.Stat(dbPath)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !index.HasWorks(dbPath)) {
		fmt.Fprintln(out, "Building index...")
		return app.RebuildIndex(repoDir, dbPath, priorSyncedAt(dbPath))
	}
	return err
}

// searchTail is what follows the results in the --json of a search.
type searchTail struct {
	Ideas          *app.IdeaNotice `json:"ideas,omitempty"` // F-0809: ideas on the subject, never among the results
	Broadened      bool            `json:"broadened,omitempty"`
	Swaps          []app.Swap      `json:"swaps,omitempty"`
	NothingInForce bool            `json:"nothing_in_force,omitempty"` // F-0742; --per-doc has no group
	WeakInForce    bool            `json:"weak_in_force,omitempty"`    // no entry of current covers most of the query (F-0750)
	IndexSyncedAt  *string         `json:"index_synced_at"`
	Works          []workHitJSON   `json:"works"`
	WorksTotal     int             `json:"works_total"`
	Abandoned      *abandonedJSON  `json:"abandoned,omitempty"` // left out (F-0746); absent with --history
	// Bases is the linked bases' groups (F-0764); absent without one.
	Bases []baseGroupJSON `json:"bases,omitempty"`
}

// printIdeaNotice closes a text answer with the ideas on its subject.
func printIdeaNotice(out io.Writer, asJSON bool, n *app.IdeaNotice) {
	if n == nil || asJSON {
		return
	}
	ids := strings.Join(n.IDs, ", ")
	if n.Total > len(n.IDs) {
		ids += fmt.Sprintf(" and %d more in cerne idea list", n.Total-len(n.IDs))
	}
	fmt.Fprintf(out, "\nIdeas on this subject, left out of the answer because nobody checked them yet: %s. Open one with '%s'.\n", ids, n.Command)
}

func runSearch(cmd *cobra.Command, dir, query, base string, limit int, asJSON, perDoc, worksOnly, details, history bool) (err error) {
	// Offline by design: search reads the cached clone and the local index,
	// never the remote. 'cerne pull' is the sync point that refreshes both.
	ctx, err := resolvePaths(dir)
	if err != nil {
		return err
	}
	defer func() { err = unwritableCacheErr(ctx.repoDir, ctx.cfg.Backend, err) }()
	dbPath, err := project.IndexPath(ctx.cfg.ProjectID)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	// The linked bases are read from the copies this machine has (F-0764).
	bases, notices := app.OpenBases(ctx.projDir)
	if name := baseTarget(bases, base, query); name != "" {
		for _, f := range []struct {
			flag string
			set  bool
		}{{"--works", worksOnly}, {"--per-doc", perDoc}, {"--history", history}} {
			if f.set {
				return fmt.Errorf("%w: %s is about this project's own documents, and a linked base answers with what it has in force; drop it or search without the base", errBaseFlag, f.flag)
			}
		}
		return runSearchBase(cmd, ctx.repoDir, bases, notices, name, query, limit, asJSON, details)
	}
	// In --json mode stdout must stay pure JSON, so build the index silently.
	building := out
	if asJSON {
		building = io.Discard
	}
	if err := ensureIndex(building, ctx.repoDir, dbPath); err != nil {
		return err
	}

	synced := indexSyncedAt(dbPath, ctx.repoDir)
	if !asJSON {
		warn := cmd.ErrOrStderr()
		if channel, _, _ := caller(cmd); channel != "cli" {
			warn = out // an MCP tool answers stdout alone
		}
		noteIndexAge(warn, ctx.cfg.Backend, synced)
	}

	if worksOnly {
		return printWorksOnly(out, dbPath, query, synced, asJSON)
	}

	// The summary lists summaryLimit entities (or --limit) after dropping the
	// group's, so it asks for enough, and for one more to know whether the
	// answer ends there; --details would show the first defaultSearchLimit.
	summary := !asJSON && !perDoc && !details
	listLimit, fetch, worksLimit := limit, limit, maxWorkHits
	if summary {
		if !cmd.Flags().Changed("limit") {
			listLimit = summaryLimit
		}
		if listLimit >= 0 { // negative is unlimited, as in --details
			fetch = max(listLimit+summaryLimit, defaultSearchLimit) + 1
		}
		worksLimit = maxWorksOnly // to pick the active ones
	}
	find := app.SearchLive
	if history {
		find = app.SearchWithGlossary
	}
	// The bases are queried beside the project's own index; --per-doc and
	// --history talk about the project alone.
	var groups []app.BaseGroup
	searched := make(chan struct{})
	go func() {
		defer close(searched)
		if !perDoc && !history && (len(bases) > 0 || len(notices) > 0) {
			groups = linkedGroups(cmd, bases, notices, query, baseLines, basesLines)
		}
	}()
	answer, err := find(ctx.repoDir, dbPath, query, fetch, perDoc)
	<-searched
	if err != nil {
		return err
	}
	projectCovers := len(answer.Current) > 0 && !answer.Weak
	before, after := splitGroups(groups, projectCovers)
	// Deferred first, so it closes the answer (F-0790).
	defer printAskedAll(out, query, asJSON || perDoc || history || projectCovers, bases, groups)
	ideas := app.RelatedIdeas(ctx.projDir, ctx.repoDir, query)
	defer printIdeaNotice(out, asJSON, ideas)
	baseShown, baseMatched := baseIDs(groups)
	results, broadened, swaps := answer.Results, answer.Broadened, answer.Swaps

	// The works group is a bonus: a failure to read it never fails the search.
	works, worksTotal, _ := index.SearchWorks(dbPath, query, worksLimit)

	if summary {
		full := results[:min(len(results), defaultSearchLimit)]
		opening, list, rest := answer.Shown(listLimit)
		active := 0
		for active < len(works) && works[active].State == string(domain.WorkActive) {
			active++
		}
		shownWorks := works[:min(active, maxWorkHits)]

		// The log's top is the list's; its count is what matched at all, so
		// "found nothing" keeps meaning nothing.
		var top []string
		for _, r := range list {
			top = append(top, r.EntityID)
		}
		for _, w := range shownWorks {
			top = append(top, w.ID)
		}
		matched := len(results)
		if listLimit >= 0 {
			matched = min(matched, max(listLimit, defaultSearchLimit))
		}
		n := max(matched+min(len(works), maxWorkHits), len(answer.Current), len(answer.Abandoned), baseCovered(groups))
		var order []string // the ids as read, for the reads by position
		if len(groups) > 0 {
			early, _ := baseIDs(before)
			late, _ := baseIDs(after)
			var between []string
			if projectCovers {
				between, late = late, nil
			}
			order = slices.Concat(early, resultIDs(opening), between, resultIDs(list), resultIDs(rest), workIDs(shownWorks), late)
		}
		recordSearch(cmd, ctx.repoDir, query, n, append(top, baseShown...), answer.Current, false, order...)

		printSwaps(out, swaps)
		if len(before) > 0 {
			fmt.Fprintln(out, baseBlocks(before, query, false, false))
		}
		if len(answer.Current) == 0 && len(results) == 0 && worksTotal == 0 {
			printNothingHere(out, query, answer.Abandoned, baseMatched)
		}
		uncovered := len(answer.Current) == 0 && (len(results) > 0 || worksTotal > 0)
		switch {
		case answer.Weak:
			fmt.Fprintln(out, inProject(weakNotice, before))
		case uncovered:
			fmt.Fprintln(out, inProject(nothingInForceNotice, before))
		default:
			printGroup(out, currentTitle, opening)
		}
		if projectCovers {
			printBasesAfter(out, after, query, false)
		}
		if len(list) > 0 {
			if len(answer.Current) > 0 || uncovered {
				fmt.Fprintln(out, "\nOther results:")
			}
			exact := slices.ContainsFunc(results, func(r index.EntityResult) bool { return !r.Partial })
			if broadened && list[0].Partial {
				if exact {
					fmt.Fprintln(out, partialNotice)
				} else {
					fmt.Fprintln(out, broadenedNotice)
				}
			}
			for i, r := range list {
				if r.Partial && i > 0 && !list[i-1].Partial {
					fmt.Fprintln(out, partialNotice)
				}
				fmt.Fprintln(out, summaryLine(r))
			}
		}
		if answer.Weak {
			printGroup(out, weakTitle, rest)
		} else {
			printGroup(out, restTitle, rest)
		}
		printWorks(out, shownWorks, len(shownWorks), query)
		if !projectCovers {
			printBasesAfter(out, after, query, false)
		}

		shown := map[string]bool{}
		for _, r := range slices.Concat(opening, list, rest) {
			shown[r.EntityID] = true
		}
		left, beyond := 0, 0 // what --details adds, and what matched past it, as far as fetched
		for i, r := range results {
			switch {
			case shown[r.EntityID]:
			case i < len(full):
				left++
			default:
				beyond++
			}
		}
		printSummaryLeftOut(out, query, left, beyond, listLimit, active-len(shownWorks), worksTotal-active, worksTotal > maxWorkHits, history)
		printAbandoned(out, ctx.repoDir, query, "", summaryLimit, len(swaps) > 0, answer.Abandoned, shown)
		return nil
	}

	// The log counts what the search showed: entities, then the works listed.
	top := append(resultIDs(results), workIDs(works)...)
	shown := map[string]bool{}
	for _, r := range slices.Concat(results, answer.Current) {
		shown[r.EntityID] = true
	}
	var order []string // the ids as read, for the reads by position
	if len(groups) > 0 {
		early, _ := baseIDs(before)
		late, _ := baseIDs(after)
		current, listed, worked := resultIDs(answer.Current), resultIDs(results), workIDs(works)
		switch {
		case asJSON && len(before) > 0:
			order = slices.Concat(early, late, listed, current, worked)
		case asJSON && projectCovers:
			order = slices.Concat(current, listed, worked, late)
		case projectCovers:
			order = slices.Concat(current, late, listed, worked)
		default:
			order = slices.Concat(early, listed, current, worked, late)
		}
	}
	recordSearch(cmd, ctx.repoDir, query, max(len(top), len(answer.Current), len(answer.Abandoned), baseCovered(groups)), append(top, baseShown...), answer.Current, details, order...)

	if asJSON {
		hits := make([]searchHitJSON, len(results))
		entities := make([]entityHitJSON, len(results))
		for i, r := range results {
			hits[i] = searchHitJSON{
				EntityID:     r.EntityID,
				Kind:         r.Kind,
				Doc:          r.Doc,
				State:        r.State,
				Title:        r.Title,
				Snippet:      r.Snippet,
				SupersededBy: r.SupersededBy,
			}
			entities[i] = entityHitJSON{hits[i], r.Docs}
		}
		current := make([]entityHitJSON, len(answer.Current))
		for i, r := range answer.Current {
			current[i] = entityHitJSON{searchHitJSON{r.EntityID, r.Kind, r.Doc, r.State, r.Title, r.Snippet, r.SupersededBy}, r.Docs}
		}
		var payload any = entities
		if perDoc {
			payload = hits
		}
		var abandoned *abandonedJSON
		if !history {
			abandoned = &abandonedJSON{len(answer.Abandoned), app.Replacements(ctx.repoDir, answer.Abandoned, shown)}
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		rest := searchTail{ideas, broadened, swaps, !perDoc && len(current) == 0, answer.Weak, syncedAtJSON(synced), workHitsJSON(works), worksTotal, abandoned, baseGroupsJSON(append(before, after...), query)}
		if len(before) > 0 { // a base that alone covers the question is read first
			first := rest.Bases
			rest.Bases = nil
			return enc.Encode(struct {
				Bases   []baseGroupJSON `json:"bases"`
				Results any             `json:"results"`
				Current []entityHitJSON `json:"current"`
				searchTail
			}{first, payload, current, rest})
		}
		if answer.Weak { // what is read first comes first, as in the text
			return enc.Encode(struct {
				Results any             `json:"results"`
				Current []entityHitJSON `json:"current"`
				searchTail
			}{payload, current, rest})
		}
		return enc.Encode(struct {
			Current []entityHitJSON `json:"current"` // the group in force (F-0720)
			Results any             `json:"results"`
			searchTail
		}{current, payload, rest})
	}

	more := ""
	if details {
		more = " --details"
	} else if perDoc {
		more = " --per-doc"
	}
	defer func() {
		printAbandoned(out, ctx.repoDir, query, more, defaultSearchLimit, perDoc || len(swaps) > 0, answer.Abandoned, shown)
	}()
	if details && len(answer.Current) > 0 && !answer.Weak {
		printGroup(out, currentTitle, answer.Current)
		if len(after) > 0 {
			printBasesAfter(out, after, query, true)
		}
		fmt.Fprintln(out)
	}
	printSwaps(out, swaps)
	if len(before) > 0 {
		fmt.Fprintln(out, baseBlocks(before, query, details, false))
	}
	if !projectCovers {
		defer func() { printBasesAfter(out, after, query, details) }()
	}
	weak := func() {
		if answer.Weak {
			_, _, rest := answer.Shown(-1)
			printGroup(out, weakTitle, rest)
		}
	}
	uncovered := !perDoc && len(answer.Current) == 0 && (len(results) > 0 || worksTotal > 0)
	if uncovered || answer.Weak {
		notice := nothingInForceNotice
		if answer.Weak {
			notice = weakNotice
		}
		fmt.Fprintln(out, inProject(notice, before))
		if len(results) > 0 {
			fmt.Fprintln(out, "\nOther results:")
		}
	}
	// After a base's group the results need their title, or they read as its own.
	if details && projectCovers && len(after) > 0 && len(results) > 0 {
		fmt.Fprintln(out, "Other results:")
	}
	if len(results) == 0 {
		if len(answer.Current) == 0 {
			printNothingHere(out, query, answer.Abandoned, baseMatched)
		}
		weak()
		printWorks(out, works, worksTotal, query)
		return nil
	}
	if broadened && (perDoc || results[0].Partial) {
		fmt.Fprintln(out, broadenedNotice)
	}
	for i, r := range results {
		if r.Partial && i > 0 && !results[i-1].Partial {
			fmt.Fprintln(out, partialNotice)
		}
		if perDoc {
			fmt.Fprintln(out, resultHeader(r.Result))
		} else {
			fmt.Fprintln(out, entityHeader(r))
		}
		if r.Snippet != "" {
			fmt.Fprintln(out, "  "+r.Snippet)
		}
	}
	weak()
	printWorks(out, works, worksTotal, query)
	return nil
}

// printWorksOnly is the --works listing.
func printWorksOnly(out io.Writer, dbPath, query string, synced *time.Time, asJSON bool) error {
	works, total, err := index.SearchWorks(dbPath, query, maxWorksOnly)
	if err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Works         []workHitJSON `json:"works"`
			WorksTotal    int           `json:"works_total"`
			IndexSyncedAt *string       `json:"index_synced_at"`
		}{workHitsJSON(works), total, syncedAtJSON(synced)})
	}
	if len(works) == 0 {
		fmt.Fprintf(out, "No works match \"%s\".\n", query)
		return nil
	}
	printWorks(out, works, total, "")
	return nil
}

const (
	nothingInForceNotice = "Nothing in force covers this search."
	weakNotice           = "Nothing in force covers most of this search."
	currentTitle         = "In force now:"
	restTitle            = "\nAlso in force:"
	weakTitle            = "\nIn force, loosely related:"
	broadenedNotice      = "No document has all the terms; showing those that have any."
	partialNotice        = "The lines below have only some of the terms."
)

func printSwaps(out io.Writer, swaps []app.Swap) {
	for _, s := range swaps {
		fmt.Fprintf(out, "Also searched with \"%s\" in place of \"%s\" (glossary note %s).\n", s.To, s.From, s.Note)
	}
}

// printGroup prints the group of knowledge in force, nothing when empty.
func printGroup(out io.Writer, title string, group []index.EntityResult) {
	if len(group) == 0 {
		return
	}
	fmt.Fprintln(out, title)
	for _, r := range group {
		fmt.Fprintln(out, summaryLine(r))
	}
}

// printSummaryLeftOut closes a summary that left something out: how much, the
// command that shows it, quoted to run as printed, and how to read one. The
// works go to --works when --details, which lists maxWorkHits, would not show
// them all. beyond counts results past what --details lists: the count is then
// a floor ("5+"), and when --details adds none the step is a larger --limit.
func printSummaryLeftOut(out io.Writer, query string, results, beyond, limit, active, closed int, manyWorks, history bool) {
	count := func(parts []string, n int, one, many string) []string {
		switch {
		case n == 1:
			return append(parts, "1 "+one)
		case n > 1:
			return append(parts, fmt.Sprintf("%d %s", n, many))
		}
		return parts
	}
	inDetails := count(nil, results, "more result", "more results")
	if beyond > 0 && results > 0 {
		inDetails = []string{fmt.Sprintf("%d+ more results", results)}
	}
	works := count(nil, active, "more active work", "more active works")
	works = count(works, closed, "closed work", "closed works")
	if !manyWorks {
		inDetails, works = append(inDetails, works...), nil
	}
	var steps []string
	step := func(parts []string, flag string) {
		if len(parts) == 0 {
			return
		}
		if history {
			flag = "--history " + flag
		}
		args := app.QuoteArg(query) + " " + flag
		if strings.HasPrefix(query, "-") {
			args = flag + " -- " + app.QuoteArg(query)
		}
		steps = append(steps, strings.Join(parts, " and ")+": cerne search "+args)
	}
	if beyond > 0 && results == 0 {
		step([]string{fmt.Sprintf("%d+ more results", beyond)}, fmt.Sprintf("--limit %d", 2*limit))
	}
	step(inDetails, "--details")
	step(works, "--works")
	if len(steps) > 0 {
		fmt.Fprintf(out, "%s; read one with cerne show <id>\n", strings.Join(steps, "; "))
	}
}

// abandonedJSON is what a search left out for being abandoned (F-0746).
type abandonedJSON struct {
	Count      int               `json:"count"`
	ReplacedBy []app.Replacement `json:"replaced_by"` // in force and not in the answer
}

// printNothing opens an answer with no entity in it.
func printNothing(out io.Writer, query string, abandoned []index.EntityResult) {
	if len(abandoned) > 0 {
		fmt.Fprintf(out, "Only abandoned results match \"%s\".\n", query)
		return
	}
	fmt.Fprintf(out, "Nothing found for \"%s\".\n", query)
}

func resultIDs(rs []index.EntityResult) []string {
	var ids []string
	for _, r := range rs {
		ids = append(ids, r.EntityID)
	}
	return ids
}

func workIDs(works []index.WorkResult) []string {
	var ids []string
	for _, w := range works {
		ids = append(ids, w.ID)
	}
	return ids
}

// printNothingHere is printNothing when a linked base holds something: the
// nothing is the project's alone.
func printNothingHere(out io.Writer, query string, abandoned []index.EntityResult, inBases int) {
	if inBases > 0 && len(abandoned) == 0 {
		fmt.Fprintf(out, "Nothing in this project matches \"%s\".\n", query)
		return
	}
	printNothing(out, query, abandoned)
}

// inProject narrows a "nothing in force" notice to the project when a base
// that covers the question was just printed.
func inProject(notice string, before []app.BaseGroup) string {
	if len(before) == 0 {
		return notice
	}
	return strings.Replace(notice, "in force covers", "in force in this project covers", 1)
}

// printBasesAfter prints the groups that follow the project's answer.
func printBasesAfter(out io.Writer, groups []app.BaseGroup, query string, details bool) {
	if len(groups) > 0 {
		fmt.Fprint(out, "\n"+baseBlocks(groups, query, details, false))
	}
}

// printAbandoned says how many abandoned entities matched and were left out,
// what replaced them when the answer does not show it, and the command that
// brings them: with a --limit when one of them comes after the lines listed
// by default. mixed is a list whose lines are not those Place counts: one per
// document, or two queries joined by a glossary swap.
func printAbandoned(out io.Writer, repoDir, query, more string, listed int, mixed bool, abandoned []index.EntityResult, shown map[string]bool) {
	if len(abandoned) == 0 {
		return
	}
	line := "1 abandoned result left out"
	if n := len(abandoned); n > 1 {
		line = fmt.Sprintf("%d abandoned results left out", n)
	}
	var by []string
	for _, r := range app.Replacements(repoDir, abandoned, shown) {
		by = append(by, r.ID+" "+r.Title)
	}
	if len(by) > 0 {
		line += " (replaced by " + strings.Join(by, "; ") + ")"
	}
	last := 0
	for _, r := range abandoned {
		last = max(last, r.Place)
	}
	if mixed {
		// ponytail: a guess wide enough for real answers; page the list if a
		// longer one ever hides an abandoned entity.
		last = max(last, 50)
	}
	if last > listed {
		more += fmt.Sprintf(" --limit %d", last)
	}
	args := app.QuoteArg(query) + " --history" + more
	if strings.HasPrefix(query, "-") {
		args = "--history" + more + " -- " + app.QuoteArg(query)
	}
	fmt.Fprintf(out, "%s: cerne search %s\n", line, args)
}

func workHitsJSON(works []index.WorkResult) []workHitJSON {
	hits := make([]workHitJSON, len(works))
	for i, w := range works {
		hits[i] = workHitJSON{w.ID, w.State, w.Actor, w.Title}
	}
	return hits
}

// printWorks lists the matching works after the entity results: "Is anyone on
// it already?" is a different question from "what do we know". When more match
// than are shown it says so; hintQuery, when set, adds how to list them all.
func printWorks(out io.Writer, works []index.WorkResult, total int, hintQuery string) {
	if len(works) == 0 {
		return
	}
	if hintQuery != "" {
		fmt.Fprintln(out, "\nWorks:")
	}
	for _, w := range works {
		fmt.Fprintf(out, "%s [%s] %s — %s\n", w.ID, w.State, w.Actor, w.Title)
	}
	if more := total - len(works); more > 0 {
		if hintQuery != "" {
			fmt.Fprintf(out, "… %d more works match — cerne search --works \"%s\"\n", more, hintQuery)
		} else {
			fmt.Fprintf(out, "… %d more works match — narrow the query\n", more)
		}
	}
}

// resultHeader renders one --per-doc hit header:
// "F-0007 [feature/spec] superseded → F-0009 — Bills (boletos)". Only
// feature rows show the lifecycle doc suffix; the arrow appears only on
// superseded entities.
func resultHeader(r index.Result) string {
	var b strings.Builder
	b.WriteString(r.EntityID + " [" + r.Kind)
	if r.Kind == "feature" && r.Doc != "" {
		b.WriteString("/" + r.Doc)
	}
	b.WriteString("] " + r.State)
	if r.SupersededBy != "" {
		b.WriteString(" → " + r.SupersededBy)
	}
	b.WriteString(" — " + r.Title)
	return b.String()
}

// summaryLine renders one entity of the summary (F-0720):
// "F-0007 [superseded → F-0009] Bills (boletos)". The arrow appears only on
// superseded entities; a research has no state, so no brackets.
func summaryLine(r index.EntityResult) string {
	if r.State == "" {
		return r.EntityID + " " + r.Title
	}
	line := r.EntityID + " [" + r.State
	if r.SupersededBy != "" {
		line += " → " + r.SupersededBy
	}
	return line + "] " + r.Title
}

// entityHeader is summaryLine with the matching documents (F-0367), only on
// features, whose docs are the lifecycle documents.
func entityHeader(r index.EntityResult) string {
	if r.Kind == "feature" && len(r.Docs) > 0 {
		return summaryLine(r) + " — " + strings.Join(r.Docs, ", ")
	}
	return summaryLine(r)
}
