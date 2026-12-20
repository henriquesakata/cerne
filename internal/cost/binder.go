package cost

import (
	"slices"
	"sort"
	"time"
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
