package lint

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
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
	docsUsed  bool        // a pass went through the per-document tables
	scanned   bool        // the run went through the test files
}

type reuseTables struct {
	Stamp     string
	Criteria  map[string][]int       // spec → numbered criteria
	Cited     map[string][]int       // result or errata → criteria cited
	Decisions map[string][]string    // document → decision ids it mentions
	Orders    map[string][]matchSpan // note or reference → instruction-like spans
	Refs      map[string][]Finding   // document and needles → ref-to-superseded
	Texts     []keptText             // whole textual results, newest first
	Files     map[string]fileMarks   // test file → its marks
}

// fileMarks is the marks of a test file: ids, numbers and lines. A test file
// is known by path, size and modification time, so that it need not be read.
type fileMarks struct {
	Rel         string
	Size, MTime int64
	Marks       []TestMark
}

// keptText is the textual result of one state of one backend.
type keptText struct {
	State  string
	Result textResult
	still  func() bool // nil: taken from the file as it was
}

// maxTexts bounds Texts.
// ponytail: newest 8 keys (a lint pass uses three); key them per command if
// alternating commands ever evict each other.
const maxTexts = 8

// lookedUp is one answer of a linked base a textual result depends on.
type lookedUp struct {
	Base, ID string
	Ref      string // digest of the answer: a title is not stored
}

func refDigest(r BaseRef) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%#v", r))
	return hex.EncodeToString(sum[:])
}

func emptyTables(stamp string) reuseTables {
	return reuseTables{Stamp: stamp, Criteria: map[string][]int{}, Cited: map[string][]int{},
		Decisions: map[string][]string{}, Orders: map[string][]matchSpan{}, Refs: map[string][]Finding{},
		Files: map[string]fileMarks{}}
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
	out := r.kept
	out.Texts = slices.DeleteFunc(slices.Clone(out.Texts), func(k keptText) bool { return k.still != nil && !k.still() })
	if !r.docsUsed { // every pass had its whole result: nothing was dropped
		out.Criteria, out.Cited, out.Decisions, out.Orders, out.Refs = r.old.Criteria, r.old.Cited, r.old.Decisions, r.old.Orders, r.old.Refs
	}
	if !r.scanned {
		out.Files = r.old.Files
	}
	for _, t := range r.old.Texts {
		if len(out.Texts) < maxTexts && !slices.ContainsFunc(out.Texts, func(k keptText) bool { return k.State == t.State }) {
			out.Texts = append(out.Texts, t)
		}
	}
	return json.Marshal(out)
}

// Pass is one lint pass over a Reuse; a nil Pass computes everything.
type Pass struct {
	r       *Reuse
	docs    map[string]bool // rel → checked again
	needles string          // digest of this pass's needles
	state   string          // identity of the files linted, "" when unknown
	reused  int             // documents of a whole stored result
	still   func() bool     // the files are still the ones state names

	tree func() (string, error)       // builds the files to lint, nil when they are there
	has  func(rel string) bool        // whether tree would hold rel
	read func(string) ([]byte, error) // what tree would hold at rel
}

// State names the files this pass lints, for a caller that can tell cheaply: an
// equal state is equal files, so their whole textual result is reused. state is
// asked again before what was computed is kept, which it is not if the files
// moved meanwhile. "" is a state nobody can name.
func (p *Pass) State(state func() string) {
	if p == nil {
		return
	}
	named := state()
	p.state, p.still = named, sync.OnceValue(func() bool { return state() == named })
}

// HasState reports whether State was called.
func (p *Pass) HasState() bool { return p != nil && p.still != nil }

// Tree says the files to lint are not on disk yet: build makes them, and is
// called only when nothing stored answers; has tells whether they would hold
// rel, a path relative to their root, and read what they would hold there.
func (p *Pass) Tree(build func() (string, error), has func(rel string) bool, read func(rel string) ([]byte, error)) {
	if p != nil {
		p.tree, p.has, p.read = build, has, read
	}
}

// textKey is the state plus what else decides the textual result.
func textKey(p *Pass, looks bool, ignore []string) string {
	if p == nil || p.state == "" {
		return ""
	}
	return fmt.Sprintf("%s %t %q", p.state, looks, ignore)
}

func (p *Pass) stored(key string) (textResult, bool) {
	p.r.mu.Lock()
	defer p.r.mu.Unlock()
	for _, t := range p.r.old.Texts {
		if t.State == key {
			return t.Result, true
		}
	}
	return textResult{}, false
}

// files is where the files of the pass are, building them when they are not.
func (p *Pass) files(repoDir string) (string, error) {
	if p == nil || p.tree == nil {
		return repoDir, nil
	}
	return p.tree()
}

// holds reports whether every filesystem and linked-base answer t was computed
// from is still the same.
func (p *Pass) holds(t textResult, repoDir string, look func(base, id string) BaseRef) bool {
	has, read := p.has, p.read
	if p.tree == nil {
		has, read = existsIn(repoDir), readIn(repoDir)
	}
	if linkAnswers(t.Probed, read, has) != t.Answers {
		return false
	}
	return !slices.ContainsFunc(t.Looks, func(l lookedUp) bool { return refDigest(look(l.Base, l.ID)) != l.Ref })
}

// text is compute over the files of the pass, unless their whole result is
// stored and holds.
func (p *Pass) text(repoDir string, look func(base, id string) BaseRef, ignore []string, compute func(string, func(base, id string) BaseRef) (textResult, error)) (textResult, error) {
	key := textKey(p, look != nil, ignore)
	if key != "" {
		if t, ok := p.stored(key); ok && p.holds(t, repoDir, look) {
			p.reused = t.Docs
			p.keepText(key, t, nil)
			return t, nil
		}
	}
	dir, err := p.files(repoDir)
	if err != nil {
		return textResult{}, err
	}
	if key == "" {
		return compute(dir, look)
	}
	var looks []lookedUp
	recording := look
	if look != nil {
		recording = func(base, id string) BaseRef {
			ref := look(base, id)
			looks = append(looks, lookedUp{base, id, refDigest(ref)})
			return ref
		}
	}
	t, err := compute(dir, recording)
	if err == nil {
		t.Looks, t.Docs = looks, len(p.docs)
		p.keepText(key, t, p.still)
	}
	return t, err
}

// Findings is compute, unless its result for these files and extra, the inputs
// outside them, is kept: for a rule run beside the pass. Like the textual
// result, compute must not depend on the day.
func (p *Pass) Findings(name, extra string, compute func() ([]Finding, error)) ([]Finding, error) {
	if p == nil || p.state == "" {
		return compute()
	}
	key := fmt.Sprintf("%s %s %s", p.state, name, extra)
	t, ok := p.stored(key)
	var still func() bool
	if !ok {
		still = p.still
		var err error
		if t.Findings, err = compute(); err != nil {
			return nil, err
		}
	}
	p.keepText(key, t, still)
	return slices.Clone(t.Findings), nil // the caller sorts and marks what it gets
}

func (p *Pass) keepText(key string, t textResult, still func() bool) {
	p.r.mu.Lock()
	defer p.r.mu.Unlock()
	p.r.kept.Texts = append(p.r.kept.Texts, keptText{key, t, still})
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
	return checked, reused + p.reused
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
	p.r.docsUsed = true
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

// KeepTestMarks carries every stored mark over, for a scan that goes through
// only part of the test files: what it does not visit has not left.
func (r *Reuse) KeepTestMarks() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.Copy(r.kept.Files, r.old.Files)
}

// fileMarks is the marks of the test file at path, read only when what r kept
// is of another size, time or name; false when it cannot be read.
func (r *Reuse) fileMarks(path, rel string, info fs.FileInfo) ([]TestMark, bool) {
	if info.Mode()&fs.ModeSymlink != 0 { // the read follows it: so must the key
		var err error
		if info, err = os.Stat(path); err != nil {
			return nil, false
		}
	}
	var f fileMarks
	stored := false
	if r != nil {
		r.mu.Lock()
		f, stored = r.old.Files[path]
		r.mu.Unlock()
	}
	if !stored || f.Rel != rel || f.Size != info.Size() || f.MTime != info.ModTime().UnixNano() {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, false
		}
		f = fileMarks{rel, info.Size(), info.ModTime().UnixNano(), ParseTestMarks(rel, string(b))}
	}
	if r != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.scanned, r.kept.Files[path] = true, f
	}
	return f.Marks, true
}
