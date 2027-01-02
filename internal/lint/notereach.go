package lint

import (
	"fmt"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// RuleNoteUnreachable: active notes with no trigger and no link (E-0005
// criterion 14): no edit or command shows them by declaration and no task
// links them, so they reach an agent only through a component it shares with
// the task, a file both cite, or a search.
// From noteReachMany notes without a trigger on, linked or not, the line points
// to the pass that proposes them instead (F-0783).
// Advisory, one line with the count; the triage is the curator's.
const RuleNoteUnreachable = "note-unreachable"

// NoteReachPass is the Fix of the line about many notes without a condition.
const NoteReachPass = "cerne dream --notes"

const noteReachMany = 10

// noteReachFindings is the one line of the active notes without When: all of
// them when they are many, those also without Informs otherwise.
func noteReachFindings(notes []store.Note) []Finding {
	active, bare := 0, 0
	var ids []string
	for _, n := range notes {
		if n.State != domain.NoteActive {
			continue
		}
		active++
		if len(domain.WithoutAbout(n.When)) == 0 {
			bare++
			if len(n.Informs) == 0 {
				ids = append(ids, n.ID)
			}
		}
	}
	if bare >= noteReachMany {
		return []Finding{{Rule: RuleNoteUnreachable, Fix: NoteReachPass, Detail: fmt.Sprintf(
			"%d of %d active notes have no condition, so no edit or command shows them: run '%s' — it proposes a condition for each, and a person accepts them by group",
			bare, active, NoteReachPass)}}
	}
	if len(ids) == 0 {
		return nil
	}
	return []Finding{{Rule: RuleNoteUnreachable, Fix: "cerne note link <id> --informs <F-…>", Detail: fmt.Sprintf(
		"%d active notes have no trigger and no link, so they reach an agent only through a shared component, a file both cite or a search: %s — give one a trigger "+
			"('cerne note when <id> edit:<path>|bash:<words>') or link it to the work it informs ('cerne note link <id> --informs <F-…>')",
		len(ids), capNames(ids))}}
}

// ConditionQueue are the active notes that wait for a condition (F-0820), in
// the order given: those with none, that no collected pass answered and no
// open proposal holds. The short pass takes them and the lint counts them.
func ConditionQueue(notes []store.Note, proposals []store.DreamProposal, events []domain.Event) []store.Note {
	out := map[string]bool{} // answered, or waiting for a person
	for _, e := range events {
		if e.Type != "dream.notes_ingested" {
			continue
		}
		// The short pass says which notes it answered; of a whole one, every note
		// of a collected part was.
		ids := e.Payload["notes_read"]
		if e.Payload["due"] == "true" {
			ids = e.Payload["notes_answered"]
		}
		for _, id := range strings.Split(ids, ",") {
			out[domain.CanonicalID(id)] = true
		}
	}
	for _, p := range proposals {
		if p.Status == store.DreamOpen {
			for _, id := range strings.Split(p.Target, ",") {
				out[id] = true
			}
		}
	}
	var wait []store.Note
	for _, n := range notes {
		if n.State == domain.NoteActive && len(domain.WithoutAbout(n.When)) == 0 && !out[n.ID] {
			wait = append(wait, n)
		}
	}
	return wait
}
