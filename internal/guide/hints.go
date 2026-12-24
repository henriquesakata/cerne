package guide

import "regexp"

// Hint is a one-line tip the tool-notes hook shows once per session when a
// shell command takes a long way that has a shortcut (F-0605). Question is
// what `cerne guide` answers with the FAQ entry that explains the short form.
type Hint struct {
	ID       string
	Match    *regexp.Regexp
	Text     string
	Question string
}

// ponytail: one match per command, never a sequence; a sequence needs the
// session history (spec F-0605, design decisions).
var hints = []Hint{
	{
		ID:       "deliver-mr",
		Match:    regexp.MustCompile(`\bcerne\s+feature\s+deliver\b[^;&|\n]*--mr\b`),
		Text:     "`cerne feature complete <id> --mr <url>` records the PR in the complete itself; no separate deliver.",
		Question: "record the PR link when completing a feature without a separate deliver",
	},
	{
		ID:       "accept-merged-id",
		Match:    regexp.MustCompile(`\bcerne\s+feature\s+accept\b[^;&|\n]*(?:\b[A-Z]-\d+\b[^;&|\n]*--merged\b|--merged\b[^;&|\n]*\b[A-Z]-\d+\b)`),
		Text:     "without an id, `cerne feature accept --merged` sweeps every merged card; `cerne feature wait <id> --for done` in the background (never in `claude -p`) records the accept the moment the PR merges.",
		Question: "wait for the human to merge the PR and record the acceptance",
	},
}

// Hints returns the table, for a test that walks it.
func Hints() []Hint { return hints }

// HintsFor returns the hints whose pattern matches the whole shell command.
func HintsFor(command string) []Hint {
	var out []Hint
	for _, h := range hints {
		if h.Match.MatchString(command) {
			out = append(out, h)
		}
	}
	return out
}
