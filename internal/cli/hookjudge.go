package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// judgeWindow is how long an open judge pack silences the subagent block, so a
// forgotten one does not do it for ever.
const judgeWindow = 24 * time.Hour

// sessionCard is the card of the session's binding: the bound feature-family
// id, or the first one the bound work refs. w is that work, nil when the
// binding is no work; id is "" for a work with no card. ok is false without a
// binding or on any error.
func sessionCard(projectID, sess, agent string) (repoDir, id string, w *store.Work, ok bool) {
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return "", "", nil, false
	}
	repoDir = filepath.Join(cacheDir, "repo")
	bound, ok, err := app.CurrentBinding(cacheDir, repoDir, sess, agent)
	if err != nil || !ok {
		return "", "", nil, false
	}
	if work, err := store.LoadWork(repoDir, bound); err == nil {
		return repoDir, taskRef(work.Refs), &work, true
	}
	return repoDir, bound, nil, true
}

// judging reports that a card of the session, the bound one or any the bound
// work refs, has a judge pack drawn less than judgeWindow ago and with no
// verdict: a subagent born now may be the blind judge (B-0176). False on any
// error: the block then goes out whole (N-0021).
func judging(projectID, sess, agent string) bool {
	repoDir, id, w, ok := sessionCard(projectID, sess, agent)
	if !ok || id == "" {
		return false
	}
	cards := []string{id}
	if w != nil {
		cards = slices.DeleteFunc(slices.Clone(w.Refs), func(r string) bool { return !domain.IsFeatureID(r) })
	}
	packs, err := app.OpenJudgePacks(repoDir, cards...)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(packs, func(p app.JudgePack) bool {
		at, err := time.Parse("2006-01-02 15:04:05 UTC", p.At)
		return err == nil && now().Sub(at) < judgeWindow
	})
}

// envelopeText is the SubagentStart script's text, without the work list while
// the payload's session is judging.
func envelopeText(text string, in hookInput) string {
	cfg, _, err := project.LoadConfig(in.CWD)
	if err != nil || !judging(cfg.ProjectID, in.SessionID, in.AgentID) {
		return text
	}
	return withoutWorkList(text)
}

// workListHeader opens the list in the subagent rules, the installed script's
// copy included.
const workListHeader = "ACTIVE WORK RIGHT NOW (cerne work list):"

// withoutWorkList takes from a subagent block the work list, the rule that
// sends the reader to it and the ask for the notes in the report (F-0824). While judging no task follows the list, so after its
// header only the caveats are kept: a title may hold a blank line, so a blank
// line does not end the list. It cuts by header and bullet prefix, so the text
// of an older installed script works too.
func withoutWorkList(text string) string {
	if head, list, ok := strings.Cut(text, workListHeader); ok {
		text = strings.TrimRight(head, "\n")
		if i := strings.LastIndex(list, "\n\n## Caveats"); i >= 0 {
			text += list[i:]
		}
	}
	lines := slices.DeleteFunc(strings.Split(text, "\n"), func(l string) bool {
		return strings.HasPrefix(l, "- BEFORE acting, ") || strings.HasPrefix(l, "- In your final report, ")
	})
	return strings.Join(lines, "\n")
}
