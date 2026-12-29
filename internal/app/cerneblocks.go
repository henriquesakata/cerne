package app

import (
	"strings"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/store"
)

// blockSpan reads where one of cerne's blocks is in a result.
type blockSpan func(string) (start, end int, ok bool)

// cerneBlocks are the sections of stored, f's result, that cerne wrote and a
// file does not own: "## Entrega" for a card with delivery links, "## Custo"
// with a real anchor (losing it would lower the recorded cost).
func cerneBlocks(f store.Feature, stored string) []blockSpan {
	var blocks []blockSpan
	if len(f.DeliveryCommits())+len(f.DeliveryMRs()) > 0 {
		blocks = append(blocks, entregaSpan)
	}
	if _, _, ok := markedSpan(stored); ok { // before "## Custo", whose span would take it
		blocks = append(blocks, markedSpan)
	}
	if _, _, ok := cost.AnchorCounters(stored); ok {
		blocks = append(blocks, cost.CustoSpan)
	}
	return blocks
}

// authoredText is result without those blocks: what its authors wrote.
func authoredText(result string, blocks []blockSpan) string {
	for _, span := range blocks {
		if start, end, ok := span(result); ok {
			result = strings.TrimRight(result[:start], "\n") + "\n\n" + strings.TrimLeft(result[end:], "\n")
		}
	}
	return strings.TrimSpace(result)
}

// carryBlocks is content with stored's blocks in place of its own, appended
// where it has none.
func carryBlocks(content, stored string, blocks []blockSpan) string {
	for _, span := range blocks {
		start, end, ok := span(stored)
		if !ok {
			continue
		}
		block := strings.TrimRight(stored[start:end], "\n") + "\n"
		if start, end, ok = span(content); ok {
			content = replaceBlock(content, start, end, block)
		} else {
			content = strings.TrimRight(content, "\n") + "\n\n" + block
		}
	}
	return content
}
