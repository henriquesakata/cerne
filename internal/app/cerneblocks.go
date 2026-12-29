package app

import (
	"regexp"
	"strings"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/store"
)

// cerneBlocks are the sections of stored, f's result, that cerne wrote and a
// file does not own: "## Entrega" for a card with delivery links, "## Custo"
// with a real anchor (losing it would lower the recorded cost).
func cerneBlocks(f store.Feature, stored string) []*regexp.Regexp {
	var blocks []*regexp.Regexp
	if len(f.DeliveryCommits())+len(f.DeliveryMRs()) > 0 {
		blocks = append(blocks, entregaHeadingRe)
	}
	if _, _, ok := cost.AnchorCounters(stored); ok {
		blocks = append(blocks, custoHeadingRe)
	}
	return blocks
}

// authoredText is result without those blocks: what its authors wrote.
func authoredText(result string, blocks []*regexp.Regexp) string {
	for _, heading := range blocks {
		if start, end, ok := sectionSpan(result, heading); ok {
			result = result[:start] + result[end:]
		}
	}
	return strings.TrimSpace(result)
}

// carryBlocks is content with stored's blocks in place of its own, appended
// where it has none.
func carryBlocks(content, stored string, blocks []*regexp.Regexp) string {
	for _, heading := range blocks {
		start, end, ok := sectionSpan(stored, heading)
		if !ok {
			continue
		}
		block := strings.TrimRight(stored[start:end], "\n") + "\n"
		start, end, ok = sectionSpan(content, heading)
		switch {
		case !ok:
			content = strings.TrimRight(content, "\n") + "\n\n" + block
		case end < len(content):
			content = content[:start] + block + "\n" + content[end:]
		default:
			content = content[:start] + block
		}
	}
	return content
}
