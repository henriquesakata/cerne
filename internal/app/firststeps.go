package app

import "github.com/henriquesakata/cerne/internal/domain"

// FirstStep is one first step of a new project and whether its event exists.
type FirstStep struct {
	Key  string
	Done bool
}

// FirstSteps derives the first-use checklist (E-0004) from the event log:
// nothing is stored for it. Empty once any feature was accepted. Keys: ask
// (feature.created), approve (feature.approved), accept (feature.accepted);
// *.imported events mark nothing. In a knowledge project (F-0529) the keys are
// note (note.created) and reference (reference.created), empty once both
// exist; feature events change nothing there.
func FirstSteps(events []domain.Event, knowledge bool) []FirstStep {
	if knowledge {
		var note, ref bool
		for _, ev := range events {
			switch ev.Type {
			case "note.created":
				note = true
			case "reference.created":
				ref = true
			}
		}
		if note && ref {
			return nil
		}
		return []FirstStep{{"note", note}, {"reference", ref}}
	}
	var created, approved bool
	for _, ev := range events {
		switch ev.Type {
		case "feature.created":
			created = true
		case "feature.approved":
			approved = true
		case "feature.accepted":
			return nil
		}
	}
	return []FirstStep{{"ask", created}, {"approve", approved}, {"accept", false}}
}
