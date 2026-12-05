package lint

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// RuleNoteUndelivered: an active note older than the review window that no
// agent received during it (F-0573). Advisory and never acts: only the curator
// retires a note; a note may be right and only badly addressed.
const RuleNoteUndelivered = "note-undelivered"

// UndeliveredWindow is the fixed review window; it is not configurable.
const UndeliveredWindow = 30 * 24 * time.Hour

// UndeliveredNotes lists the active, non-durable notes created before the
// window with no delivery inside it. last is the time of each note's last
// delivery; since is when the log starts on this machine. A log that covers
// less than the window, or an unknown start, lists nothing: the absence would
// say nothing about the notes.
func UndeliveredNotes(notes []store.Note, last map[string]time.Time, since, now time.Time) []string {
	if since.IsZero() || now.Sub(since) < UndeliveredWindow {
		return nil
	}
	cut := now.Add(-UndeliveredWindow)
	var ids []string
	for _, n := range notes {
		if n.State == domain.NoteActive && !n.Durable && n.CreatedAt.Before(cut) && !last[n.ID].After(cut) {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

// NoteUndeliveredFindings is the one advisory line of UndeliveredNotes, naming
// every note (criterion 1 asks for the id), or, while the log is missing or
// younger than the window, the one line saying when the rule starts to speak.
func NoteUndeliveredFindings(notes []store.Note, last map[string]time.Time, since, now time.Time) []Finding {
	if !slices.ContainsFunc(notes, func(n store.Note) bool { return n.State == domain.NoteActive && !n.Durable }) {
		return nil // nothing the rule could ever name
	}
	if since.IsZero() {
		return []Finding{{Rule: RuleNoteUndelivered, Detail: fmt.Sprintf(
			"no delivery log on this machine yet; %s starts to name notes %d days after the first delivery",
			RuleNoteUndelivered, int(UndeliveredWindow/(24*time.Hour)))}}
	}
	if now.Sub(since) < UndeliveredWindow {
		left := int((UndeliveredWindow-now.Sub(since))/(24*time.Hour)) + 1
		return []Finding{{Rule: RuleNoteUndelivered, Detail: fmt.Sprintf(
			"the delivery log on this machine is younger than %d days; %s starts to name notes in %d days",
			int(UndeliveredWindow/(24*time.Hour)), RuleNoteUndelivered, left)}}
	}
	ids := UndeliveredNotes(notes, last, since, now)
	if len(ids) == 0 {
		return nil
	}
	return []Finding{{Rule: RuleNoteUndelivered, Fix: "cerne note gist <id> \"<one line>\"", Detail: fmt.Sprintf(
		"%d active notes reached no agent in %d days: %s — improve the gist ('cerne note gist <id>'), declare or adjust the trigger ('cerne note when <id>'), "+
			"link it to a task ('cerne note link <id> --informs <F-…>') or retire it ('cerne note retire <id>'); a durable note is left out ('cerne note keep <id>')",
		len(ids), int(UndeliveredWindow/(24*time.Hour)), strings.Join(ids, ", "))}}
}
