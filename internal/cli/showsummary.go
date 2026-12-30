package cli

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/compile"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
)

// show of a delivered card without --doc, --all or --json (F-0778).

// maxSummaryResult is how many characters of the Result section the summary
// prints before cutting it.
const maxSummaryResult = 1500

var listItem = regexp.MustCompile(`^([-*+]|\d{1,3}[.)]) `)

// defaultView narrows a feature's documents for the text read that asked for
// none of them: a delivered card's summary, else the document of its stage.
func (r *showResult) defaultView(repoDir, id string, state domain.FeatureState) {
	delivered := state == domain.StateImplemented || state == domain.StateDone
	if !delivered || !r.summaryView(repoDir, id) {
		r.stageView(state, id)
	}
}

// summaryView replaces the documents with the Result section, the card's
// experience and a line per document; the blocks after them stay. False, and
// nothing changed, when the result has no such section.
func (r *showResult) summaryView(repoDir, id string) bool {
	docs := map[string]string{}
	var blocks []showDoc
	for _, d := range r.content {
		if slices.Contains(featureDocNames, d.name) {
			docs[d.name] = d.body
		} else {
			blocks = append(blocks, d)
		}
	}
	heading, body := compile.ResultSection(docs["result"])
	if body == "" {
		return false
	}
	if short, cut := cutAtParagraph(body, maxSummaryResult-utf8.RuneCountInString(heading)); cut {
		body = short + "\n\n(continues: cerne show " + id + " --doc result)"
	}
	summary := []showDoc{{"", heading + "\n\n" + body}}
	// no experience, or one that cannot be read: the summary goes without it
	if exp, err := app.ExperienceOf(repoDir, id); err == nil {
		_, text, _ := strings.Cut(exp.Text, "\n") // its first line repeats the header
		summary = append(summary, showDoc{experienceDoc, strings.TrimRight(text, "\n")})
	}
	var lines []string
	for _, d := range app.OtherDocs(nil, docs) {
		lines = append(lines, fmt.Sprintf("%s (%d lines): cerne show %s --doc %s", d.Name, d.Lines, id, d.Name))
	}
	summary = append(summary, showDoc{"documents", strings.Join(lines, "\n")})
	r.content = append(summary, blocks...)
	return true
}

// cutAtParagraph keeps the whole paragraphs of s that fit in max characters,
// and the first one even when it alone does not; cut reports that text was
// left out. A paragraph ends at a blank line or before a list item, never
// inside a code fence, and a heading is never the end.
// ponytail: one paragraph longer than max is printed whole.
func cutAtParagraph(s string, max int) (string, bool) {
	if utf8.RuneCountInString(s) <= max {
		return s, false
	}
	var fence doccheck.Fence
	end, off := 0, 0
	for _, line := range strings.SplitAfter(s, "\n") {
		blank := strings.TrimSpace(line) == ""
		if !fence.Line(strings.TrimRight(line, "\n")) && (blank || listItem.MatchString(line)) && off > 0 {
			kept := strings.TrimSpace(s[:off])
			if end > 0 && utf8.RuneCountInString(kept) > max {
				break
			}
			if !strings.HasPrefix(kept[strings.LastIndex(kept, "\n")+1:], "#") {
				end = off
			}
		}
		off += len(line)
	}
	if end == 0 {
		return s, false
	}
	return strings.TrimSpace(s[:end]), true
}
