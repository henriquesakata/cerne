package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// WorkHandoff is the last handoff entry of work ID (F-0339). Hint says the
// reader may take the work over with `work start --from ID`.
type WorkHandoff struct {
	ID    string
	Entry store.HandoffEntry
	Hint  bool
	HO    string // the pending HO- the entry comes from (F-0368); "" for a legacy entry
}

// tempDirs are the folders a cleaner may wipe: evidence living there is lost.
func tempDirs() []string {
	dirs := []string{"/tmp", "/private/tmp", "/var/folders", "/private/var/folders"}
	if d := filepath.Clean(os.TempDir()); d != "/" {
		dirs = append(dirs, d)
		if r, err := filepath.EvalSymlinks(d); err == nil {
			dirs = append(dirs, r)
		}
	}
	return dirs
}

// pathLike reports whether an evidence item reads as a filesystem path (not a
// URL, a command or a cerne id).
func pathLike(e string) bool {
	if strings.HasPrefix(e, "file://") || windowsPath(e) {
		return true
	}
	// A space is part of a path ("/tmp/roteiro final.md"), not a sign of a command.
	for _, p := range []string{"/", "~", "$", "./", "../"} {
		if strings.HasPrefix(e, p) {
			return true
		}
	}
	return false
}

// windowsPath reports a drive-letter path (X:\… or X:/…).
func windowsPath(e string) bool {
	return len(e) >= 3 && (e[1] == ':') && (e[2] == '\\' || e[2] == '/') &&
		(e[0] >= 'A' && e[0] <= 'Z' || e[0] >= 'a' && e[0] <= 'z')
}

// windowsTemp reports a drive-letter path with a Temp/Tmp folder in it. This
// host cannot resolve it, so the segment name is the evidence.
func windowsTemp(e string) bool {
	for _, seg := range strings.FieldsFunc(e[2:], func(r rune) bool { return r == '\\' || r == '/' }) {
		if s := strings.ToLower(seg); s == "temp" || s == "tmp" {
			return true
		}
	}
	return false
}

// resolveEvidencePath turns a path-like item into the absolute, cleaned path
// it names: file:// stripped, $VAR and ~ expanded, relative to the cwd, with
// symlinks followed when the path exists.
func resolveEvidencePath(e string) string {
	p := strings.TrimPrefix(e, "file://")
	p = strings.TrimPrefix(p, "localhost") // file://localhost/tmp/x
	p = os.ExpandEnv(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = home + p[1:]
		}
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// tempEvidence names the first evidence item that resolves into a temporary
// folder ("" when none does): text prefixes are not enough — //tmp, /var/../tmp,
// $TMPDIR, ../../tmp and file:// all land in the same wiped place.
func tempEvidence(evidence []string) string {
	for _, e := range evidence {
		if !pathLike(e) {
			continue
		}
		if windowsPath(e) {
			if windowsTemp(e) {
				return e
			}
			continue
		}
		p := resolveEvidencePath(e)
		for _, d := range tempDirs() {
			if p == d || strings.HasPrefix(p, d+"/") {
				return e
			}
		}
	}
	return ""
}

// HandoffWork records a session handoff on active work id (F-0339) as an HO-
// entity with its own code (F-0368): entities/handoffs/<HO>.json (pending),
// the brief with evidence and next step in content/handoffs/<HO>.md, the
// handoff.created event and the work's handoff_at — one commit. The work's
// previous pending handoff is superseded by the new one in the same commit.
// The work stays active. Inputs are validated before the backend is touched.
// Returns the new HO- id.
func HandoffWork(repoDir, projDir, id, brief, next string, evidence, contingencies []string) (string, error) {
	brief, next = strings.TrimSpace(brief), strings.TrimSpace(next)
	if next == "" {
		return "", fmt.Errorf("--next is required: the next step is what the new session needs first")
	}
	if brief == "" {
		return "", fmt.Errorf("the brief is empty: pass --file <brief.md> or pipe it on stdin")
	}
	var ev []string
	for _, e := range evidence {
		if e = strings.TrimSpace(e); e != "" {
			ev = append(ev, e)
		}
	}
	if bad := tempEvidence(ev); bad != "" {
		return "", fmt.Errorf("--evidence %s is in a temporary folder that gets wiped: put the content in the brief or use a durable path", bad)
	}
	var ifs []string
	for _, c := range contingencies {
		if c = strings.TrimSpace(c); c != "" {
			ifs = append(ifs, c)
		}
	}
	lang := store.DocsLanguage(repoDir)
	text := brief
	if len(ev) > 0 {
		text += "\n\n" + doclang.Display(doclang.EvidenceLabel, lang) + ":\n- " + strings.Join(ev, "\n- ")
	}
	if len(ifs) > 0 {
		text += "\n\n" + doclang.Display(doclang.IfLabel, lang) + ":\n- " + strings.Join(ifs, "\n- ")
	}
	text += "\n\n" + doclang.Display(doclang.NextStepLabel, lang) + ": " + next
	var hoID string
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		w, err := store.LoadWork(repoDir, strings.ToUpper(strings.TrimSpace(id)))
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("activity %s not found in the backend", id)
		}
		if err != nil {
			return "", err
		}
		if w.State != domain.WorkActive {
			return "", fmt.Errorf("activity %s is %s, not active: a handoff goes on an active work", id, w.State)
		}
		if hoID, err = store.NextID(repoDir, "HO"); err != nil {
			return "", err
		}
		body, logUpto, err := withWorkLog(repoDir, w.ID, text, lang)
		if err != nil {
			return "", err
		}
		now := time.Now().UTC()
		prior, ok, err := pendingHandoffOf(repoDir, w.ID)
		if err != nil {
			return "", err
		}
		if ok {
			if prior.State, err = domain.TransitionHandoff(prior.State, domain.ActionSupersede); err != nil {
				return "", err
			}
			prior.SupersededBy, prior.UpdatedAt = hoID, now
			if err := store.SaveHandoff(repoDir, prior); err != nil {
				return "", err
			}
			if err := store.AppendEvent(repoDir, domain.NewEvent(prior.ID, "handoff.superseded", map[string]string{"by": hoID}, EventActor())); err != nil {
				return "", err
			}
		}
		h := store.Handoff{
			ID:            hoID,
			State:         domain.HandoffPending,
			FromWork:      w.ID,
			Refs:          w.Refs,
			Actor:         resolveActor(defaultWorkActor()),
			FromSession:   CurrentSession(), // F-0525: also recognizes CURSOR_CONVERSATION_ID
			Next:          next,
			Contingencies: ifs,
			LogUpto:       logUpto,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := store.SaveHandoff(repoDir, h); err != nil {
			return "", err
		}
		if err := store.SaveHandoffContent(repoDir, hoID, body+"\n"); err != nil {
			return "", err
		}
		w.HandoffAt, w.UpdatedAt = &now, now
		if err := store.SaveWork(repoDir, w); err != nil {
			return "", err
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(hoID, "handoff.created", map[string]string{"from_work": w.ID, "next": next}, EventActor())); err != nil {
			return "", err
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(w.ID, "work.handoff", map[string]string{"handoff": hoID, "next": next}, EventActor())); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: handoff %s (%s)", hoID, w.ID), nil
	})
	if err != nil {
		return "", err
	}
	return hoID, nil
}

// HandoffBriefBody is the handoff's content without the sections
// HandoffWork composed from fields the record already carries — the
// contingencies and the next step — so a reader that shows those fields does
// not repeat them (F-0421). The giver's brief, the evidence and the work log
// stay. The composed tail is matched where HandoffWork puts it, closing the
// content or opening the work log, so a log entry quoting the same line is
// left alone; a content without it verbatim (composed in another docs
// language) comes back whole. lang is the backend's docs language.
func HandoffBriefBody(lang doclang.Lang, h store.Handoff, content string) string {
	tail := "\n\n" + doclang.Display(doclang.NextStepLabel, lang) + ": " + h.Next
	if len(h.Contingencies) > 0 {
		tail = "\n\n" + doclang.Display(doclang.IfLabel, lang) + ":\n- " + strings.Join(h.Contingencies, "\n- ") + tail
	}
	if i := strings.Index(content, tail+"\n\n"+doclang.Display(doclang.LogLabel, lang)+":\n"); i >= 0 {
		return content[:i] + content[i+len(tail):]
	}
	for _, end := range []string{"\n", ""} {
		if strings.HasSuffix(content, tail+end) {
			return strings.TrimSuffix(content, tail+end) + end
		}
	}
	return content
}

// withWorkLog appends to a handoff brief the work log entries made since the
// previous TAKEN handoff of the same work (all of them when none was) and returns
// the highest entry number carried (F-0397). Without new entries the brief is
// unchanged and the number is the previous one.
func withWorkLog(repoDir, work, brief string, lang doclang.Lang) (string, int, error) {
	hs, err := store.LoadAllHandoffs(repoDir)
	if err != nil {
		return "", 0, err
	}
	prev := 0
	for _, h := range hs {
		if h.FromWork == work && h.State == domain.HandoffTaken { // a superseded or cancelled one was never read
			prev = max(prev, h.LogUpto)
		}
	}
	all, err := store.LoadLog(repoDir, work)
	if err != nil {
		return "", 0, err
	}
	var fresh []store.LogEntry
	for _, e := range all {
		if e.Seq > prev {
			fresh = append(fresh, e)
		}
	}
	if len(fresh) == 0 {
		return brief, prev, nil
	}
	return brief + "\n\n" + doclang.Display(doclang.LogLabel, lang) + ":\n" + RenderWorkLog(fresh), fresh[len(fresh)-1].Seq, nil
}

// PendingHandoffs maps each work with a pending handoff to that handoff
// (B-0140): the card such a work holds waits for someone to take it.
func PendingHandoffs(repoDir string) (map[string]store.Handoff, error) {
	all, err := store.LoadAllHandoffs(repoDir)
	if err != nil {
		return nil, err
	}
	out := map[string]store.Handoff{}
	for _, h := range all {
		if h.State == domain.HandoffPending {
			out[h.FromWork] = h
		}
	}
	return out, nil
}

// pendingHandoffOf is work's pending handoff (at most one, F-0368 crit. 2).
func pendingHandoffOf(repoDir, work string) (store.Handoff, bool, error) {
	all, err := store.LoadAllHandoffs(repoDir)
	if err != nil {
		return store.Handoff{}, false, err
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].FromWork == work && all[i].State == domain.HandoffPending {
			return all[i], true, nil
		}
	}
	return store.Handoff{}, false, nil
}

// lastHandoff is what a session reads of work w before taking over (F-0339):
// its pending HO- (F-0368) as an entry, else its newest legacy entry; ok is
// false when it has neither. ho names the pending HO- ("" for a legacy entry).
func lastHandoff(repoDir string, w store.Work) (e store.HandoffEntry, ho string, ok bool, err error) {
	if w.HandoffAt == nil {
		return e, "", false, nil
	}
	h, ok, err := pendingHandoffOf(repoDir, w.ID)
	if err != nil {
		return e, "", false, err
	}
	if ok {
		body, err := store.LoadHandoffContent(repoDir, h.ID)
		if err != nil {
			return e, "", false, err
		}
		return store.HandoffEntry{Date: h.CreatedAt.Format("2006-01-02"), Author: h.Actor, Text: strings.TrimSpace(body)}, h.ID, true, nil
	}
	hs, err := store.LoadHandoffs(repoDir, w.ID)
	if err != nil || len(hs) == 0 {
		return e, "", false, err
	}
	return hs[len(hs)-1], "", true, nil
}

// HandoffsFor (F-0339 crit. 6) returns, for each active work with a handoff
// that shares a ref with refs (exclude aside), its last entry, with Hint set.
func HandoffsFor(repoDir string, refs []string, exclude string) ([]WorkHandoff, error) {
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return nil, err
	}
	var out []WorkHandoff
	for _, w := range works {
		if w.State != domain.WorkActive || w.ID == exclude || !slices.ContainsFunc(w.Refs, func(r string) bool { return slices.Contains(refs, r) }) {
			continue
		}
		e, ho, ok, err := lastHandoff(repoDir, w)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, WorkHandoff{ID: w.ID, Entry: e, Hint: true, HO: ho})
		}
	}
	return out, nil
}

// ListHandoffs returns every handoff in list order (F-0386 crit. 2, F-0421
// crit. 8): pending first, oldest first, then the closed ones by closing time,
// newest first. The CLI and the API both list through it.
func ListHandoffs(repoDir string) ([]store.Handoff, error) {
	all, err := store.LoadAllHandoffs(repoDir)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(all, handoffOrder)
	return all, nil
}

// handoffClosedAt is when a closed handoff closed: taken_at, else updated_at.
func handoffClosedAt(h store.Handoff) time.Time {
	if h.TakenAt != nil {
		return *h.TakenAt
	}
	return h.UpdatedAt
}

func handoffOrder(a, b store.Handoff) int {
	ap, bp := a.State == domain.HandoffPending, b.State == domain.HandoffPending
	switch {
	case ap && bp:
		return a.CreatedAt.Compare(b.CreatedAt)
	case ap:
		return -1
	case bp:
		return 1
	}
	return handoffClosedAt(b).Compare(handoffClosedAt(a))
}

// WorkTitles maps each work id to its title.
func WorkTitles(repoDir string) (map[string]string, error) {
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(works))
	for _, w := range works {
		m[w.ID] = w.Title
	}
	return m, nil
}

// AmendHandoff changes fields of pending handoff id in place, keeping its
// code (F-0678): next replaces the next step, brief the giver's text (the
// evidence and the work log stay), contingencies the --if lines (nil leaves
// them). Only the fields given change; none is refused. The brief is
// recomposed where HandoffWork put the contingencies and the next step. One
// commit, with handoff.amended naming the fields (returned) and the revision
// that keeps the content it replaced (F-0679).
func AmendHandoff(repoDir, projDir, id string, next, brief *string, contingencies []string) ([]string, error) {
	id, err := canonicalHandoffID(id)
	if err != nil {
		return nil, err
	}
	var fields []string
	if next != nil {
		fields = append(fields, "next")
	}
	if brief != nil {
		fields = append(fields, "brief")
	}
	var ifs []string
	for _, c := range contingencies {
		if c = strings.TrimSpace(c); c != "" {
			ifs = append(ifs, c)
		}
	}
	if contingencies != nil && len(ifs) == 0 {
		return nil, fmt.Errorf("--if is empty: pass \"<condition> → <action>\"")
	}
	if len(ifs) > 0 {
		fields = append(fields, "if")
	}
	if len(fields) == 0 {
		return nil, fmt.Errorf("nothing to amend: pass --next, --file or --if")
	}
	lang := store.DocsLanguage(repoDir)
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		h, err := loadPendingHandoff(repoDir, id)
		if err != nil {
			return "", err
		}
		content, err := store.LoadHandoffContent(repoDir, id)
		if err != nil {
			return "", err
		}
		oldTail := "\n\n" + doclang.Display(doclang.NextStepLabel, lang) + ": " + h.Next
		if len(h.Contingencies) > 0 {
			oldTail = "\n\n" + doclang.Display(doclang.IfLabel, lang) + ":\n- " + strings.Join(h.Contingencies, "\n- ") + oldTail
		}
		var head, rest string
		if i := strings.Index(content, oldTail+"\n\n"+doclang.Display(doclang.LogLabel, lang)+":\n"); i >= 0 {
			head, rest = content[:i], content[i+len(oldTail):]
		} else if strings.HasSuffix(content, oldTail+"\n") {
			head, rest = strings.TrimSuffix(content, oldTail+"\n"), "\n"
		} else {
			return "", fmt.Errorf("handoff %s brief is not in the shape `work handoff` composed: cannot amend it in place", id)
		}
		if next != nil {
			n := strings.TrimSpace(*next)
			if n == "" {
				return "", fmt.Errorf("--next is empty: the next step is what the new session needs first")
			}
			h.Next = n
		}
		if brief != nil {
			b := strings.TrimSpace(*brief)
			if b == "" {
				return "", fmt.Errorf("the brief is empty: pass --file <brief.md>")
			}
			evidence := ""
			if i := strings.LastIndex(head, "\n\n"+doclang.Display(doclang.EvidenceLabel, lang)+":\n"); i >= 0 {
				evidence = head[i:]
			}
			head = b + evidence
		}
		if len(ifs) > 0 {
			h.Contingencies = ifs
		}
		tail := "\n\n" + doclang.Display(doclang.NextStepLabel, lang) + ": " + h.Next
		if len(h.Contingencies) > 0 {
			tail = "\n\n" + doclang.Display(doclang.IfLabel, lang) + ":\n- " + strings.Join(h.Contingencies, "\n- ") + tail
		}
		h.UpdatedAt = time.Now().UTC()
		// F-0679: the content as it was stays readable (cerne show HO- --rev N).
		rev, err := store.ArchiveDocRevision(repoDir, id, "", content)
		if err != nil {
			return "", err
		}
		if err := store.SaveHandoff(repoDir, h); err != nil {
			return "", err
		}
		if err := store.SaveHandoffContent(repoDir, id, head+tail+rest); err != nil {
			return "", err
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, "handoff.amended", map[string]string{"fields": strings.Join(fields, ","), "rev": strconv.Itoa(rev)}, EventActor())); err != nil {
			return "", err
		}
		return "cerne: amend " + id, nil
	})
	return fields, err
}
