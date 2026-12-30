package app

import (
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// DreamCarrier is what carries the cost of a delegated pass (F-0731), kept with
// the pass until it is collected.
type DreamCarrier struct {
	Work   string `json:"work,omitempty"`   // a work, or the card the session is bound to
	Shared bool   `json:"shared,omitempty"` // the pass did not open it, so it does not close it
}

// CarryDreamPass picks what carries the cost of the pass an agent's session is
// about to answer, with the line that says it; prev is the carrier of the pass
// this one replaces. A session with a live registration keeps it: the binding
// never moves. Else the pass gets a work of its own, the previous one when it
// was not collected yet. The "(active)" lines are what 'cerne hook bind-work'
// reads.
func CarryDreamPass(repoDir, projDir, sess string, notes bool, prev DreamCarrier) (DreamCarrier, string, error) {
	var own store.Work // the work prev opened, while it is this session's and open
	if prev.Work != "" && !prev.Shared {
		if w, err := store.LoadWork(repoDir, prev.Work); err == nil && w.State == domain.WorkActive && w.Session == sess {
			own = w
		}
	}
	id, bound, err := CurrentBinding(filepath.Dir(repoDir), repoDir, sess, "")
	if err != nil {
		return DreamCarrier{}, "", err
	}
	if bound {
		if id == own.ID {
			return prev, "", nil
		}
		line := fmt.Sprintf("The cost of this pass is counted on %s, which this session is bound to.", id)
		return DreamCarrier{Work: id, Shared: true}, line, nil
	}
	if own.ID != "" {
		return prev, fmt.Sprintf("%s still carries this pass (active) — %s", own.ID, own.Title), nil
	}
	w, err := StartWork(repoDir, projDir, doclang.DreamWorkTitle(store.DocsLanguage(repoDir), notes), nil, "", true, nil, "")
	if err != nil {
		return DreamCarrier{}, "", err
	}
	return DreamCarrier{Work: w.ID}, fmt.Sprintf("%s carries this pass (active) — %s (actor: %s)", w.ID, w.Title, w.Actor), nil
}

// DreamRun is how one collection of a dreaming pass ran (F-0731): the cerne
// that ran it, how it reached the model and where its cost is. It goes into the
// collection's event; an empty field is not written.
type DreamRun struct {
	Version, Mode string
	Work          string // the work or card that carries the cost, delegation only
	Pass          string // the same on every collection of one pass over the notes
	Shared        bool   // the work was open before the pass and is not only its own
	Model         string
	InputTokens   int
	OutputTokens  int
	Unmeasured    string // why an API pass has no tokens: never written as zero
}

// payload writes r into the fields of a collection's event.
func (r DreamRun) payload(into map[string]string) {
	shared := ""
	if r.Shared {
		shared = "true"
	}
	for k, v := range map[string]string{"version": r.Version, "mode": r.Mode, "work": r.Work, "pass": r.Pass,
		"shared": shared, "model": r.Model, "unmeasured": r.Unmeasured} {
		if v != "" {
			into[k] = v
		}
	}
	if r.InputTokens+r.OutputTokens > 0 {
		into["input_tokens"], into["output_tokens"] = strconv.Itoa(r.InputTokens), strconv.Itoa(r.OutputTokens)
	}
}
