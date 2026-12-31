package app

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/plantmpl"
	"github.com/henriquesakata/cerne/internal/restmpl"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// DraftBase is what a command knows of the version its draft started from
// (F-0714). Only 'cerne feature spec', 'cerne feature amend' and a 'cerne push'
// of a file with a cerne_base line pass one; a write without it is not checked.
type DraftBase struct {
	Hash     string // 12 or more hex characters of the version's ContentHash; "": the draft names none
	Declared bool   // Hash is the --base flag
	Warning  string // one line to print after the write, set by it
	Refusal  error  // why the command cannot tell the version: returned by a write that would change the text
	Pushed   bool   // the draft is a .docs/ file 'cerne push' sends, which has no --base (B-0154)
	Merge    string // the version --merge names, 12 or more hex characters; "": no --merge (F-0719)
	// Merged is set by a write that stored the draft merged with that version.
	Merged *DraftMerge
	// cerneOnly, when set, tells a write that only changed cerne's own blocks:
	// it is nobody's (F-0770).
	cerneOnly func(before, after []byte) bool
}

// DraftMerge is what a merge brought into a draft.
type DraftMerge struct {
	Version   string // the version merged in, 12 characters
	LastWrite string // who wrote it last, in the refusal's words
	Approved  string // when a human approved that spec text, "" when none did
	Diff      string // the lines the merge added to ("+ ") and removed from ("- ") the draft
}

// draftOf is the DraftBase of an optional parameter.
func draftOf(from []*DraftBase) *DraftBase {
	if len(from) == 0 {
		return nil
	}
	return from[0]
}

// draftRefusal is the refusal's full text, matching ErrContentConflict without
// prefixing it.
type draftRefusal string

func (e draftRefusal) Error() string        { return string(e) }
func (e draftRefusal) Is(target error) bool { return target == ErrContentConflict }

// maxLostLines is how many lines a refusal shows.
const maxLostLines = 20

// check refuses, inside the write's lock, a draft of f's doc that would erase
// what someone else wrote over cur. It returns the text to store, which is
// draft unless --merge brought cur's changes into it, and what the write's
// event carries.
func (d *DraftBase) check(repoDir string, f store.Feature, doc string, cur []byte, draft string, by DocAuthor) (string, map[string]string, error) {
	if d == nil {
		return draft, nil, nil
	}
	if d.Refusal != nil {
		return "", nil, d.Refusal
	}
	d.Warning, d.Merged = "", nil // the write reruns after a rebase retry
	now := ContentHash(cur)
	if d.Hash != "" && strings.HasPrefix(now, d.Hash) {
		if d.Declared {
			return draft, map[string]string{"base": "declared"}, nil
		}
		return draft, nil, nil
	}
	writes, base, mode := draftHistory(repoDir, f.ID, doc, d.Hash, d.cerneOnly)
	who := draftWriter{session: by.payload()["session"], actor: domain.ActorLabel(EventActor())}
	v := judgeDraft(writes, cur, []byte(draft), who, stubLines(repoDir, f, doc), mode)
	if d.Merge != "" { // the draft is merged, or nothing is written
		current := strings.HasPrefix(now, d.Merge)
		if current && mode == draftBased {
			if merged, ok := mergeDraft(f.ID, doc, base, draft, cur); ok {
				d.Merged = &DraftMerge{Version: now[:12], LastWrite: lastWriteLine(v.last), Diff: SpecLineDiff(draft, merged)}
				if at, ok := humanApproval(repoDir, f.ID, cur); ok && doc == "spec" {
					d.Merged.Approved = utcMinute(at)
				}
				return merged, map[string]string{"merged": d.Merged.Version}, nil
			}
		}
		if !v.refuse {
			why := "the two edits could not be merged"
			switch {
			case d.Hash == "":
				why = "your draft does not say which version it starts from"
			case mode != draftBased:
				why = "the version your draft starts from (" + d.Hash[:12] + ") was not found in the history"
			case !current:
				why = "--merge names " + d.Merge[:12] + ", which is not the current version"
			}
			return "", nil, draftRefusal(fmt.Sprintf("%s (the current version of the %s of %s is %s): nothing was written", why, doc, f.ID, now[:12]))
		}
	} else if !v.refuse {
		d.Warning = v.warn
		return draft, nil, nil
	}
	offer := false // 'cerne push' has no --merge
	if !d.Pushed && mode == draftBased {
		_, offer = mergeDraft(f.ID, doc, base, draft, cur)
	}
	return "", nil, draftRefusal(refusalText(repoDir, f, doc, cur, d, v, offer))
}

// mergeDraft is the draft with what cur changed since base, by the merge of
// 'cerne pull', in the form a write stores; false when the two edits cross or
// the merge could not run.
func mergeDraft(id, doc string, base []byte, draft string, cur []byte) (string, bool) {
	out, ok := gitback.MergeFile(base, []byte(draft), cur)
	if !ok {
		return "", false
	}
	merged, err := stampedDoc(id, doc, string(out), false)
	return merged, err == nil
}

// draftHistory is the writes of doc a draft has not seen: those after the
// version hash names (its oldest occurrence, which compares the most), every
// one when no version hashes so, the last one when hash is "". base is that
// version's content, when the mode is draftBased. A history that cannot be read
// is empty: the current text then counts as nobody's.
// skip, when not nil, leaves out the writes it names.
func draftHistory(repoDir, id, doc, hash string, skip func(before, after []byte) bool) (writes []draftWrite, base []byte, mode draftMode) {
	path := "content/features/" + id + "/" + doc + ".md"
	mode, limit := draftNoBase, 1
	if hash != "" {
		mode, limit = draftUnfound, 0
	}
	if skip != nil {
		limit = 0 // the last write that counts may be any number back
	}
	versions, err := gitback.FileVersions(repoDir, path, limit)
	if err != nil {
		return nil, nil, mode
	}
	for i := len(versions) - 1; hash != "" && i >= 0; i-- {
		if versions[i].Content == nil || !strings.HasPrefix(ContentHash(versions[i].Content), hash) {
			continue
		}
		since, err := gitback.FileCommitsSince(repoDir, versions[i].SHA, path)
		if err != nil {
			break
		}
		base, mode = versions[i].Content, draftBased
		versions = slices.DeleteFunc(versions, func(v gitback.FileVersion) bool { return !since[v.SHA] })
		break
	}
	if skip != nil {
		versions = slices.DeleteFunc(versions, func(v gitback.FileVersion) bool { return skip(v.Before, v.Content) })
		if hash == "" {
			versions = versions[:min(len(versions), 1)]
		}
	}
	writes = make([]draftWrite, len(versions))
	for i, v := range versions {
		writes[i] = draftWrite{before: v.Before, after: v.Content, ev: docEditedIn(v.Events, id, doc, skip != nil), subject: v.Subject, at: v.At}
	}
	return writes, base, mode
}

// docEditedIn is the feature.doc_edited event of id's doc among a commit's
// event lines, nil when the commit carries none: another card's or another
// document's event says nothing about who wrote this one. authored is set when
// cerne's own blocks are ignored: the event of its cost write then gives way to
// the author's in the same commit (F-0805).
func docEditedIn(lines []string, id, doc string, authored bool) *domain.Event {
	var found *domain.Event
	for _, l := range lines {
		ev, err := domain.UnmarshalNDJSON([]byte(l))
		if err == nil && ev.EntityID == id && ev.Type == "feature.doc_edited" && ev.Payload["doc"] == doc {
			if authored && found != nil && cost.BookkeepingReason(ev.Payload["reason"]) {
				continue
			}
			ev.Actor = domain.ActorLabel(ev.Actor)
			found = &ev
		}
	}
	return found
}

// stubLines reports a line of the empty template cerne puts in a new document
// of f, in either language: losing one loses nothing anybody wrote.
func stubLines(repoDir string, f store.Feature, doc string) func(string) bool {
	set := map[string]bool{}
	add := func(s string) {
		for l := range strings.SplitSeq(s, "\n") {
			set[strings.TrimRight(l, " \t\r")] = true
		}
	}
	for _, l := range []doclang.Lang{doclang.PT, doclang.EN} {
		switch doc {
		case "spec":
			stub := spectmpl.StubIn(l, f.Title)
			add(stub)
			add(spectmpl.WithoutGauntlet(stub))
		case "plan":
			children, _ := epicChildren(repoDir, f.ID)
			add(plantmpl.StubForEpicIn(l, f.Title, children))
			add(plantmpl.StubIn(l, f.Title))
			add(plantmpl.LegacyStubForEpicIn(l, f.Title, children)) // a plan.md of before F-0803
		case "result":
			add(restmpl.StubIn(l, f.Title))
			add(restmpl.ShortStubIn(l, f.Title, true))
			if spec, err := os.ReadFile(FeatureDocPath(repoDir, f.ID, "spec.md")); err == nil && isTask(f.ID) {
				if bar, err := doccheck.SpecBar(spec); err == nil {
					add(restmpl.TaskBarNote(l, bar))
				}
			}
		}
	}
	// A stub born from an English context cites the English markers.
	marker := strings.NewReplacer("[CLARIFY", "[ESCLARECER", "[CLARIFIED", "[ESCLARECIDO")
	return func(l string) bool { return set[l] || set[marker.Replace(l)] }
}

// refusalText is what a refused draft says: the lines it would erase, whose
// they are, what writing would cause and the ways on. offer adds --merge, and
// then every line shows: a merge is asked for only of what was read.
func refusalText(repoDir string, f store.Feature, doc string, cur []byte, d *DraftBase, v draftVerdict, offer bool) string {
	now, base := ContentHash(cur)[:12], d.Hash
	var b strings.Builder
	header := `your draft would drop what was written since then ("-": missing from it, "+": removed there, back in it):`
	if base == "" {
		fmt.Fprintf(&b, "your draft of the %s of %s does not say which version it starts from and lacks text of the current one (%s): nothing was written\n", doc, f.ID, now)
		header = `your draft lacks these lines of the current text:`
	} else {
		fmt.Fprintf(&b, "the %s of %s changed after the version your draft starts from (%s, now %s): nothing was written\n", doc, f.ID, base[:12], now)
	}
	fmt.Fprintln(&b, lastWriteLine(v.last))
	if at, ok := humanApproval(repoDir, f.ID, cur); ok && doc == "spec" {
		fmt.Fprintf(&b, "a human approved this text on %s\n", utcMinute(at))
	}
	fmt.Fprintln(&b, writeEffect(f.State, doc))
	fmt.Fprintln(&b, header)
	shown := len(v.lost)
	if !offer {
		shown = min(shown, maxLostLines)
	}
	for _, l := range v.lost[:shown] {
		fmt.Fprintln(&b, l)
	}
	if n := len(v.lost) - shown; n > 0 {
		fmt.Fprintf(&b, "(%d more not shown)\n", n)
	}
	fmt.Fprintf(&b, "bring these lines into your draft and run the command again, or start over from 'cerne show %s --doc %s > <file>'\n", f.ID, doc)
	onPurpose := "add --base " + now
	if d.Pushed {
		onPurpose = "change the draft's cerne_base line to " + now
	}
	if offer {
		how := "add --merge " + now
		if d.Declared { // --merge excludes --base and reads the start from the draft
			from := base[:12]
			how = fmt.Sprintf("set the cerne_base line in the block that opens your draft to %s (add the line if the block lacks it; "+
				"a draft with no block starts with the lines '---', 'cerne_id: %s', 'cerne_base: %s', '---'), then use --merge %s in place of --base",
				from, f.ID, from, now)
		}
		fmt.Fprintf(&b, "the two edits touch separate parts: to store your draft with these changes in it, %s\n", how)
	}
	fmt.Fprintf(&b, "to replace them on purpose, %s", onPurpose)
	return b.String()
}

func utcMinute(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") }

func lastWriteLine(w *draftWrite) string {
	switch {
	case w == nil:
		return "last write unknown: the history could not be read"
	case w.ev == nil:
		return fmt.Sprintf("last written by the commit %q, %s", w.subject, utcMinute(w.at))
	case cost.BookkeepingReason(w.ev.Payload["reason"]):
		return fmt.Sprintf("last written by cerne itself: %s, %s", w.ev.Payload["reason"], utcMinute(w.ev.At))
	}
	who := w.ev.Actor
	if s := w.ev.Payload["session"]; s != "" {
		who += ", session " + s[:min(len(s), 8)]
	}
	return fmt.Sprintf("last written by %s, %s", who, utcMinute(w.ev.At))
}

func writeEffect(state domain.FeatureState, doc string) string {
	switch {
	case state == domain.StateCandidate:
		return "candidate: the spec is still a draft, with no approval"
	case state == domain.StateApproved && doc == "spec":
		return "approved: this write stales the approval, and the owner has to re-approve"
	case doc == "result":
		return string(state) + ": the result is the text the owner reads at the accept"
	case state == domain.StateImplemented:
		return "implemented: this write sends the card back to development"
	}
	return string(state) + ": the " + doc + " amend takes effect at once, with no re-approval"
}

// humanApproval is when a human approved the spec text cur is, false when the
// last approval was of another text or an agent's.
func humanApproval(repoDir, id string, cur []byte) (time.Time, bool) {
	approved, err := os.ReadFile(store.ApprovedSpecPath(repoDir, id))
	if err != nil || !bytes.Equal(lint.SpecContent(approved), lint.SpecContent(cur)) {
		return time.Time{}, false
	}
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		return time.Time{}, false
	}
	for _, ev := range slices.Backward(evs) {
		if ev.EntityID == id && ev.Type == "feature.approved" {
			return ev.At, !isAgentActor(ev.Actor)
		}
	}
	return time.Time{}, false
}
