package doccheck

import (
	"errors"
	"regexp"
	"strings"

	"github.com/henriquesakata/cerne/internal/clarify"
	"github.com/henriquesakata/cerne/internal/doclang"
)

// Issue severities and codes of CheckSpecBody. The codes are the approve
// readiness' impediment codes, so one rule speaks one vocabulary (F-0438).
const (
	SeverityError   = "error"
	SeverityWarning = "warning"

	IssueIncompleteSpec = "incomplete-spec"
	IssueBarMissing     = "bar-missing"
	IssueBarMalformed   = "bar-malformed"
	IssueOpenClarify    = "open-clarification"
	IssueUnclosed       = "unclosed-proposal" // chat only: the proposal block never closed
)

// Issue is one finding of CheckSpecBody.
type Issue struct {
	Code     string   `json:"code"`
	Severity string   `json:"severity"`
	Detail   string   `json:"detail"`
	Missing  []string `json:"missing,omitempty"` // the absent sections, on incomplete-spec
}

// CheckSpecBody is the one check of a spec body: the template sections, the
// Gauntlet bar line (skipped in light mode) and the open clarifications (a
// warning, a legitimate question to the human). The approve readiness, the
// lint and the chat all call it, so they cannot disagree (F-0438).
func CheckSpecBody(body []byte, lang doclang.Lang, light bool) []Issue {
	return CheckBody(body, doclang.Spec, lang, light)
}

// CheckBody is CheckSpecBody for a document kind: a bug report (doclang.Bug)
// has its own sections but the same bar and clarification rules.
func CheckBody(body []byte, kind doclang.Kind, lang doclang.Lang, light bool) []Issue {
	var out []Issue
	if missing := MissingSections(body, kind, lang); len(missing) > 0 {
		out = append(out, Issue{IssueIncompleteSpec, SeverityError, "the spec is missing template sections: " + strings.Join(missing, ", "), missing})
	}
	if _, err := SpecBarIn(body, lang); !light && err != nil {
		code := IssueBarMissing
		if errors.Is(err, ErrBarMalformed) {
			code = IssueBarMalformed
		}
		out = append(out, Issue{Code: code, Severity: SeverityError, Detail: err.Error()})
	}
	for _, c := range clarify.Open(string(body)) {
		q := c.Question
		if q == "" {
			q = c.Raw
		}
		out = append(out, Issue{Code: IssueOpenClarify, Severity: SeverityWarning, Detail: q})
	}
	return out
}

var proposalMetadataRe = regexp.MustCompile(`(?i)^(facet|module|components|capability|parent|feature|informs):`)

// ProposalSpecBody is the spec body of a proposal block's inner text: the
// leading "# title" line and the metadata lines (facet:, module:, …) are the
// card's, not the spec's. The chat and "cerne spec check" read a draft the
// same way through it (F-0438).
func ProposalSpecBody(inner string) string {
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(inner, "\r\n", "\n")), "\n")
	if len(lines) > 0 && strings.HasPrefix(lines[0], "# ") {
		lines = lines[1:]
	}
	for len(lines) > 0 && (strings.TrimSpace(lines[0]) == "" || proposalMetadataRe.MatchString(strings.TrimSpace(lines[0]))) {
		lines = lines[1:]
	}
	return strings.Join(lines, "\n")
}

// SectionBody returns the lines after the heading line (exact match, trimmed)
// up to the next markdown heading; nil when the heading is absent.
func SectionBody(body []byte, heading string) []byte {
	lines := strings.Split(string(body), "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == heading {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return nil
	}
	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "#") {
			end = i
			break
		}
	}
	return []byte(strings.Join(lines[start:end], "\n"))
}
