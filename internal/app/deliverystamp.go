package app

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0355: the "## Entrega" block of a result — the commit and PR that delivered
// the feature as markdown links. It is a projection of the feature's delivery
// data, generated and replaced like cost's "## Custo" (internal/cost/stamp.go).

var (
	entregaHeadingRe = regexp.MustCompile(`^##[ \t]+Entrega[ \t]*$`)
	// a line deliveryBlock writes
	deliveryLineRe = regexp.MustCompile("^- (Commit: \\[`[^`]*`\\]|PR: \\[[^\\]]*\\])\\([^)]*\\)$")
	h2Re             = regexp.MustCompile(`^##[ \t]`)
	prURLRe          = regexp.MustCompile(`^https?://[^/]+/(.+?)(?:/-)?/(?:pull|pulls|merge_requests)/(\d+)/?$`)
)

// sectionSpan locates the first "## " section of result whose heading matches
// heading, ignoring fenced code blocks by the CommonMark rule of doccheck.Fence
// (a quoted example must not hijack the stamp): [start, end) byte offsets, end
// at the next "## " heading outside a fence or the end of the text.
func sectionSpan(result string, heading *regexp.Regexp) (start, end int, ok bool) {
	start, end = -1, len(result)
	var fence doccheck.Fence
	off := 0
	for _, line := range strings.SplitAfter(result, "\n") {
		text := strings.TrimRight(line, "\r\n")
		switch {
		case fence.Line(text):
		case start < 0:
			if heading.MatchString(text) {
				start = off
			}
		case h2Re.MatchString(text):
			return start, off, true
		}
		off += len(line)
	}
	return start, end, start >= 0
}

// entregaSpan is sectionSpan for "## Entrega", ending after its last link line
// when it has one: what follows is a person's text (F-0770).
func entregaSpan(result string) (start, end int, ok bool) {
	start, end, ok = sectionSpan(result, entregaHeadingRe)
	if !ok {
		return start, end, ok
	}
	var fence doccheck.Fence
	off, linksEnd := start, 0
	for _, line := range strings.SplitAfter(result[start:end], "\n") {
		text := strings.TrimRight(line, "\r\n")
		off += len(line)
		if !fence.Line(text) && deliveryLineRe.MatchString(text) {
			linksEnd = off
		}
	}
	if linksEnd > 0 {
		end = linksEnd
	}
	return start, end, true
}

// replaceBlock puts blk where result[start:end] is, a blank line before what
// follows.
func replaceBlock(result string, start, end int, blk string) string {
	if rest := strings.TrimLeft(result[end:], "\n"); rest != "" {
		return result[:start] + blk + "\n" + rest
	}
	return result[:start] + blk
}

// commitLabel is the first 9 characters of the commit URL's last segment.
func commitLabel(commitURL string) string {
	if i := strings.LastIndex(commitURL, "/"); i >= 0 && i < len(commitURL)-1 {
		label := commitURL[i+1:]
		if len(label) > 9 {
			label = label[:9]
		}
		return label
	}
	return commitURL
}

// prLabel is "<owner>/<repo>#<n>" for a PR/MR URL, else the URL itself.
func prLabel(prURL string) string {
	if m := prURLRe.FindStringSubmatch(prURL); m != nil {
		return m[1] + "#" + m[2]
	}
	return prURL
}

// DeliveryLine is the stdout line that says what complete/deliver recorded
// (F-0355 T1), every commit and PR of the feature (F-0554); "" when it carries
// no link. stamped says the result's "## Entrega" block was written by this
// command.
func DeliveryLine(f store.Feature, stamped bool) string {
	var parts []string
	for _, u := range f.DeliveryCommits() {
		parts = append(parts, "commit "+commitLabel(u))
	}
	for _, u := range f.DeliveryMRs() {
		parts = append(parts, "PR "+prLabel(u))
	}
	if len(parts) == 0 {
		return ""
	}
	line := "delivery: " + strings.Join(parts, " · ")
	if stamped {
		line += fmt.Sprintf(" — '## Entrega' in its result (cerne show %s --doc result)", f.ID)
	}
	return line
}

// deliveryBlock renders the "## Entrega" section — document content, pt-BR like
// the "## Custo" block — with every commit, then every PR (F-0554). "" when
// there is nothing to show.
func deliveryBlock(commits, prs []string) string {
	var b strings.Builder
	for _, u := range commits {
		fmt.Fprintf(&b, "- Commit: [`%s`](%s)\n", commitLabel(u), u)
	}
	for _, u := range prs {
		fmt.Fprintf(&b, "- PR: [%s](%s)\n", prLabel(u), u)
	}
	if b.Len() == 0 {
		return ""
	}
	return "## Entrega\n\n" + b.String()
}

// markedSpan locates the line of the marked criteria, outside code fences.
func markedSpan(result string) (start, end int, ok bool) {
	var fence doccheck.Fence
	off := 0
	for _, line := range strings.SplitAfter(result, "\n") {
		text := strings.TrimRight(line, "\r\n")
		if !fence.Line(text) && doclang.IsMarkedTestLine(text) {
			return off, off + len(line), true
		}
		off += len(line)
	}
	return 0, 0, false
}

// stampMarked rewrites the line of the criteria a complete accepted by their
// test marks (F-0795): the earlier one out, then the new one after "## Entrega",
// else before "## Custo", else at the end. No marked criterion, no line.
func stampMarked(result string, marked []int, l doclang.Lang) string {
	for {
		start, end, ok := markedSpan(result)
		if !ok {
			break
		}
		result = replaceBlock(result, start, end, "")
	}
	if len(marked) == 0 {
		return result
	}
	line := doclang.MarkedTestLine(marked, l) + "\n"
	at := len(result)
	if _, end, ok := entregaSpan(result); ok {
		at = end
	} else if start, _, ok := cost.CustoSpan(result); ok {
		at = start
	}
	out := strings.TrimRight(result[:at], "\n") + "\n\n" + line
	if rest := strings.TrimLeft(result[at:], "\n"); rest != "" {
		out += "\n" + rest
	}
	return out
}

// StampDelivery writes the "## Entrega" block into result: replacing the real
// existing block in place, else inserted before "## Custo" when there is one,
// else appended at the end. With no link it returns result unchanged.
func StampDelivery(result string, commits, prs []string) string {
	blk := deliveryBlock(commits, prs)
	if blk == "" {
		return result
	}
	if start, end, ok := entregaSpan(result); ok {
		return replaceBlock(result, start, end, blk)
	}
	if start, _, ok := markedSpan(result); ok { // the line stays beside the block (F-0795)
		return result[:start] + blk + "\n" + result[start:]
	}
	if start, _, ok := cost.CustoSpan(result); ok {
		return result[:start] + blk + "\n" + result[start:]
	}
	return strings.TrimRight(result, "\n") + "\n\n" + blk
}
