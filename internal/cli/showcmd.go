package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrUnknownIDPrefix is returned by `cerne show` when a cerne_id's prefix maps
// to no known entity kind (F/D/R/N/RB/H/C/P/I).
var ErrUnknownIDPrefix = errors.New("unknown cerne_id prefix")

// ErrNoSuchDoc is returned by `cerne show --doc` when the requested document
// name is not one of a feature's slots, the entity is not a feature, or the
// slot holds no real content yet.
var ErrNoSuchDoc = errors.New("no such document")

// featureDocNames are the document slots a feature carries, in reading order.
var featureDocNames = []string{"spec", "plan", "result"}

// experienceDoc is the computed document --doc also reads (F-0720); it is no
// slot, so featureDocNames, which other outputs walk, leaves it out.
const experienceDoc = "experience"

// showResult is one resolved cerne_id: its kind, the loaded entity value, and
// any markdown content sections read straight from the backend store. Feature
// docs split into spec/plan/result; other kinds carry a single body (name "").
// pendingShow is how show presents a pending (F-0885): the stored entity plus
// the state of the feature it is promoted to, flat in the JSON as
// promoted_to_state.
type pendingShow struct {
	store.Pending
	PromotedToState domain.FeatureState `json:"promoted_to_state,omitempty"`
}

// ideaShow is how show presents an idea that sources or research inform
// (F-0389, F-0718): the stored entity plus both, lifted to informed_by and
// research in the JSON.
type ideaShow struct {
	store.Idea
	InformedBy []store.Reference `json:"-"`
	Research   []store.Research  `json:"-"`
}

// noteShow is how show presents a note that replaced others (F-0574): the
// stored entity plus the notes whose successor it is.
type noteShow struct {
	store.Note
	Supersedes []string `json:"supersedes,omitempty"`
	// Linked is what the note says of linked bases, under today's names
	// (F-0767): "candidate for: plat", "promoted to: plat:N-0136".
	Linked []string `json:"linked,omitempty"`
}

// researchShow is how show presents a research (F-0548): the stored entity
// plus what is computed from the rest of the backend — its sources (the
// references that inform it) and the later research that follows it.
type researchShow struct {
	store.Research
	Sources    []store.Reference    `json:"sources,omitempty"`
	FollowedBy []store.ResearchLink `json:"followed_by,omitempty"`
}

type showResult struct {
	kind    string
	entity  any
	content []showDoc
	// approvalStale is set for features only (F-0318): whether the approval
	// went stale (lint.SpecChangedAfterApproval).
	approvalStale *bool
	// holders are the works of another session or actor on an in-development
	// or approved feature (F-0650, F-0674).
	holders []app.Holder
	// amendments are a feature's spec/plan amends, newest first (F-0338).
	amendments []amendmentJSON
	// writes are a feature's recorded document writes, oldest first (F-0375).
	writes []app.DocWrite
	// enforced are the checks marked in the code for a note or decision (F-0754).
	enforced []app.Enforcement
	// asked are the person's words a feature was asked with (F-0810).
	asked string
	// handoff is the pending one the card waits for (F-0811), when no holder
	// line names it.
	handoff *app.CardHandoff
}

// amendmentJSON is one amend of a feature's spec or plan: the revision that
// keeps the replaced text, when, by whom and why (the feature.doc_edited event).
type amendmentJSON struct {
	Doc    string    `json:"doc"`
	Rev    int       `json:"rev"`
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Reason string    `json:"reason"`
	Merged string    `json:"merged,omitempty"` // the version --merge brought in (F-0719)
}

// addAmendments reads the amend events of feature id (feature.doc_edited with
// a rev) newest first and, when there is any, adds them with the
// `## amendments` block and the hint to read a revision.
func (r *showResult) addAmendments(repoDir, id string) error {
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		return err
	}
	var lines []string
	for i := len(evs) - 1; i >= 0; i-- {
		ev := evs[i]
		rev, err := strconv.Atoi(ev.Payload["rev"])
		if ev.EntityID != id || ev.Type != "feature.doc_edited" || err != nil {
			continue
		}
		a := amendmentJSON{ev.Payload["doc"], rev, ev.At, ev.Actor, ev.Payload["reason"], ev.Payload["merged"]}
		r.amendments = append(r.amendments, a)
		lines = append(lines, fmt.Sprintf("%s r%d · %s · %s · %s", a.Doc, a.Rev, a.At.Format(time.DateOnly), a.Actor, a.Reason))
		if a.Merged != "" {
			lines[len(lines)-1] += " · merged with " + a.Merged
		}
	}
	if len(lines) > 0 {
		lines = append(lines, "read one: cerne show "+id+" --doc <doc> --rev N")
		r.content = append(r.content, showDoc{name: "amendments", body: strings.Join(lines, "\n")})
	}
	return nil
}

type showDoc struct {
	name string // "spec"/"plan"/"result" for features; "" for single-body kinds
	body string
}

func newShowCmd() *cobra.Command {
	var dir, doc string
	var asJSON, consolidated, all bool
	var rev int
	cmd := &cobra.Command{
		Use:   "show <cerne_id>...",
		Short: "Show any entity (feature, decision, reference, note, runbook, historical, pending, idea, research, work, handoff) or a lessons page by id",
		Long: "Resolves a cerne_id by its prefix (F-/E-/T-/B-/D-/R-/N-/RB-/H-/C-/P-/I-/Q-/W-/HO-) and prints the metadata plus the entity's " +
			"markdown body, read straight from the backend (store) — works for any entity, including " +
			"already-implemented features that are not materialized in '.docs/'. A feature prints the document " +
			"of its stage (the spec, then the plan, in development) and names the others; an implemented or done one comes summarised (its Result section, its " +
			"experience, a line per document). --doc prints one document whole (spec|plan|result), --all every one, and " +
			"--json is machine output with every document. wiki:lessons/<component> prints the lessons page of a component. " +
			"An id with a base name before a colon (plat:N-0136) opens that note, decision, runbook, reference or research " +
			"of a linked base (cerne backend link), read only. Several ids, or several documents (--doc spec,plan), print in the order " +
			"asked, each as it would alone; one that fails does not stop the others, and with --json more than one is an array.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return readEach(cmd, args, docList(doc), asJSON, func(id, doc string) error {
				return showOne(cmd, dir, id, showOpts{doc, asJSON, all, consolidated, rev})
			})
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "feature only: print every document (spec, plan, result), not just the one of its stage")
	cmd.Flags().BoolVar(&consolidated, "consolidated", false, "runbook only: the body with each erratum placed at the step it changes (read-only)")
	legacyFlag(cmd.Flags(), "consolidated", "consolidado") // pt-BR alias, hidden (B-0015)
	cmd.Flags().IntVar(&rev, "rev", 0, "print revision N: of a runbook's body (the one before each errata merge stays readable), with --doc spec|plan of a feature document (the one before each amend), or of a handoff's content (the one before each handoff amend)")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().Bool(noReadLogFlag, false, "a read cerne runs on its own: not logged as the agent's (F-0602)")
	_ = cmd.Flags().MarkHidden(noReadLogFlag)
	cmd.Flags().StringVar(&doc, "doc", "", "print only these feature documents, raw, comma-separated: "+strings.Join(featureDocNames, "|")+"|"+experienceDoc)
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output (entity + content)")
	return cmd
}

// showOne is show of one id and one document.
func showOne(cmd *cobra.Command, dir, id string, o showOpts) error {
	if base, bare, ok := domain.SplitQualifiedID(id); ok {
		if handled, err := runShowQualified(cmd, dir, base, bare, o); handled {
			return err
		}
	}
	revSet := cmd.Flags().Changed("rev")
	kind, _ := kindForID(strings.ToUpper(strings.TrimSpace(id)))
	if revSet && kind == "feature" {
		if o.all {
			return errors.New("--rev prints one document revision: --all does not apply")
		}
		if o.consolidated || o.asJSON {
			return errors.New("--rev prints a feature document revision as text: --consolidated and --json do not apply")
		}
		return runShowDocRevision(cmd, dir, id, o.doc, o.rev)
	}
	if revSet && kind == "handoff" {
		if o.all || o.consolidated || o.asJSON || o.doc != "" {
			return errors.New("--rev prints a handoff revision as text: --all, --consolidated, --json and --doc do not apply")
		}
		return runShowHandoffRevision(cmd, dir, id, o.rev)
	}
	if o.consolidated || o.rev != 0 {
		if o.consolidated && o.rev != 0 {
			return errors.New("--consolidated and --rev are alternatives: pick one")
		}
		if o.asJSON || o.doc != "" {
			return errors.New("--consolidated and --rev print the runbook body as text: --json and --doc do not apply")
		}
		return runShowRunbookView(cmd, dir, id, o.consolidated, o.rev)
	}
	return runShow(cmd, dir, id, o.doc, o.asJSON, o.all)
}

// runShowDocRevision prints revision rev of a feature's spec or plan raw, byte
// for byte (F-0338): the text before each amend, or the current one at K+1.
func runShowDocRevision(cmd *cobra.Command, dir, id, doc string, rev int) error {
	if doc != "spec" && doc != "plan" {
		return fmt.Errorf("%w: --rev on a feature reads a spec or plan revision: pass --doc spec or --doc plan", ErrNoSuchDoc)
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	id = strings.ToUpper(strings.TrimSpace(id))
	if _, err := store.LoadFeature(ctx.repoDir, id); err != nil {
		return fmt.Errorf("feature %s: %w", id, err)
	}
	recordRead(cmd, ctx.repoDir, id)
	k, err := store.CountDocRevisions(ctx.repoDir, id, doc)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(ctx.repoDir, "content", "features", id, doc+".md")); k == 0 && errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s has no %s and no revisions of it", id, doc)
	}
	if rev < 1 {
		return fmt.Errorf("%s %s has revisions 1..%d, no revision %d", id, doc, k+1, rev)
	}
	body, err := store.LoadDocRevision(ctx.repoDir, id, doc, rev)
	if err != nil {
		return err
	}
	fmt.Fprint(cmd.OutOrStdout(), body)
	return nil
}

// runShowHandoffRevision prints revision rev of a handoff's content raw
// (F-0679): the content before each `handoff amend`, or the current one at K+1.
func runShowHandoffRevision(cmd *cobra.Command, dir, id string, rev int) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	id = strings.ToUpper(strings.TrimSpace(id))
	if _, err := store.LoadHandoff(ctx.repoDir, id); err != nil {
		return fmt.Errorf("handoff %s: %w", id, err)
	}
	recordRead(cmd, ctx.repoDir, id)
	body, err := store.LoadDocRevision(ctx.repoDir, id, "", rev)
	if err != nil {
		return err
	}
	fmt.Fprint(cmd.OutOrStdout(), body)
	return nil
}

// runShow prints id. Without all, a feature's text is narrowed to the document
// of its stage (stageView); --doc and --json are never narrowed.
func runShow(cmd *cobra.Command, dir, id, doc string, asJSON, all bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	// The amends, the writers and the experience of a card each read the event
	// log: it is read once (B-0189). Also inside cerne mcp, as in cerne context.
	defer store.Remember()()
	if component, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(id)), index.LessonsPrefix); ok {
		return showLessons(cmd, ctx, component, asJSON)
	}
	id = strings.ToUpper(strings.TrimSpace(id)) // ids are stored upper-case: i-0001 is I-0001
	return showEntity(cmd, ctx, id, doc, asJSON, all, nil)
}

// showEntity is runShow past the project: ctx.repoDir is the project's clone,
// or the copy of the linked base base names, where nothing of this project
// applies (its reads are logged by the caller, its code marks no check).
func showEntity(cmd *cobra.Command, ctx projCtx, id, doc string, asJSON, all bool, base *showBaseJSON) error {
	res, err := resolveEntity(ctx.repoDir, id)
	if err != nil {
		return err
	}
	if base == nil {
		recordRead(cmd, ctx.repoDir, id)
		if res.kind == "note" {
			recordNoteUse(cmd, ctx.repoDir, id)
		}
	}
	if res.kind == "feature" {
		// F-0338: the amends of the spec and plan, after the documents and before
		// the errata — the lines, never the replaced bodies (read with --rev).
		if err := res.addAmendments(ctx.repoDir, id); err != nil {
			return err
		}
		if res.writes, err = app.DocWrites(ctx.repoDir, id); err != nil {
			return err
		}
		// F-0612: what the spec changed since the previous delivery, for the
		// review of the new one.
		if f, ok := res.entity.(store.Feature); ok {
			if delivered, current, rev, ok := app.DeliveryDelta(ctx.repoDir, f); ok {
				res.content = append(res.content, showDoc{name: fmt.Sprintf("spec changed since the previous delivery (rev %d)", rev), body: app.SpecLineDiff(delivered, current)})
			}
		}
	}
	if slices.Contains([]string{"note", "runbook", "decision", "research"}, res.kind) { // F-0621, F-0670
		if res.writes, err = app.EntityWrites(ctx.repoDir, id); err != nil {
			return err
		}
	}
	if res.kind == "note" || res.kind == "decision" {
		res.addProject(ctx, id, base != nil)
	}
	er, err := store.LoadErrata(ctx.repoDir, id)
	if err != nil {
		return err
	}
	errBody := strings.TrimSpace(string(stripLeadingFrontmatter([]byte(er))))
	// F-0351: a runbook's items already folded into the body show as one line,
	// not again in full; read-only, the errata file is never rewritten.
	var merged []mergedErrataJSON
	earlier := 0
	if res.kind == "runbook" {
		if merged, err = mergedErrata(ctx.repoDir, id, store.ParseErrataItems(er)); err != nil {
			return err
		}
		if len(merged) > 0 {
			byItem := map[string]mergedErrataJSON{}
			for _, m := range merged {
				byItem[m.Item] = m
			}
			errBody = store.ReplaceMerged(errBody, func(it store.ErrataItem) string {
				return byItem[it.ID].line()
			})
			// the way back to the body the first listed merge replaced, said once
			for _, m := range merged {
				if m.Revision > 1 && (earlier == 0 || m.Revision-1 < earlier) {
					earlier = m.Revision - 1
				}
			}
			if earlier > 0 {
				errBody += fmt.Sprintf("\n\nearlier body: 'cerne show %s --rev %d'", id, earlier)
			}
		}
	}
	if errBody != "" {
		res.content = append(res.content, showDoc{name: "errata", body: errBody})
	}
	// F-0345: a runbook's errata items not yet folded into the body, and those
	// with no step; nil while nothing is open.
	var openErrata, steplessErrata *int
	if res.kind == "runbook" {
		var open, stepless int
		for _, it := range store.ParseErrataItems(er) {
			if it.Open() {
				open++
				if it.Target == "" {
					stepless++
				}
			}
		}
		if open > 0 {
			openErrata, steplessErrata = &open, &stepless
		}
	}
	// F-0368 crit. 9: a work's handoffs — passed on by it or taken into it —
	// with their state; the F-0339 entries after them, as legacy.
	var handoffs []store.HandoffEntry
	var records []store.Handoff
	var workLog []store.LogEntry
	if res.kind == "work" {
		// F-0397: the decisions recorded on the work, in the reader's zone.
		var err error
		if workLog, err = store.LoadLog(ctx.repoDir, id); err != nil {
			return err
		}
		if body := strings.TrimSpace(app.RenderWorkLog(workLog) + "\n" + app.QueuedLogText(ctx.repoDir, id)); body != "" {
			res.content = append(res.content, showDoc{name: "log", body: body})
		}
		// F-0635: the research that concludes the work.
		research, err := app.ResearchInforming(ctx.repoDir, id)
		if err != nil {
			return err
		}
		var qs []string
		for _, q := range research {
			qs = append(qs, q.ID+"  "+q.Title)
		}
		if len(qs) > 0 {
			res.content = append(res.content, showDoc{name: "research", body: strings.Join(qs, "\n")})
		}
		all, err := store.LoadAllHandoffs(ctx.repoDir)
		if err != nil {
			return err
		}
		var lines []string
		for _, h := range all {
			if h.FromWork == id || h.TakenWork == id {
				records = append(records, h)
				lines = append(lines, h.Line(res.entity.(store.Work).Title, handoffNow()))
			}
		}
		if len(lines) > 0 {
			res.content = append(res.content, showDoc{name: "handoffs", body: strings.Join(lines, "\n")})
		}
		if handoffs, err = store.LoadHandoffs(ctx.repoDir, id); err != nil {
			return err
		}
		var parts []string
		for _, h := range handoffs {
			parts = append(parts, h.String())
		}
		if len(parts) > 0 {
			res.content = append(res.content, showDoc{name: "legacy handoffs", body: strings.Join(parts, "\n\n")})
		}
	}
	if f, ok := res.entity.(store.Feature); ok {
		res.readCard(ctx.repoDir, f)
	}
	if res.kind == "feature" {
		// Backlink (F-0322): the delivery lists the debts it left open.
		pendings, err := store.LoadAllPendings(ctx.repoDir)
		if err != nil {
			return err
		}
		var lines, pays []string
		for _, p := range pendings {
			if p.From == id && p.State == domain.PendingOpen {
				lines = append(lines, p.ID+"  "+p.Title)
			}
			// F-0885: and the debts it pays, in whatever state each stands.
			if p.PromotedTo == id {
				pays = append(pays, fmt.Sprintf("%s  [%s]  %s", p.ID, p.State, p.Title))
			}
		}
		if len(lines) > 0 {
			res.content = append(res.content, showDoc{name: "pending", body: strings.Join(lines, "\n")})
		}
		if len(pays) > 0 {
			res.content = append(res.content, showDoc{name: "pays", body: strings.Join(pays, "\n")})
		}
	}
	if p, ok := res.entity.(store.Pending); ok {
		// F-0885: the forward link says how the feature that pays it stands.
		ps := pendingShow{Pending: p}
		if p.PromotedTo != "" {
			if f, err := store.LoadFeature(ctx.repoDir, p.PromotedTo); err == nil {
				ps.PromotedToState = f.State
			}
		}
		res.entity = ps
	}
	if i, ok := res.entity.(store.Idea); ok {
		// F-0389: the sources that motivated the idea, as the feature page shows them.
		refs, err := app.ReferencesInforming(ctx.repoDir, id)
		if err != nil {
			return err
		}
		if len(refs) > 0 {
			var lines []string
			for _, r := range refs {
				line := strings.TrimSpace(fmt.Sprintf("%s  %s  %s", r.ID, r.Title, r.URL))
				if r.State != domain.ReferenceCurrent {
					line += " (retired)"
				}
				lines = append(lines, line)
			}
			res.content = append(res.content, showDoc{name: "informed by", body: strings.Join(lines, "\n")})
		}
		// F-0718: the research that tested it; an unreadable one is left out.
		all, err := store.LoadReadableResearch(ctx.repoDir)
		if err != nil {
			return err
		}
		research := app.NewestInforming(all, id)
		if len(research) > 0 {
			var lines []string
			for _, q := range research {
				lines = append(lines, fmt.Sprintf("%s  %s  %s", q.ID, q.CreatedAt.Format(time.DateOnly), q.Title))
			}
			res.content = append(res.content, showDoc{name: "research", body: strings.Join(lines, "\n")})
		}
		if len(refs) > 0 || len(research) > 0 {
			res.entity = ideaShow{Idea: i, InformedBy: refs, Research: research}
		}
	}
	if res.kind == "idea" || res.kind == "handoff" {
		// C20: the idea's own trail, from the raw log — idea.* never reaches
		// the funnel's ReadEvents (History, heatmap). F-0679: a handoff's too,
		// with how to read the content an amend replaced.
		evs, err := store.ReadAllEvents(ctx.repoDir)
		if err != nil {
			return err
		}
		var lines []string
		revised := false
		for _, ev := range evs {
			if ev.EntityID != id {
				continue
			}
			line := fmt.Sprintf("%s  %s  %s", ev.At.Format(time.RFC3339), ev.Type, ev.Actor)
			for _, k := range slices.Sorted(maps.Keys(ev.Payload)) {
				line += fmt.Sprintf("  %s=%s", k, ev.Payload[k])
			}
			lines = append(lines, line)
			revised = revised || ev.Type == "handoff.amended" && ev.Payload["rev"] != ""
		}
		if revised {
			lines = append(lines, "read one: cerne show "+id+" --rev N")
		}
		if len(lines) > 0 {
			res.content = append(res.content, showDoc{name: "history", body: strings.Join(lines, "\n")})
		}
	}
	w := cmd.OutOrStdout()
	if doc != "" {
		// F-0720: the experience is computed, not a file of the card.
		if doc == experienceDoc && res.kind == "feature" {
			d, err := app.ExperienceOf(ctx.repoDir, id)
			if errors.Is(err, app.ErrNoExperience) {
				return fmt.Errorf("%s --doc %s: %w: %s has no measured experience", id, doc, ErrNoSuchDoc, id)
			} else if err != nil {
				return err
			}
			res.content = append(res.content, showDoc{name: experienceDoc, body: d.Text})
		}
		if err := res.selectDoc(doc); err != nil {
			return fmt.Errorf("%s --doc %s: %w", id, doc, err)
		}
		if !asJSON && doc == experienceDoc { // no file, so no draft base
			fmt.Fprint(w, res.content[0].body)
			return nil
		}
		if !asJSON {
			// F-0714: the draft says which version it starts from, by the file's
			// bytes; text and version come from this one read.
			stored, err := readDocFile(app.FeatureDocPath(ctx.repoDir, id, doc+".md"))
			if err != nil {
				return err
			}
			fmt.Fprintf(w, "%s\n", app.AddDraftBase(strings.TrimRight(string(stored), "\n"), stored))
			return nil
		}
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		j := res.toJSON(handoffs)
		j.HandoffRecords = records
		j.Log = workLog
		j.OpenErrata, j.SteplessErrata = openErrata, steplessErrata
		j.MergedErrata, j.EarlierBodyRev = merged, earlier
		j.Base = base
		return enc.Encode(j)
	}
	if f, ok := res.entity.(store.Feature); ok && !all {
		res.defaultView(ctx.repoDir, id, f.State)
	}
	if openErrata != nil { // say where the version that applies is
		fmt.Fprintf(w, "%d open errata item(s) (%d without a step). What applies now: cerne show %s --consolidated\n", *openErrata, *steplessErrata, id)
	}
	res.renderText(w)
	return nil
}

// stageView narrows a feature's documents to those of its stage (F-0338,
// app.StageDocs, the rule cerne context shares). The blocks stay; the
// documents left out close the show as one line, with their sizes and how to
// read them.
func (r *showResult) stageView(state domain.FeatureState, id string) {
	var present []string
	for _, d := range r.content {
		present = append(present, d.name)
	}
	pick := app.StageDocs(state, present)
	var kept []showDoc
	docs := map[string]string{}
	for _, d := range r.content {
		if !slices.Contains(pick, d.name) && slices.Contains(featureDocNames, d.name) {
			docs[d.name] = d.body
			continue
		}
		kept = append(kept, d)
	}
	if line := app.OtherDocsLine(id, app.OtherDocs(pick, docs)); line != "" {
		kept = append(kept, showDoc{"", line})
	}
	r.content = kept
}

// selectDoc narrows the result to the single named feature document, failing
// when the name is not a feature slot, the entity is not a feature, or the slot
// has no real content.
func (r *showResult) selectDoc(name string) error {
	if r.kind != "feature" {
		article := "a"
		if strings.ContainsRune("aeiou", rune(r.kind[0])) {
			article = "an"
		}
		return fmt.Errorf("%w: only features have spec/plan/result documents (this is %s %s)", ErrNoSuchDoc, article, r.kind)
	}
	if name != experienceDoc && !slices.Contains(featureDocNames, name) {
		return fmt.Errorf("%w: valid: %s, %s", ErrNoSuchDoc, strings.Join(featureDocNames, ", "), experienceDoc)
	}
	for _, d := range r.content {
		if d.name == name {
			r.content = []showDoc{d}
			return nil
		}
	}
	return fmt.Errorf("%w: not written yet", ErrNoSuchDoc)
}

// kindForID maps a cerne_id to its entity kind by the prefix before the first
// dash. RB is matched as a whole token (the dash split makes it unambiguous
// against R).
func kindForID(id string) (string, bool) {
	i := strings.IndexByte(id, '-')
	if i <= 0 {
		return "", false
	}
	if domain.IsFeatureID(id) {
		return "feature", true
	}
	switch id[:i] {
	case "D":
		return "decision", true
	case "R":
		return "reference", true
	case "N":
		return "note", true
	case "RB":
		return "runbook", true
	case "H":
		return "historical", true
	case "C":
		return "capability", true
	case "P":
		return "pending", true
	case "I":
		return "idea", true
	case "Q":
		return "research", true
	case "W":
		return "work", true
	case "HO":
		return "handoff", true
	case "CV":
		return "caveat", true
	}
	return "", false
}

// resolveEntity loads the entity for id and gathers its content. History is
// included by construction: the loaders read every entity regardless of state.
func resolveEntity(repoDir, id string) (showResult, error) {
	kind, ok := kindForID(id)
	if !ok {
		return showResult{}, fmt.Errorf("%q: %w", id, ErrUnknownIDPrefix)
	}
	switch kind {
	case "feature":
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("feature %s: %w", id, err)
		}
		return showResult{kind, f, featureContent(repoDir, id), nil, nil, nil, nil, nil, "", nil}, nil
	case "decision":
		d, err := store.LoadDecision(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("decision %s: %w", id, err)
		}
		return showResult{kind, d, singleContent(repoDir, "decisions", id), nil, nil, nil, nil, nil, "", nil}, nil
	case "reference":
		r, err := store.LoadReference(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("reference %s: %w", id, err)
		}
		return showResult{kind, r, singleContent(repoDir, "references", id), nil, nil, nil, nil, nil, "", nil}, nil
	case "note":
		n, err := store.LoadNote(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("note %s: %w", id, err)
		}
		var entity any = n
		if all, err := store.LoadAllNotes(repoDir); err == nil {
			var from []string
			for _, o := range all {
				if o.SupersededBy == id {
					from = append(from, o.ID)
				}
			}
			if len(from) > 0 {
				entity = noteShow{Note: n, Supersedes: from}
			}
		}
		return showResult{kind, entity, singleContent(repoDir, "notes", id), nil, nil, nil, nil, nil, "", nil}, nil
	case "runbook":
		rb, err := store.LoadRunbook(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("runbook %s: %w", id, err)
		}
		return showResult{kind, rb, singleContent(repoDir, "runbooks", id), nil, nil, nil, nil, nil, "", nil}, nil
	case "historical":
		h, err := store.LoadHistorical(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("historical %s: %w", id, err)
		}
		return showResult{kind, h, nil, nil, nil, nil, nil, nil, "", nil}, nil
	case "capability":
		c, err := store.LoadCapability(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("capability %s: %w", id, err)
		}
		return showResult{kind, c, nil, nil, nil, nil, nil, nil, "", nil}, nil
	case "pending":
		p, err := store.LoadPending(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("pending %s: %w", id, err)
		}
		var content []showDoc
		if p.Body != "" {
			content = []showDoc{{"", p.Body}}
		}
		return showResult{kind, p, content, nil, nil, nil, nil, nil, "", nil}, nil
	case "caveat":
		c, err := store.LoadCaveat(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("caveat %s: %w", id, err)
		}
		var content []showDoc
		if c.Body != "" {
			content = []showDoc{{"", c.Body}}
		}
		return showResult{kind, c, content, nil, nil, nil, nil, nil, "", nil}, nil
	case "work":
		wk, err := store.LoadWork(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("work %s: %w", id, err)
		}
		// F-0873: a work that records a runbook execution carries its run.
		var content []showDoc
		if run, err := store.LoadRun(repoDir, id); err == nil {
			content = []showDoc{{"run", renderRun(run)}}
		}
		return showResult{kind, wk, content, nil, nil, nil, nil, nil, "", nil}, nil
	case "handoff":
		h, err := store.LoadHandoff(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("handoff %s: %w", id, err)
		}
		var content []showDoc
		if body, err := store.LoadHandoffContent(repoDir, id); err == nil && strings.TrimSpace(body) != "" {
			content = []showDoc{{"", strings.TrimRight(body, "\n")}}
		}
		return showResult{kind, h, content, nil, nil, nil, nil, nil, "", nil}, nil
	case "research":
		q, err := store.LoadResearch(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("research %s: %w", id, err)
		}
		sources, err := app.ReferencesInforming(repoDir, id)
		if err != nil {
			return showResult{}, err
		}
		all, err := store.LoadAllResearch(repoDir)
		if err != nil {
			return showResult{}, err
		}
		qs := researchShow{Research: q, Sources: sources}
		for _, o := range all {
			for _, l := range o.Follows {
				if l.ID == id {
					qs.FollowedBy = append(qs.FollowedBy, store.ResearchLink{ID: o.ID, Relation: l.Relation})
				}
			}
		}
		return showResult{kind, qs, singleContent(repoDir, "research", id), nil, nil, nil, nil, nil, "", nil}, nil
	case "idea":
		if _, err := app.CanonicalIdeaID(id); err != nil {
			return showResult{}, err
		}
		i, err := store.LoadIdea(repoDir, id)
		if err != nil {
			return showResult{}, fmt.Errorf("idea %s: %w", id, err)
		}
		return showResult{kind, i, []showDoc{{"", strings.TrimSpace("# " + i.Title + "\n\n" + i.Body)}}, nil, nil, nil, nil, nil, "", nil}, nil
	}
	return showResult{}, fmt.Errorf("%q: %w", id, ErrUnknownIDPrefix)
}

// featureContent reads the spec/plan/result docs, skipping any that are still
// stub scaffolds or absent.
func featureContent(repoDir, id string) []showDoc {
	var docs []showDoc
	for _, name := range featureDocNames {
		body := readRealDoc(filepath.Join(repoDir, "content", "features", id, name+".md"))
		if body != "" {
			docs = append(docs, showDoc{name, body})
		}
	}
	return docs
}

// singleContent reads the single markdown body of a non-feature entity stored at
// content/<subdir>/<id>.md, skipping a stub or missing file.
func singleContent(repoDir, subdir, id string) []showDoc {
	body := readRealDoc(filepath.Join(repoDir, "content", subdir, id+".md"))
	if body == "" {
		return nil
	}
	return []showDoc{{"", body}}
}

// readRealDoc returns the trimmed markdown body of a content doc, or "" when the
// file is missing or is still a stub scaffold (no real content yet).
func readRealDoc(path string) string {
	data, err := readDocFile(path)
	if err != nil || !doccheck.HasRealContent(data) {
		return ""
	}
	return strings.TrimRight(string(data), "\n")
}

// addProject adds what this project says of a note or decision: of its own, the
// checks that enforce it, and of any note, a linked base's too, its lines about
// linked bases (F-0767, B-0178).
func (r *showResult) addProject(ctx projCtx, id string, ofBase bool) {
	if !ofBase {
		r.enforced = app.Enforcements(ctx.repoDir, ctx.projDir, id, enforceMarks(ctx))
	}
	r.entity = withLinked(r.entity, ctx.projDir, ofBase)
}

// renderText prints the entity; linked are the lines of a note about linked
// bases, for its header (F-0767).
func (r showResult) renderText(w io.Writer, linked ...string) {
	switch e := r.entity.(type) {
	case store.Feature:
		fmt.Fprintf(w, "%s  %s  [%s]  %s\n", e.ID, r.kind, e.State, e.Title)
		if e.Module != "" {
			fmt.Fprintf(w, "module: %s\n", e.Module)
		}
		if e.Parent != "" {
			fmt.Fprintf(w, "epic: %s\n", e.Parent)
		}
		if e.FromIdea != "" {
			fmt.Fprintf(w, "from idea: %s\n", e.FromIdea)
		}
		if e.Origin != "" {
			fmt.Fprintf(w, "origin: %s\n", e.Origin)
		}
		writeAsk(w, r, e)
		writeHolders(w, "", r.holders, r.handoff)
		for _, u := range e.DeliveryCommits() { // every one recorded (F-0554)
			fmt.Fprintf(w, "delivery commit: %s\n", u)
		}
		for _, u := range e.DeliveryMRs() {
			fmt.Fprintf(w, "delivery mr: %s\n", u)
		}
		writeApproval(w, e)
		switch e.AcceptedVia {
		case project.GateMerge: // F-0488: the human's merge was the acceptance
			fmt.Fprintf(w, "accepted: on merge of %s\n", strings.Join(e.DeliveryMRs(), ", "))
		case project.GateAuto: // F-0515: complete under [gates] accept = "auto"
			fmt.Fprintln(w, "accepted: automatically (no human act)")
		case project.GateRisk: // F-0516: complete under [gates] accept = "risk"
			fmt.Fprintf(w, "accepted: as low risk (%s)\n", e.AcceptedRisk)
		}
		writeSuccession(w, e.SupersededBy, e.Reason)
		writeDocWriters(w, r.writes)
	case store.Decision:
		fmt.Fprintf(w, "%s  %s  [%s]  %s\n", e.ID, r.kind, e.State, e.Title)
		if len(e.Informs) > 0 {
			fmt.Fprintf(w, "informs: %s\n", strings.Join(e.Informs, ", "))
		}
		printQuestions(w, e.Questions)
		writeEnforcements(w, r.enforced)
		writeReview(w, e.State == domain.DecisionActive, e.Review)
		writeSuccession(w, e.SupersededBy, e.Reason)
		writeWriters(w, r.writes)
	case store.Reference:
		fmt.Fprintf(w, "%s  %s  [%s]  %s\n", e.ID, r.kind, e.State, e.Title)
		if e.URL != "" {
			fmt.Fprintf(w, "url: %s\n", e.URL)
		}
		if e.External {
			fmt.Fprintln(w, "external: yes")
		}
		if len(e.Informs) > 0 {
			fmt.Fprintf(w, "informs: %s\n", strings.Join(e.Informs, ", "))
		}
		switch { // F-0503
		case e.Archive != nil:
			fmt.Fprintf(w, "archive: %s\n", archiveText(*e.Archive))
		case e.NoArchive:
			fmt.Fprintln(w, "archive: skipped (no-archive)")
		}
	case store.Note:
		fmt.Fprintf(w, "%s  %s  [%s]  %s\n", e.ID, r.kind, e.State, e.Title)
		if e.Durable {
			fmt.Fprintln(w, "durable: yes")
		}
		if e.FromIdea != "" {
			fmt.Fprintf(w, "from idea: %s\n", e.FromIdea)
		}
		if len(e.Informs) > 0 {
			fmt.Fprintf(w, "informs: %s\n", strings.Join(e.Informs, ", "))
		}
		if len(e.When) > 0 {
			fmt.Fprintf(w, "when: %s\n", strings.Join(e.When, ", "))
		}
		if e.Gist != "" {
			fmt.Fprintf(w, "gist: %s\n", e.Gist)
		}
		printQuestions(w, e.Questions)
		writeSkill(w, e.Skill)
		writeEnforcements(w, r.enforced)
		writeReview(w, e.State == domain.NoteActive, e.Review)
		writeSuccession(w, e.SupersededBy, e.Reason, linked...)
		writeWriters(w, r.writes)
	case store.Runbook:
		fmt.Fprintf(w, "%s  %s  [%s]  %s\n", e.ID, r.kind, e.State, e.Title)
		printQuestions(w, e.Questions)
		writeSkill(w, e.Skill)
		writeReview(w, e.State == domain.RunbookActive, e.Review)
		writeSuccession(w, e.SupersededBy, e.Reason)
		writeWriters(w, r.writes)
	case store.Historical:
		fmt.Fprintf(w, "%s  %s  [%s]  %s\n", e.ID, r.kind, e.State, e.Name)
		if len(e.Aliases) > 0 {
			fmt.Fprintf(w, "aliases: %s\n", strings.Join(e.Aliases, ", "))
		}
		writeSuccession(w, e.SupersededBy, e.Reason)
	case store.Capability:
		fmt.Fprintf(w, "%s  %s  [%s]  %s\n", e.ID, r.kind, e.State, e.Title)
		if e.Parent != "" {
			fmt.Fprintf(w, "parent: %s\n", e.Parent)
		}
		if e.Reason != "" {
			fmt.Fprintf(w, "reason: %s\n", e.Reason)
		}
	case pendingShow:
		fmt.Fprintf(w, "%s  %s  [%s]  %s\n", e.ID, r.kind, e.State, e.Title)
		fmt.Fprintf(w, "from: %s\n", e.From)
		fmt.Fprintf(w, "created: %s\n", e.CreatedAt.Format(time.DateOnly))
		if e.ClosedAt != nil {
			fmt.Fprintf(w, "closed: %s\n", e.ClosedAt.Format(time.DateOnly))
		}
		if len(e.Facets) > 0 {
			fmt.Fprintf(w, "facets: %s\n", strings.Join(e.Facets, ", "))
		}
		if len(e.Components) > 0 {
			fmt.Fprintf(w, "components: %s\n", strings.Join(e.Components, ", "))
		}
		if e.PromotedTo != "" && e.PromotedToState != "" {
			fmt.Fprintf(w, "promoted to: %s (%s)\n", e.PromotedTo, e.PromotedToState)
		} else if e.PromotedTo != "" {
			fmt.Fprintf(w, "promoted to: %s\n", e.PromotedTo)
		}
		if e.Reason != "" {
			fmt.Fprintf(w, "reason: %s\n", e.Reason)
		}
	case store.Work:
		writeWorkMeta(w, r.kind, e)
	case store.Handoff:
		fmt.Fprintf(w, "%s  %s  [%s]  from %s\n", e.ID, r.kind, e.State, e.FromWork)
		fmt.Fprintf(w, "actor: %s\n", e.Actor)
		fmt.Fprintf(w, "created: %s\n", e.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"))
		if len(e.Refs) > 0 {
			fmt.Fprintf(w, "refs: %s\n", joinRefs(e.Refs))
		}
		fmt.Fprintf(w, "next: %s\n", e.Next)
		if e.TakenWork != "" {
			at := ""
			if e.TakenAt != nil {
				at = " at " + e.TakenAt.UTC().Format("2006-01-02 15:04 UTC")
			}
			fmt.Fprintf(w, "taken by: %s%s (%s)\n", e.TakenBy, at, e.TakenWork)
		}
		if e.TakenNote != "" {
			fmt.Fprintf(w, "read-back: %s\n", e.TakenNote)
		}
		if e.SupersededBy != "" {
			fmt.Fprintf(w, "superseded by: %s\n", e.SupersededBy)
		}
		if e.CancelReason != "" {
			fmt.Fprintf(w, "cancelled: %s\n", e.CancelReason)
		}
		if e.State == domain.HandoffPending {
			fmt.Fprintf(w, "take it: cerne handoff take %s\n", e.ID)
		}
	case researchShow:
		fmt.Fprintf(w, "%s  %s  %s  %s\n", e.ID, r.kind, e.CreatedAt.Format(time.DateOnly), e.Title)
		fmt.Fprintf(w, "by: %s\n", e.CreatedBy)
		writeWriters(w, r.writes)
		if len(e.Facets) > 0 {
			fmt.Fprintf(w, "facets: %s\n", strings.Join(e.Facets, ", "))
		}
		if len(e.Components) > 0 {
			fmt.Fprintf(w, "components: %s\n", strings.Join(e.Components, ", "))
		}
		if len(e.Informs) > 0 {
			fmt.Fprintf(w, "informs: %s\n", strings.Join(e.Informs, ", "))
		}
		for _, l := range e.Follows {
			fmt.Fprintf(w, "follows: %s (%s)\n", l.ID, l.Relation)
		}
		for _, l := range e.FollowedBy {
			fmt.Fprintf(w, "followed by: %s (%s)\n", l.ID, l.Relation)
		}
		for _, d := range r.content {
			fmt.Fprintf(w, "\n%s\n", d.body)
		}
		if len(e.Sources) > 0 {
			fmt.Fprint(w, "\n## sources\n")
			for _, src := range e.Sources {
				line := strings.TrimSpace(fmt.Sprintf("%s  %s  %s", src.ID, src.Title, src.URL))
				if src.State != domain.ReferenceCurrent {
					line += " (retired)"
				}
				fmt.Fprintln(w, line)
			}
		}
		return
	case ideaShow:
		r.entity = e.Idea
		r.renderText(w)
		return
	case noteShow:
		r.entity = e.Note
		r.renderText(w, e.Linked...)
		writeSupersedes(w, e.Supersedes)
		return
	case store.Caveat:
		fmt.Fprintf(w, "%s  %s  [%s]  %s\n", e.ID, r.kind, e.State, e.Title)
		fmt.Fprintf(w, "gist: %s\n", e.Gist)
		until := "until: " + e.Until
		if e.State == domain.CaveatActive && domain.CaveatOverdue(e.Until, time.Now()) {
			until += " (OVERDUE: close or extend)"
		}
		fmt.Fprintln(w, until)
		if len(e.When) > 0 {
			fmt.Fprintf(w, "when: %s\n", strings.Join(e.When, ", "))
		}
		if len(e.Informs) > 0 {
			fmt.Fprintf(w, "informs: %s\n", strings.Join(e.Informs, ", "))
		}
		if len(e.Facets) > 0 {
			fmt.Fprintf(w, "facets: %s\n", strings.Join(e.Facets, ", "))
		}
		if len(e.Components) > 0 {
			fmt.Fprintf(w, "components: %s\n", strings.Join(e.Components, ", "))
		}
		fmt.Fprintf(w, "created: %s by %s\n", e.CreatedAt.Format(time.DateOnly), e.Actor)
		if e.ClosedAt != nil {
			fmt.Fprintf(w, "closed: %s\n", e.ClosedAt.Format(time.DateOnly))
		}
		if e.Reason != "" {
			fmt.Fprintf(w, "reason: %s\n", e.Reason)
		}
	case store.Idea:
		fmt.Fprintf(w, "%s  %s  [%s]\n", e.ID, r.kind, e.State)
		fmt.Fprintf(w, "created: %s\n", e.CreatedAt.Format(time.DateOnly))
		if e.ClosedAt != nil {
			fmt.Fprintf(w, "closed: %s\n", e.ClosedAt.Format(time.DateOnly))
		}
		if len(e.Facets) > 0 {
			fmt.Fprintf(w, "facets: %s\n", strings.Join(e.Facets, ", "))
		}
		if len(e.Components) > 0 {
			fmt.Fprintf(w, "components: %s\n", strings.Join(e.Components, ", "))
		}
		if e.PromotedTo != "" {
			fmt.Fprintf(w, "promoted to: %s\n", e.PromotedTo)
		}
		if e.BecameNote != "" {
			fmt.Fprintf(w, "became note: %s\n", e.BecameNote)
		}
		if e.Reason != "" {
			fmt.Fprintf(w, "reason: %s\n", e.Reason)
		}
	}
	if from, anchor := importProvenance(r.content); anchor != "" {
		fmt.Fprintf(w, "imported from: %s\n", from)
		fmt.Fprintf(w, "anchor: %s\n", anchor)
	}
	for _, d := range r.content {
		if d.name != "" {
			fmt.Fprintf(w, "\n## %s\n%s\n", d.name, d.body)
		} else {
			fmt.Fprintf(w, "\n%s\n", d.body)
		}
	}
}

// writeWorkMeta prints a work's own fields.
func writeWorkMeta(w io.Writer, kind string, e store.Work) {
	fmt.Fprintf(w, "%s  %s  [%s]  %s\n", e.ID, kind, e.State, e.Title)
	fmt.Fprintf(w, "actor: %s\n", e.Actor)
	if e.Goal != "" {
		fmt.Fprintf(w, "goal: %s\n", e.Goal)
	}
	if len(e.Refs) > 0 {
		fmt.Fprintf(w, "refs: %s\n", joinRefs(e.Refs))
	}
	if e.Note != "" {
		fmt.Fprintf(w, "note: %s\n", e.Note)
	}
}

// writeDocWriters prints, per feature document with a recorded write, who
// wrote it first and, when the last write is another writer's, the last edit
// (F-0375 crit. 8: "quando mais de um modelo escreveu"). Dates are UTC.
func writeDocWriters(w io.Writer, writes []app.DocWrite) {
	for _, doc := range featureDocNames {
		var first, last *app.DocWrite
		for i := range writes {
			if writes[i].Doc == doc {
				if first == nil {
					first = &writes[i]
				}
				last = &writes[i]
			}
		}
		if first == nil {
			continue
		}
		fmt.Fprintf(w, "%s: %s\n", doc, writerLine(first, last))
	}
}

// writerLine is "written by <who> on <date>", plus "; last edit …" when the
// last write is another writer's.
func writerLine(first, last *app.DocWrite) string {
	line := fmt.Sprintf("written by %s on %s", first.Who(), first.At.Format(time.DateOnly))
	if last.Who() != first.Who() {
		line += fmt.Sprintf("; last edit %s on %s", last.Who(), last.At.Format(time.DateOnly))
	}
	return line
}

// writeWriters prints the writer line of a note, runbook or decision
// (F-0621); none for an entity with no recorded write.
func writeWriters(w io.Writer, writes []app.DocWrite) {
	if len(writes) > 0 {
		fmt.Fprintln(w, writerLine(&writes[0], &writes[len(writes)-1]))
	}
}

// writeSuccession prints the shared "superseded by" / "reason" tail used by
// every entity that carries it.
// writeReview prints the review line of an active note, runbook or decision
// (F-0578): when and by whom it was last kept, or "never".
func writeReview(w io.Writer, active bool, rv *store.Review) {
	switch {
	case !active:
	case rv == nil:
		fmt.Fprintln(w, "reviewed: never")
	default:
		who := "person"
		if rv.Agent {
			who = "agent"
		}
		fmt.Fprintf(w, "reviewed: %s by %s (%s)\n", rv.At.Format(time.DateOnly), who, rv.By)
	}
}

func writeSuccession(w io.Writer, supersededBy, reason string, linked ...string) {
	if supersededBy != "" {
		fmt.Fprintf(w, "superseded by: %s\n", supersededBy)
	}
	if reason != "" {
		fmt.Fprintf(w, "reason: %s\n", reason)
	}
	for _, line := range linked {
		fmt.Fprintln(w, line)
	}
}

func writeSupersedes(w io.Writer, ids []string) {
	if len(ids) > 0 {
		fmt.Fprintf(w, "supersedes: %s\n", strings.Join(ids, ", "))
	}
}

type showJSON struct {
	Base           *showBaseJSON        `json:"base,omitempty"`        // a document of a linked base (F-0763)
	InformedBy     []store.Reference    `json:"informed_by,omitempty"` // ideas only (F-0389)
	Research       []store.Research     `json:"research,omitempty"`    // ideas only (F-0718), newest first
	Kind           string               `json:"kind"`
	Entity         any                  `json:"entity"`
	Content        []showDocJSON        `json:"content,omitempty"`
	ApprovalStale  *bool                `json:"approval_stale,omitempty"`   // features only (F-0318)
	EnforcedBy     []app.Enforcement    `json:"enforced_by,omitempty"`      // notes and decisions only (F-0754): the marked checks
	Holders        []app.Holder         `json:"holders,omitempty"`          // in-development and approved features only: who holds it (F-0650, F-0674)
	Amendments     []amendmentJSON      `json:"amendments,omitempty"`       // features only (F-0338)
	Handoff        *app.CardHandoff     `json:"pending_handoff,omitempty"`  // features only (F-0811): the handoff the card waits for
	Writes         *[]app.DocWrite      `json:"writes,omitempty"`           // who wrote, oldest first: each feature document (F-0375); a note, runbook or decision always, [] when none (F-0621)
	OpenErrata     *int                 `json:"open_errata,omitempty"`      // runbooks with open items only (F-0345)
	SteplessErrata *int                 `json:"stepless_errata,omitempty"`  // idem: those with no step
	Handoffs       []store.HandoffEntry `json:"handoffs,omitempty"`         // works only: the F-0339 entries, shape kept for existing consumers (MCP show)
	Log            []store.LogEntry     `json:"log,omitempty"`              // works only (F-0397): the decisions recorded on it
	HandoffRecords []store.Handoff      `json:"handoff_records,omitempty"`  // works only (F-0368): the HO- from or into it
	MergedErrata   []mergedErrataJSON   `json:"merged_errata,omitempty"`    // runbooks only (F-0351)
	EarlierBodyRev int                  `json:"earlier_body_rev,omitempty"` // idem: the revision before the first merge listed
	ImportedFrom   string               `json:"imported_from,omitempty"`    // agent-imported entities (F-0500): the source file
	ImportedAnchor string               `json:"imported_anchor,omitempty"`  // idem: file:start-end of each evidence snippet
}

type mergedErrataJSON struct {
	Item     string `json:"item"`
	Revision int    `json:"revision,omitempty"` // 0: known neither from the item nor from the event
	Date     string `json:"date,omitempty"`     // "": no errata.merged event for it
	Step     string `json:"step,omitempty"`
	By       string `json:"decided_by,omitempty"`
	Quote    string `json:"quote,omitempty"`
}

// line is the item's row in the errata block: what is not known is left out.
func (m mergedErrataJSON) line() string {
	l := m.Item + " merged"
	if m.Revision > 0 {
		l += fmt.Sprintf(" into revision %d", m.Revision)
	}
	if m.Date != "" {
		l += " (" + m.Date + ")"
	}
	// who decided and why is not repeated: the body already shows it (JSON keeps it)
	l += " — shown in the body"
	if m.Step != "" {
		l += " under " + m.Step
	}
	return l
}

// mergedErrata lists the merged items of runbook id: the revision is the one
// the item records (`Fundida: revisão N`), else the errata.merged event's; the
// date is the `at` of that event.
func mergedErrata(repoDir, id string, items []store.ErrataItem) ([]mergedErrataJSON, error) {
	var out []mergedErrataJSON
	var evs []domain.Event
	loaded := false
	for _, it := range items {
		if it.Merged == "" {
			continue
		}
		rev := 0
		if _, err := fmt.Sscanf(it.Merged, "revisão %d", &rev); err != nil {
			rev = 0
		}
		if !loaded {
			var err error
			if evs, err = store.ReadEvents(repoDir); err != nil {
				return nil, err
			}
			loaded = true
		}
		date := ""
		for _, ev := range evs {
			if ev.EntityID == id && ev.Type == "errata.merged" && (rev == 0 || ev.Payload["revision"] == fmt.Sprint(rev)) &&
				slices.ContainsFunc(strings.Split(ev.Payload["items"], ","), func(s string) bool { return strings.TrimSpace(s) == it.ID }) {
				if rev == 0 {
					rev, _ = strconv.Atoi(ev.Payload["revision"])
				}
				date = ev.At.UTC().Format("2006-01-02")
				break
			}
		}
		out = append(out, mergedErrataJSON{it.ID, rev, date, it.Target, it.DecidedBy, it.Quote})
	}
	return out, nil
}

type showDocJSON struct {
	Name string `json:"name,omitempty"`
	Body string `json:"body"`
}

// importProvenance reads the imported_from and imported_anchor frontmatter of
// the entity's content (F-0500); both are empty unless the doc carries an
// anchor, so an entity imported by the case-folder convention shows as before.
func importProvenance(content []showDoc) (from, anchor string) {
	for _, d := range content {
		if anchor = doccheck.FrontmatterValue([]byte(d.body), "imported_anchor"); anchor != "" {
			return doccheck.FrontmatterValue([]byte(d.body), "imported_from"), anchor
		}
	}
	return "", ""
}

func (r showResult) toJSON(handoffs []store.HandoffEntry) showJSON {
	var docs []showDocJSON
	var research []store.Research
	entity := r.entity
	var informedBy []store.Reference
	if is, ok := entity.(ideaShow); ok {
		informedBy, research, entity = is.InformedBy, is.Research, is.Idea
	}
	for _, d := range r.content {
		if d.name == "research" && research != nil { // structured in Research
			continue
		}
		if d.name != "informed by" && d.name != "amendments" && d.name != "handoffs" && d.name != "legacy handoffs" && d.name != "log" { // structured in Amendments / Handoffs
			docs = append(docs, showDocJSON{d.name, d.body})
		}
	}
	from, anchor := importProvenance(r.content)
	var writes *[]app.DocWrite
	if r.writes != nil {
		writes = &r.writes
	}
	return showJSON{InformedBy: informedBy, Research: research, Kind: r.kind, Entity: entity, Content: docs, ApprovalStale: r.approvalStale, EnforcedBy: r.enforced, Holders: r.holders, Handoff: r.handoff, Amendments: r.amendments, Writes: writes, Handoffs: handoffs, ImportedFrom: from, ImportedAnchor: anchor}
}

// readCard fills what show says of card f beyond its entity: the approval, the
// words it was asked with, who holds it and the handoff it waits for.
func (r *showResult) readCard(repoDir string, f store.Feature) {
	stale, _, _ := lint.SpecChangedAfterApproval(repoDir, f)
	r.approvalStale, r.asked = &stale, app.AskedWords(repoDir, f.ID)
	if f.State == domain.StateInDevelopment || f.State == domain.StateApproved { // F-0650, F-0674: fail open, a header line is not worth a refusal
		if held, err := app.CardHolders(repoDir, f.ID); err == nil {
			r.holders = held[f.ID]
		}
	}
	if waitsInColumn(f.State) {
		if all, err := app.CardHandoffs(repoDir); err == nil {
			r.handoff = unnamedHandoff(all[f.ID], r.holders)
		}
	}
}

// approvalStaleLine is how show and next flag a stale approval (F-0318): the
// reason and the way out, on one line.
func approvalStaleLine(id string) string {
	return "approval: stale — spec changed since approval (re-approve: cerne feature approve " + id + ")"
}

// kindName is a tracker kind as a person names it: jira is Jira (F-0567).
func kindName(kind string) string {
	if kind == "" {
		return "the tracker"
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}

// writeSkill prints the agent skill a promoted note or runbook materializes as.
func writeSkill(w io.Writer, name string) {
	if learned, err := skills.LearnedName(name); err == nil {
		fmt.Fprintf(w, "skill: %s\n", learned)
	}
}

// writeAsk says the words the card was asked with, its wait mark (F-0810) and a
// stale approval.
func writeAsk(w io.Writer, r showResult, e store.Feature) {
	if r.asked != "" {
		fmt.Fprintf(w, "asked: %s\n", r.asked)
	}
	if line := app.MarkLine(e); line != "" {
		fmt.Fprintln(w, line)
	}
	if r.approvalStale != nil && *r.approvalStale {
		fmt.Fprintln(w, approvalStaleLine(e.ID))
	}
}

// writeApproval says how a card was approved when not by a person's own act.
func writeApproval(w io.Writer, e store.Feature) {
	switch {
	case e.ApprovedVia == app.ApprovedByReview && e.ApprovedReview == "": // F-0810: a task, after its parent
		fmt.Fprintln(w, "approved: by the spec review")
	case e.ApprovedVia == app.ApprovedByReview:
		fmt.Fprintf(w, "approved: by the spec review (%s)\n", e.ApprovedReview)
	case e.ApprovedVia == app.ApprovedByCheck: // F-0789: the independent check of a bug
		fmt.Fprintf(w, "approved: by an independent check (%s)\n", e.ApprovedCheck)
	case e.ApprovedVia == project.GateAuto: // F-0515: an agent under [gates] approve = "auto"
		fmt.Fprintln(w, "approved: automatically (no human act)")
	case e.ApprovedVia == project.GateTracker && e.Mirror != nil: // F-0567: the person's move on the tracker
		fmt.Fprintf(w, "approved: in %s (%s, %s)\n", kindName(e.Mirror.Kind), e.Mirror.ID, e.ApprovedStatus)
	}
}
