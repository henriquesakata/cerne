package app

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0355: the "## Entrega" block of a result — the commit and PR that delivered
// the feature as markdown links. It is a projection of the feature's delivery
// data, generated and replaced like cost's "## Custo" (internal/cost/stamp.go).

var (
	entregaHeadingRe = regexp.MustCompile(`^##[ \t]+Entrega[ \t]*$`)
	custoHeadingRe   = regexp.MustCompile(`^##[ \t]+Custo[ \t]*$`)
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

// StampDelivery writes the "## Entrega" block into result: replacing the real
// existing block in place, else inserted before "## Custo" when there is one,
// else appended at the end. With no link it returns result unchanged.
func StampDelivery(result string, commits, prs []string) string {
	blk := deliveryBlock(commits, prs)
	if blk == "" {
		return result
	}
	if start, end, ok := sectionSpan(result, entregaHeadingRe); ok {
		if end < len(result) {
			return result[:start] + blk + "\n" + result[end:]
		}
		return result[:start] + blk
	}
	if start, _, ok := sectionSpan(result, custoHeadingRe); ok {
		return result[:start] + blk + "\n" + result[start:]
	}
	return strings.TrimRight(result, "\n") + "\n\n" + blk
}
