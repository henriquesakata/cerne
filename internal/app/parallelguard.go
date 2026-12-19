package app

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// Parallel-implementation guard (F-0257): the Activity registry (F-0130/F-0208)
// already records who is on what, but nothing mechanical stopped a second
// session from implementing the same feature — `feature start` never consulted
// it (F-0253 shipped twice, one MR wasted). The guard runs at the point where
// the rework is born: entering development. Identity is the session binding
// (F-0151) first, actor second — `user@host` cannot tell two sessions on one
// machine apart, so an ambiguous match warns instead of blocking (a project
// without hooks must not get a false refusal on the normal F-0208 flow).

// ErrActiveWorkElsewhere is the sentinel for a start refused because another
// session or actor already has active work on the feature.
var ErrActiveWorkElsewhere = errors.New("another session is already working on this feature")

// parallelWork names one active work that collides with a start or an amend.
// Session is the newest other session bound to it ("" without session
// evidence, as in the start) and Signal the age of its last signal (F-0485).
// Card is the live child it was found on, for an amend ("" on the card itself).
type parallelWork struct {
	ID      string
	Actor   string
	Title   string
	Age     time.Duration
	Session string
	Signal  time.Duration
	Card    string
	// NoSignal marks a session recorded on the work (F-0674) with no binding
	// file on this machine: the session is known, its liveness is not.
	NoSignal bool
	// Handoff is the work's pending HO- (B-0140): the session that held the
	// card passed it on and nobody took it yet.
	Handoff string
}

func (p parallelWork) line() string {
	s := "  " + p.ID
	if p.Card != "" {
		s += "  on " + p.Card
	}
	s += fmt.Sprintf("  actor: %s  age: %s", p.Actor, shortAge(p.Age))
	if p.Session != "" {
		s += "  " + sessionSignalText(p.Session, shortAge(p.Signal), p.NoSignal)
	}
	if p.Handoff != "" {
		s += "  " + handoffText(p.Handoff)
	}
	return s + "  " + p.Title
}

// handoffText is the fragment that says a holder's work waits in a pending
// handoff and how to take it (B-0140).
func handoffText(ho string) string {
	return fmt.Sprintf("handoff %s pending: cerne handoff take %s", ho, ho)
}

// sessionSignalText is the "session: <8> signal <age> ago" fragment, or the
// "(no signal on this machine)" one when the session is known only from the
// work (F-0674).
func sessionSignalText(session, age string, noSignal bool) string {
	if noSignal {
		return fmt.Sprintf("session: %s (no signal on this machine)", session)
	}
	return fmt.Sprintf("session: %s signal %s ago", session, age)
}

// shortAge renders a work's age the way `cerne work list` does.
func shortAge(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// myActors lists the identities this process may have registered work under:
// `work start` stamps "<user>@<host>" while the auto-work path prefers
// CERNE_ACTOR, so a single session can own works under either name — comparing
// against only one of them turns the agent's own pickup work into a foreign
// match and blocks the F-0208 flow.
func myActors() []string {
	actors := []string{defaultWorkActor()}
	if a := autoWorkActor(); a != actors[0] {
		actors = append(actors, a)
	}
	return actors
}

// classifyParallelWorks partitions the active works referencing featureID:
// foreign ones (provably another session, or another actor) refuse the start,
// ambiguous ones (one of my own actor identities, with no session evidence
// either way) only warn. Works a session of mine (main thread or subagent)
// holds are this session's own and never surface. sessions maps a work to the
// sessions bound to it (WorkSessions, newest signal first): a W- binding and a
// card binding after `feature start` alike (F-0485).
// A work carrying the session that opened it (F-0674) is decided by that
// session alone, ahead of any other evidence: mine (or my subagent's) is
// skipped, another's is foreign, with the newest binding file of that session
// on this machine — whatever entity it points to — as its signal. all is the
// raw binding list (SessionSignals); the ones in sessions count too. A process
// that cannot name its own session (a shell or server without CERNE_SESSION)
// cannot tell its own recorded work from a sibling session's under the same
// actor: that work falls through to the actor rule below, as before F-0674.
func classifyParallelWorks(works []store.Work, featureID string, mine []string, mySession string, sessions map[string][]SessionSignal, now time.Time, all ...SessionSignal) (foreign, ambiguous []parallelWork) {
	for _, w := range works {
		if w.State != domain.WorkActive || !slices.Contains(w.Refs, featureID) {
			continue
		}
		pw := toParallelWork(w, now)
		if w.Session != "" && (mySession != "" || !slices.Contains(mine, w.Actor)) {
			if w.Session == mySession {
				continue
			}
			pw.Session = w.Session[:min(8, len(w.Session))]
			if last, ok := lastSignalOf(w.Session, all, sessions); ok {
				pw.Signal = now.Sub(last)
			} else {
				pw.NoSignal = true
			}
			foreign = append(foreign, pw)
			continue
		}
		if mySession != "" {
			var other *SessionSignal
			mineHere := false
			for i, s := range sessions[w.ID] {
				if s.Session == mySession {
					mineHere = true
				} else if other == nil {
					other = &sessions[w.ID][i]
				}
			}
			if mineHere {
				continue // this session's own registration (F-0208 pickup)
			}
			if other != nil {
				pw.Session, pw.Signal = other.Session[:min(8, len(other.Session))], now.Sub(other.LastSignal)
				foreign = append(foreign, pw)
				continue
			}
		}
		// A pre-F-0350 work carries the bare "agent", shared by every agent on
		// every machine: it proves nothing either way, so it only warns.
		if !slices.Contains(mine, w.Actor) && w.Actor != legacyAgentActor {
			foreign = append(foreign, pw)
		} else {
			ambiguous = append(ambiguous, pw)
		}
	}
	return foreign, ambiguous
}

// lastSignalOf is the newest binding file of session sess (main thread or
// subagent) among all and the per-work bindings.
func lastSignalOf(sess string, all []SessionSignal, sessions map[string][]SessionSignal) (last time.Time, ok bool) {
	see := func(s SessionSignal) {
		if s.Session == sess && s.LastSignal.After(last) {
			last, ok = s.LastSignal, true
		}
	}
	for _, s := range all {
		see(s)
	}
	for _, ss := range sessions {
		for _, s := range ss {
			see(s)
		}
	}
	return last, ok
}

// boundAnywhere reports whether any session holds the binding for work id.
func boundAnywhere(bindings map[string]string, id string) bool {
	return slices.Contains(slices.Collect(maps.Values(bindings)), id)
}

// boundElsewhere reports whether some session other than mySession holds the
// binding for work id. A subagent's <session>.<agent> key belongs to its
// session: a subagent of mine is not elsewhere (F-0376).
func boundElsewhere(bindings map[string]string, id, mySession string) bool {
	for key, bound := range bindings {
		if sess, _ := splitBindingName(key); bound == id && sess != mySession {
			return true
		}
	}
	return false
}

func toParallelWork(w store.Work, now time.Time) parallelWork {
	return parallelWork{ID: w.ID, Actor: w.Actor, Title: w.Title, Age: now.Sub(w.CreatedAt)}
}

// guardParallelStart enforces the guard for a feature entering development:
// without force a foreign active work refuses the transition (nothing is
// written); with force it passes reporting forced and the crossed works' ids,
// so the caller marks the override on the event. Ambiguous matches come back
// as warnings.
func guardParallelStart(repoDir, projDir, featureID string, force bool) (forced bool, crossed, warnings []string, err error) {
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return false, nil, nil, err
	}
	// ponytail: cache-binding evidence stays off (sessions nil). Since F-0325
	// every agent session exports CERNE_SESSION, and a binding file outlives
	// its session — the same person after /clear or a restart has a new id, so
	// feeding it would turn the F-0208 ambiguous warning into a hard refusal
	// (critic C14). Only the session recorded on the work (F-0674) decides:
	// it is the proof of who opened it. Turn the cache evidence back on when
	// sessions carry liveness.
	signals := SessionSignals(filepath.Dir(repoDir))
	foreign, ambiguous := classifyParallelWorks(works, featureID, myActors(), CurrentSession(), nil, time.Now().UTC(), signals...)
	if len(foreign) > 0 {
		hos, err := PendingHandoffs(repoDir)
		if err != nil {
			return false, nil, nil, err
		}
		for i := range foreign {
			foreign[i].Handoff = hos[foreign[i].ID].ID
		}
	}
	for _, p := range ambiguous {
		warnings = append(warnings, fmt.Sprintf("warning: %s is active on %s (same actor, session unknown) — confirm nobody else is implementing it", p.ID, featureID))
	}
	if len(foreign) == 0 {
		return false, nil, warnings, nil
	}
	if force {
		for _, p := range foreign {
			crossed = append(crossed, p.ID)
		}
		return true, crossed, warnings, nil
	}
	return false, nil, nil, fmt.Errorf("%w (%s):\n%s\nstop and confirm with them before implementing; the holding session hands it over with 'cerne work handoff' (a pending one is taken with 'cerne handoff take'), or use --force to take it over", ErrActiveWorkElsewhere, featureID, workLines(foreign))
}

// takeOverAutoWorks gives the starter's actor and session to the crossed auto
// works that are only about featureID (F-0674): the forced start takes the
// card, so its pickup work is no longer another session's — the start does not
// open a duplicate and the starter's complete does not refuse, even from a
// shell with no session. Other crossed works stay as they are (F-0257).
func takeOverAutoWorks(repoDir, featureID string, crossed []string) error {
	sess, actor := CurrentSession(), autoWorkActor()
	for _, id := range crossed {
		w, err := store.LoadWork(repoDir, id)
		if err != nil {
			return err
		}
		if !w.Auto || len(w.Refs) != 1 || w.Refs[0] != featureID || w.State != domain.WorkActive {
			continue
		}
		w.Actor, w.Session, w.UpdatedAt = actor, sess, time.Now().UTC()
		if err := store.SaveWork(repoDir, w); err != nil {
			return err
		}
	}
	return nil
}

// liveChildren is id's direct children still in flight (candidate, approved,
// in development), sorted by id: cards decomposed from its current text.
func liveChildren(features []store.Feature, id string) []store.Feature {
	var out []store.Feature
	for _, c := range store.ChildrenByParent(features)[id] {
		if c.State == domain.StateCandidate || c.State == domain.StateApproved || c.State == domain.StateInDevelopment {
			out = append(out, c)
		}
	}
	return out
}

// classifyAmendWorks is classifyParallelWorks over the card id and each of
// its live children, each work once (F-0485): in the case that motivated it,
// the other session's work was on the child task, not on the epic.
func classifyAmendWorks(works []store.Work, features []store.Feature, id string, mine []string, mySession string, sessions map[string][]SessionSignal, now time.Time, all ...SessionSignal) (foreign, ambiguous []parallelWork) {
	cards := []string{id}
	for _, c := range liveChildren(features, id) {
		cards = append(cards, c.ID)
	}
	seen := map[string]bool{}
	for _, card := range cards {
		fs, as := classifyParallelWorks(works, card, mine, mySession, sessions, now, all...)
		for _, group := range []struct {
			in  []parallelWork
			out *[]parallelWork
		}{{fs, &foreign}, {as, &ambiguous}} {
			for _, p := range group.in {
				if seen[p.ID] {
					continue
				}
				seen[p.ID] = true
				if card != id {
					p.Card = card
				}
				*group.out = append(*group.out, p)
			}
		}
	}
	return foreign, ambiguous
}

// guardAmend is the session guard of a spec or plan amend on f (F-0485): the
// start's guard with session evidence on — the amend is rare, so a refusal
// after /clear costs one --force, while two agent sessions on one machine
// share the actor and only the session tells them apart. Without force a
// foreign work refuses, naming who is on the card, what the amend causes in
// f's state and what was written against the current text; nothing is
// written. With force the crossed works' ids come back for the event, their
// lines in notes. Same-actor works with no session evidence only warn.
func guardAmend(repoDir string, f store.Feature, doc string, force bool) (crossed, notes []string, err error) {
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return nil, nil, err
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, nil, err
	}
	sess := CurrentSession() // F-0525: also recognizes CURSOR_CONVERSATION_ID in Cursor shells
	signals := SessionSignals(filepath.Dir(repoDir))
	sessions := WorkSessions(works, signals)
	foreign, ambiguous := classifyAmendWorks(works, features, f.ID, myActors(), sess, sessions, time.Now().UTC(), signals...)
	why := "same actor, no session bound on this machine"
	if sess == "" {
		why = "same actor; no session identity (CERNE_SESSION or CURSOR_CONVERSATION_ID), so sessions are not compared"
	}
	for _, p := range ambiguous {
		notes = append(notes, fmt.Sprintf("warning: %s is active on %s (%s) — confirm nobody else is working on it", p.ID, cmpOr(p.Card, f.ID), why))
	}
	var against []string
	if plan, _ := os.ReadFile(FeatureDocPath(repoDir, f.ID, "plan.md")); doc == "spec" && doccheck.HasRealContent(plan) {
		against = append(against, "plan.md")
	}
	for _, c := range liveChildren(features, f.ID) {
		against = append(against, fmt.Sprintf("%s (%s)", c.ID, c.State))
	}
	effect := string(f.State) + ": the " + doc + " amend takes effect at once, with no re-approval"
	if f.State == domain.StateApproved && doc == "spec" {
		effect = "approved: a spec that differs from the approved one stales the approval — 'cerne feature start' refuses until the owner re-approves"
	}
	if len(against) > 0 {
		effect += "\nwritten against the current " + doc + ": " + strings.Join(against, ", ")
	}
	if len(foreign) > 0 && !force {
		return nil, nil, fmt.Errorf("%w (%s or its live children):\n%s\n%s\nstop and confirm with them before amending — an old signal can mean that session ended; use --force to amend anyway", ErrActiveWorkElsewhere, f.ID, workLines(foreign), effect)
	}
	if len(foreign) > 0 {
		notes = append(notes, "forced past active work of another session or actor:\n"+workLines(foreign))
	}
	for _, p := range foreign {
		crossed = append(crossed, p.ID)
	}
	if f.State == domain.StateInDevelopment {
		notes = append(notes, strings.Replace(effect, "the current", "the previous", 1))
	}
	return crossed, notes, nil
}

// workLines renders one line per work, joined.
func workLines(ps []parallelWork) string {
	lines := make([]string, len(ps))
	for i, p := range ps {
		lines[i] = p.line()
	}
	return strings.Join(lines, "\n")
}

// sessionBindingsIn reads the session→entity bindings under cacheDir as is
// (no liveness check), keyed by file name — <session> or <session>.<agent>
// (F-0376); nil when there are none.
func sessionBindingsIn(cacheDir string) map[string]string {
	entries, err := os.ReadDir(filepath.Join(cacheDir, sessionsSubdir))
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(cacheDir, sessionsSubdir, e.Name()))
		if err != nil {
			continue
		}
		out[e.Name()] = strings.TrimSpace(string(raw))
	}
	return out
}

// boundHere reports whether session sess — its main thread or one of its
// subagents — holds the binding for work id (F-0376).
func boundHere(bindings map[string]string, id, sess string) bool {
	for key, bound := range bindings {
		if s, _ := splitBindingName(key); bound == id && sess != "" && s == sess {
			return true
		}
	}
	return false
}

// Holder is one active work of another session or actor on a card, as `next`,
// `show` and the complete/work-start guards report it (F-0650). Session is ""
// when no session bound to the work is known on this machine (an actor and an
// age is all another machine leaves).
type Holder struct {
	Work    string `json:"work"`
	Actor   string `json:"actor"`
	Age     string `json:"age"`
	Session string `json:"session,omitempty"`
	Signal  string `json:"signal,omitempty"`
	Handoff string `json:"handoff,omitempty"` // pending HO- of the work (B-0140)
}

// Line renders the holder the way `cerne work list` does.
func (h Holder) Line() string {
	s := fmt.Sprintf("%s  actor: %s  age: %s", h.Work, h.Actor, h.Age)
	if h.Session != "" {
		s += "  " + sessionSignalText(h.Session, h.Signal, h.Signal == "")
	}
	if h.Handoff != "" {
		s += "  " + handoffText(h.Handoff)
	}
	return s
}

// CardHolders returns, per card, the active works another session or another
// actor holds on it (F-0650), read through the same classification as the
// start and amend guards but with session evidence on, like the amend: this
// session and its subagents never appear. One read of works and bindings
// serves every card.
func CardHolders(repoDir string, cards ...string) (map[string][]Holder, error) {
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return nil, err
	}
	hos, err := PendingHandoffs(repoDir)
	if err != nil {
		return nil, err
	}
	sess := CurrentSession()
	signals := SessionSignals(filepath.Dir(repoDir))
	sessions := WorkSessions(works, signals)
	now := time.Now().UTC()
	out := map[string][]Holder{}
	for _, card := range cards {
		foreign, _ := classifyParallelWorks(works, card, myActors(), sess, sessions, now, signals...)
		for _, p := range foreign {
			h := Holder{Work: p.ID, Actor: p.Actor, Age: shortAge(p.Age), Session: p.Session, Handoff: hos[p.ID].ID}
			if p.Session != "" && !p.NoSignal {
				h.Signal = shortAge(p.Signal)
			}
			out[card] = append(out[card], h)
		}
	}
	return out, nil
}
