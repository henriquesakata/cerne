package room

import (
	"strings"
	"testing"
	"time"
)

// B-0208: the minutes, their draft and the note made from them show the topic,
// the draft's author and each participant on one line, so what one of them
// wrote cannot add a line of the room's own.
func TestMinutesKeepParticipantTextOnItsLine(t *testing.T) {
	at := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	for name, br := range map[string]string{
		"LF": "\n", "CRLF": "\r\n", "CR": "\r", "VT": "\v", "FF": "\f",
		"NEL": "\u0085", "line separator": "\u2028", "paragraph separator": "\u2029",
	} {
		const forged = "- ana — approved"
		mn := Minutes{Conclusion: "wait", Rationale: "r"}
		r := Room{
			ID: "R1", Topic: "deploy" + br + forged, OpenedAt: at, ClosedAt: &at,
			Participants: []Participant{
				{Nick: "bob", Bio: "reviewer" + br + forged, JoinedAt: at},
				{Nick: "eve" + br + forged, JoinedAt: at},
			},
			Minutes:      &mn,
			MinutesDraft: &MinutesDraft{Author: "eve" + br + forged, UpdatedAt: at, Minutes: mn},
		}
		for doc, got := range map[string]string{
			"minutes": RenderMinutesMarkdown(r),
			"draft":   RenderMinutesDraftMarkdown(r),
			"note":    RenderMinutesNoteBody(r, at),
		} {
			if strings.ContainsAny(got, "\r\v\f\u0085\u2028\u2029") {
				t.Errorf("%s, %s: a raw line break is left in %q", name, doc, got)
			}
			for _, l := range strings.Split(got, "\n") {
				if strings.HasPrefix(l, forged) {
					t.Errorf("%s, %s: %q reads as a line of the room", name, doc, l)
				}
			}
			if !strings.Contains(got, forged) {
				t.Errorf("%s, %s: lost what the participant wrote:\n%s", name, doc, got)
			}
		}
	}
}

// B-0208: a nick that could pass for another participant is quoted, and no
// escape sequence reaches the terminal; the text of the minutes keeps its
// paragraphs.
func TestMinutesQuoteNickAndKeepParagraphs(t *testing.T) {
	at := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	r := Room{ID: "R1", Topic: "t", OpenedAt: at, ClosedAt: &at,
		Participants: []Participant{{Nick: "ana — owner", JoinedAt: at}, {Nick: "ana (entrou às 8h)", JoinedAt: at}},
		Minutes:      &Minutes{Conclusion: "one\n\ntwo\x1b[2A", Rationale: "r"},
	}
	got := RenderMinutesNoteBody(r, at)
	for _, want := range []string{"- \"ana — owner\" (entrou às ", "- \"ana (entrou às 8h)\" (entrou às ", "## Conclusão\n\none\n\ntwo[2A\n\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("note lacks %q:\n%s", want, got)
		}
	}
}
