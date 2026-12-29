package lint

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/henriquesakata/cerne/internal/domain"
)

// Reuse is what a lint keeps between calls (F-0777): what the costly rules read
// from each document, keyed by the hash of what they read. Every value is a
// pure function of that content, so an edited document is simply a new key, and
// the date, the entity states and the event log are judged again on each call.
// It holds ids, numbers, offsets and findings, never document text. The passes
// of one command share it. A nil Reuse keeps nothing.
type Reuse struct {
	mu        sync.Mutex
	old, kept reuseTables // as loaded; what this run used
}

type reuseTables struct {
	Stamp     string
	Criteria  map[string][]int       // spec → numbered criteria
	Cited     map[string][]int       // result or errata → criteria cited
	Decisions map[string][]string    // document → decision ids it mentions
	Orders    map[string][]matchSpan // note or reference → instruction-like spans
	Refs      map[string][]Finding   // document and needles → ref-to-superseded
}

func emptyTables(stamp string) reuseTables {
	return reuseTables{Stamp: stamp, Criteria: map[string][]int{}, Cited: map[string][]int{},
		Decisions: map[string][]string{}, Orders: map[string][]matchSpan{}, Refs: map[string][]Finding{}}
}

// LoadReuse reads what Encode wrote under the same stamp: the version of the
// rules and the backend. Another stamp or unreadable bytes are an empty Reuse.
func LoadReuse(data []byte, stamp string) *Reuse {
	r := &Reuse{kept: emptyTables(stamp)}
	if json.Unmarshal(data, &r.old) != nil || r.old.Stamp != stamp {
		r.old = reuseTables{}
	}
	return r
}

// Encode returns what this run used, so what left the backend leaves the file.
func (r *Reuse) Encode() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return json.Marshal(r.kept)
}

// Pass is one lint pass over a Reuse; a nil Pass computes everything.
type Pass struct {
	r       *Reuse
	docs    map[string]bool // rel → checked again
	needles string          // digest of this pass's needles
}

// Pass starts one pass.
func (r *Reuse) Pass() *Pass {
	if r == nil {
		return nil
	}
	return &Pass{r: r, docs: map[string]bool{}}
}

// Counts is how many documents the pass checked again and how many it took
// whole from what was stored.
func (p *Pass) Counts() (checked, reused int) {
	if p == nil {
		return 0, 0
	}
	for _, again := range p.docs {
		if again {
			checked++
		} else {
			reused++
		}
	}
	return checked, reused
}

// recall is compute, unless a value for this content is already stored.
func recall[V any](p *Pass, table func(*reuseTables) map[string]V, rel, content string, compute func() V) V {
	if p == nil {
		return compute()
	}
	sum := sha256.Sum256([]byte(content))
	key := hex.EncodeToString(sum[:])
	p.r.mu.Lock()
	v, stored := table(&p.r.old)[key]
	p.r.mu.Unlock()
	if !stored {
		v = compute()
	}
	p.docs[rel] = p.docs[rel] || !stored
	p.r.mu.Lock()
	table(&p.r.kept)[key] = v
	p.r.mu.Unlock()
	return v
}

// criteria is specCriteria of the spec at rel.
func (p *Pass) criteria(rel string, spec []byte) []int {
	return recall(p, func(t *reuseTables) map[string][]int { return t.Criteria }, rel, string(spec),
		func() []int { return specCriteria(spec) })
}

// cited is the criterion numbers the result or errata at rel cites outside its
// HTML comments, sorted.
func (p *Pass) cited(rel string, doc []byte) []int {
	if len(doc) == 0 {
		return nil
	}
	return recall(p, func(t *reuseTables) map[string][]int { return t.Cited }, rel, string(doc), func() []int {
		var out []int
		for n := range resultMentions(StripHTMLComments(doc)) {
			out = append(out, n)
		}
		slices.Sort(out)
		return out
	})
}

// decisionIDs is the decision ids the document at rel mentions, in order of
// first mention.
func (p *Pass) decisionIDs(rel, doc string) []string {
	return recall(p, func(t *reuseTables) map[string][]string { return t.Decisions }, rel, doc, func() []string {
		text := domain.WithoutBaseIDs(doc)
		var ids []string
		for _, loc := range decisionMentionRx.FindAllStringIndex(text, -1) {
			if id := strings.ToUpper(text[loc[0]:loc[1]]); !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		return ids
	})
}

// matches is InstructionMatches of text, the body and errata of the entity at rel.
func (p *Pass) matches(rel, text string) []Match {
	spans := recall(p, func(t *reuseTables) map[string][]matchSpan { return t.Orders }, rel, text,
		func() []matchSpan { return instructionSpans(text) })
	return spanMatches(text, spans)
}

// refs is refFindings of d, checked again when its text or any needle changes.
func (p *Pass) refs(d scannedDoc, text string, needles []needle) []Finding {
	if p == nil {
		return refFindings(d, text, needles)
	}
	if p.needles == "" {
		p.needles = needleDigest(needles)
	}
	return recall(p, func(t *reuseTables) map[string][]Finding { return t.Refs }, d.rel,
		p.needles+"\x00"+d.rel+"\x00"+d.entity+"\x00"+text,
		func() []Finding { return refFindings(d, text, needles) })
}

// needleDigest covers every field of a needle that decides a finding.
func needleDigest(needles []needle) string {
	h := sha256.New()
	for _, n := range needles {
		fmt.Fprintf(h, "%q %q %q %q %q %t %q", n.id, n.title, n.state, n.use, n.useTitle, n.perLine, n.rxTitle.lit)
		for _, in := range n.imported {
			fmt.Fprintf(h, " %q", in.text)
		}
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}
