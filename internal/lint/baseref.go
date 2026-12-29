package lint

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/mdlink"
)

// Rules on the ids of linked bases a live document cites (F-0766). All
// advisory: the rule changed in another project.
const (
	RuleBaseRefNotInForce = "base-ref-not-in-force"
	RuleBaseRefNotFound   = "base-ref-not-found"
	RuleBaseNotChecked    = "base-not-checked"
)

// BaseRef is what the caller knows of one id of a linked base. internal/lint
// sits below the package that reads the copies.
type BaseRef struct {
	Linked  bool   // the project links a base of that name
	Why     string // why its copy could not be checked; "" when it was
	Skipped bool   // a kind a base does not answer for (its cards, works)
	Found   bool
	InForce bool
	Title   string
	State   string
	// Successor is the full id in force that replaces it, "" when none does.
	Successor, SuccessorTitle string
	CopiedAt                  string
}

// ofOrigin reports an id of the project a promoted note came from (F-0791),
// as written or as read from a base: no base answers for it.
func ofOrigin(c domain.BaseCitation) bool {
	return c.Base == domain.OriginName || strings.HasPrefix(c.ID, domain.OriginName+":")
}

// docBaseRefs warns about the ids of linked bases a live document cites. look
// is asked only for those. A fenced block is a transcript, not a citation.
// Today's markers clear a finding, with the full id. notChecked keeps the bases
// already said unchecked in this pass.
func docBaseRefs(d scannedDoc, text string, look func(base, id string) BaseRef, notChecked map[string]bool) []Finding {
	var findings []Finding
	seen := map[string]bool{}
	unlinked := map[string]*Finding{} // one per document and name
	ids := map[string][]string{}
	var names []string
	acked := func(off int, line string, rx *regexp.Regexp, full string) bool {
		return markedOnLine(line, rx, full) ||
			strings.HasPrefix(d.rel, "content/errata/") && off < errataAckFromRx(text, rx, full)
	}
	inFence, off := false, 0
	for i, line := range strings.Split(text, "\n") {
		start := off
		off += len(line) + 1
		if mdlink.IsFenceDelim(line) {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, c := range domain.BaseCitations(line) {
			full := c.Base + ":" + c.ID
			if seen[full] || ofOrigin(c) {
				continue
			}
			ref := look(c.Base, c.ID)
			f := Finding{Entity: d.entity, File: d.rel, Line: i + 1}
			switch {
			case !ref.Linked:
				if acked(start, line, brokenAckRx, full) {
					continue
				}
				if unlinked[c.Base] == nil {
					unlinked[c.Base], names = &f, append(names, c.Base)
				}
				ids[c.Base] = append(ids[c.Base], full)
				seen[full] = true
				continue
			case ref.Why != "":
				if !notChecked[c.Base] {
					notChecked[c.Base] = true
					findings = append(findings, Finding{Rule: RuleBaseNotChecked, Entity: c.Base,
						Detail: fmt.Sprintf("base %s was not checked: %s; nothing is said about the ids cited from it", c.Base, ref.Why)})
				}
				continue
			case ref.Skipped || ref.Found && ref.InForce:
				continue
			case !ref.Found:
				if acked(start, line, brokenAckRx, full) {
					continue
				}
				f.Rule = RuleBaseRefNotFound
				f.Detail = fmt.Sprintf("cites %s: the id does not exist in base %s (copy from %s)", full, c.Base, ref.CopiedAt)
			default:
				if acked(start, line, ackRx, full) {
					continue
				}
				f.Rule = RuleBaseRefNotInForce
				f.Detail = fmt.Sprintf("cites %s (\"%s\"), which is %s in base %s", full, ref.Title, ref.State, c.Base)
				if ref.Successor != "" {
					f.Detail += fmt.Sprintf(" — use %s (\"%s\")", ref.Successor, ref.SuccessorTitle)
				} else {
					f.Detail += " — nothing in force replaces it"
				}
			}
			seen[full] = true
			findings = append(findings, f)
		}
	}
	for _, name := range names {
		f := unlinked[name]
		f.Rule = RuleBaseRefNotFound
		f.Detail = fmt.Sprintf("cites %s: base %s is not linked to this project ('cerne backend list' shows the linked ones; if %s is no base, put a space after the colon)",
			strings.Join(ids[name], ", "), name, name)
		findings = append(findings, *f)
	}
	return findings
}
