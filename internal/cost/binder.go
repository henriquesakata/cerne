package cost

import (
	"slices"
	"sort"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
)

// Binder answers, from the ledger and the event log, which entity a session
// was bound to at an instant (F-0689): the main-thread binding in force, the
// same rule the tokens follow, capped at the close of the entity it bound.
// A log line carries no subagent id, so a subagent's line follows its
// session's main binding.
type Binder struct {
	bySess map[string][]Bind
	att    attributor
}

// NewBinder reads the ledger and the event log. A project with no ledger gets
// a Binder that binds nothing.
func NewBinder(cacheDir, repoDir string) (*Binder, error) {
	binds, _, err := readLedger(cacheDir)
	if err != nil {
		return nil, err
	}
	att, err := newAttributor(repoDir)
	if err != nil {
		return nil, err
	}
	b := &Binder{bySess: map[string][]Bind{}, att: att}
	for _, x := range binds {
		b.bySess[x.Session] = append(b.bySess[x.Session], x)
	}
	for _, bs := range b.bySess {
		sort.SliceStable(bs, func(i, j int) bool { return bs[i].TS.Before(bs[j].TS) })
	}
	return b, nil
}

// EntityAt is the entity session was bound to at at; "" when none.
func (b *Binder) EntityAt(session string, at time.Time) string {
	e, _ := b.att.entity(b.bySess[session], nil, msg{ts: at})
	return e
}

// entityOfCall is the entity a tool call of a transcript counts on, as its
// tokens do: agent is its subagent, "" on the main thread, and spawned that
// subagent's first message.
func (b *Binder) entityOfCall(session, agent string, spawned, at time.Time) string {
	e, _ := b.att.entity(b.bySess[session], map[string]time.Time{agent: spawned}, msg{ts: at, agent: agent})
	return e
}

// OwnCardAt is the card subagent agent of session was bound to by its own
// binding at at (F-0823); "" without one, once it closed, or on the main thread,
// whose lines follow EntityAt.
func (b *Binder) OwnCardAt(session, agent string, at time.Time) string {
	m := msg{ts: at, agent: agent}
	g, ok := governing(b.bySess[session], m, time.Time{})
	if !ok || agent == "" || g.Agent != agent || b.att.closed(g, at) {
		return ""
	}
	return b.CardOf(g.Entity)
}

// Sessions are the sessions with a binding that resolves to id, sorted.
func (b *Binder) Sessions(id string) []string {
	var out []string
	for sess, bs := range b.bySess {
		for _, x := range bs {
			if b.att.res.resolve(x.Entity) == id {
				out = append(out, sess)
				break
			}
		}
	}
	slices.Sort(out)
	return out
}

// FirstBind is the instant of the first binding that resolves to id; zero
// with none.
func (b *Binder) FirstBind(id string) time.Time {
	var first time.Time
	for _, bs := range b.bySess {
		for _, x := range bs {
			if b.att.res.resolve(x.Entity) == id && (first.IsZero() || x.TS.Before(first)) {
				first = x.TS
			}
		}
	}
	return first
}

// CardOf is the card a recorded id names: itself, or the single card ref of a
// work, as a binding resolves it; "" for anything else.
func (b *Binder) CardOf(id string) string {
	if e := b.att.res.resolve(id); domain.IsFeatureID(e) {
		return e
	}
	return ""
}

// EntityOfCall is the entity a successful or failed cerne command counts on.
// The call log stamps a command when it ends, so two successful commands fall
// off the strict rule of EntityAt:
//   - the one whose hook opened a binding (`feature start`, `work start`): the
//     binding is written a moment after the command ended. It counts for the
//     first main-thread binding after it that opens before the session's next
//     line (next, zero for none);
//   - the one that closed the card (`feature complete`): the closing event is
//     written inside the command, after the session's previous line (prev,
//     zero for none) and before the command's own stamp.
//
// A failed command can still open a binding (B-0142: `feature start` on a card
// already in development fails and its hook binds anyway), so the opener rule
// holds for it; it closes nothing, so the closer rule is for successful ones.
func (b *Binder) EntityOfCall(session string, at, prev, next time.Time, ok bool) string {
	bs := b.bySess[session]
	for _, x := range bs {
		if x.Agent == "" && !x.Retro && x.TS.After(at) {
			if next.IsZero() || !x.TS.After(next) {
				return b.att.res.resolve(x.Entity)
			}
			break
		}
	}
	if !ok {
		return b.EntityAt(session, at)
	}
	if g, found := governing(bs, msg{ts: at}, time.Time{}); found {
		if c, closed := b.att.closeOf(g); closed && !at.Before(c) && c.After(prev) {
			return b.att.res.resolve(g.Entity)
		}
	}
	return b.EntityAt(session, at)
}

// EntityAtOrNext is EntityAt, else the entity of the next main-thread binding
// the session opens: for a hook line (F-0689), whose text stays in the context
// of the card the session works on next. "" with no next binding.
func (b *Binder) EntityAtOrNext(session string, at time.Time) string {
	if e := b.EntityAt(session, at); e != "" {
		return e
	}
	for _, x := range b.bySess[session] {
		if x.Agent == "" && !x.Retro && x.TS.After(at) {
			return b.att.res.resolve(x.Entity)
		}
	}
	return ""
}
