package app

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
)

// draftBaseKey is the frontmatter line 'cerne show --doc' adds (F-0714): the
// version of the document a draft started from. It is never stored.
const draftBaseKey = "cerne_base"

// AddDraftBase returns body with one cerne_base line, right after the cerne_id
// of the block that opens it: the first 12 characters of the ContentHash of
// stored, the file's bytes. A body with no such block comes back as is.
func AddDraftBase(body string, stored []byte) string {
	lines := strings.Split(body, "\n")
	start, end := openingBlock(lines)
	for i := start + 1; i < end; i++ {
		if isKey(lines[i], "cerne_id") {
			line := draftBaseKey + ": " + ContentHash(stored)[:12]
			if strings.HasSuffix(lines[i], "\r") {
				line += "\r"
			}
			lines = slices.Insert(lines, i+1, line)
			return stripDraftBaseExcept(lines, i+1)
		}
	}
	return body
}

// DraftBaseLine is the value of the cerne_base line of the block that opens
// body, false when it has none.
func DraftBaseLine(body string) (string, bool) {
	lines := strings.Split(body, "\n")
	start, end := openingBlock(lines)
	for i := start + 1; i < end; i++ {
		if isKey(lines[i], draftBaseKey) {
			_, v, _ := strings.Cut(lines[i], ":")
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

// StripDraftBase drops the cerne_base lines of the block that opens content.
func StripDraftBase(content string) string {
	return stripDraftBaseExcept(strings.Split(content, "\n"), -1)
}

func stripDraftBaseExcept(lines []string, keep int) string {
	start, end := openingBlock(lines)
	out := lines[:0:0]
	for i, l := range lines {
		if i != keep && i > start && i < end && isKey(l, draftBaseKey) {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func isKey(line, key string) bool {
	k, _, ok := strings.Cut(line, ":")
	return ok && k == key
}

// openingBlock is the line range of the frontmatter block that opens lines,
// after blank lines and a BOM: the two '---' lines. start == end when there is
// none.
func openingBlock(lines []string) (start, end int) {
	for i, l := range lines {
		t := strings.TrimSpace(strings.TrimPrefix(l, "\ufeff"))
		if t == "" {
			continue
		}
		if t != "---" {
			break
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "---" {
				return i, j
			}
		}
		break
	}
	return 0, 0
}

// draftWrite is one write of a document: the file before and after it and, when
// the same commit carries it, its feature.doc_edited event.
type draftWrite struct {
	before, after []byte
	ev            *domain.Event
	subject       string
	at            time.Time
}

// draftWriter is who writes now, as a doc_edited event would record it.
type draftWriter struct{ session, actor string }

// draftMode is what is known of the version a draft started from.
type draftMode int

const (
	draftBased   draftMode = iota // the writes given are the ones after it
	draftUnfound                  // it is not in the history
	draftNoBase                   // the draft names none
)

// draftVerdict is what a write of a draft would do to the writes of others.
type draftVerdict struct {
	refuse bool
	lost   []string    // "- x": missing from the draft; "+ x": removed, back in it
	last   *draftWrite // the last write of someone else, else the last write
	warn   string
}

// draftOwner is whose a write is, seen by who writes now.
type draftOwner int

const (
	ownWrite       draftOwner = iota // this session's, or the same person's at the terminal
	oneSideSession                   // the same actor, a session on one side only
	uncertainWrite                   // the same agent actor, a session on neither side
	otherWrite                       // anyone else's: another session or actor, cerne itself, no author
)

func (w draftWrite) owner(who draftWriter) draftOwner {
	if w.ev == nil || cost.BookkeepingReason(w.ev.Payload["reason"]) {
		return otherWrite
	}
	s := w.ev.Payload["session"]
	switch {
	case s != "" && s == who.session:
		return ownWrite
	case w.ev.Actor != who.actor:
		return otherWrite
	case s == "" && who.session == "" && isAgentActor(who.actor):
		return uncertainWrite
	case s == "" && who.session == "":
		return ownWrite
	case s == "" || who.session == "":
		return oneSideSession
	}
	return otherWrite
}

const (
	warnUncertain = "warning: the draft drops text written by the same agent actor with no recognised session on either side — cerne could not tell whether it was another session"
	warnNoBase    = "warning: the draft does not say which version it starts from, and cerne could not check that the last write was not another session's"
)

// judgeDraft says what writing draft over cur would erase of writes (newest
// first), skipping blank lines and those stub names.
func judgeDraft(writes []draftWrite, cur, draft []byte, who draftWriter, stub func(string) bool, mode draftMode) draftVerdict {
	var v draftVerdict
	if len(writes) > 0 {
		v.last = &writes[0]
		if i := slices.IndexFunc(writes, func(w draftWrite) bool { return w.owner(who) == otherWrite }); i >= 0 {
			v.last = &writes[i]
		}
	}
	curLines, curCount := draftLines(cur, stub)
	draftList, draftCount := draftLines(draft, stub)
	// missing are the lines of the current text the draft lacks.
	missing := map[string]int{}
	for l, n := range curCount {
		missing[l] = n - draftCount[l]
	}
	switch mode {
	case draftUnfound:
		v.lost = pickLines("- ", curLines, missing)
		v.refuse = len(v.lost) > 0
		return v
	case draftNoBase:
		owner := otherWrite
		if len(writes) > 0 {
			owner = writes[0].owner(who)
		}
		switch owner {
		case ownWrite:
		case oneSideSession, uncertainWrite:
			v.warn = warnNoBase
		default:
			v.lost = pickLines("- ", curLines, missing)
			v.refuse = len(v.lost) > 0
		}
		return v
	}
	added, removed := map[string]int{}, map[string]int{}
	var unsure bool
	for _, w := range writes {
		owner := w.owner(who)
		if owner == ownWrite {
			continue
		}
		_, before := draftLines(w.before, stub)
		_, after := draftLines(w.after, stub)
		for l := range mergeKeys(before, after) {
			d := after[l] - before[l]
			drops := d > 0 && missing[l] > 0
			returns := d < 0 && draftCount[l] > curCount[l]
			switch {
			case owner == uncertainWrite:
				unsure = unsure || drops || returns
			case d > 0:
				added[l] += d
			case d < 0:
				removed[l] -= d
			}
		}
	}
	lost, back := map[string]int{}, map[string]int{}
	for l, n := range added {
		lost[l] = min(n, missing[l])
	}
	for l, n := range removed {
		back[l] = min(n, draftCount[l]-curCount[l])
	}
	v.lost = append(pickLines("- ", curLines, lost), pickLines("+ ", draftList, back)...)
	v.refuse = len(v.lost) > 0
	if !v.refuse && unsure {
		v.warn = warnUncertain
	}
	return v
}

func mergeKeys(a, b map[string]int) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}

// draftLines counts the lines of a document, without the blank ones, those stub
// names and the cerne_base line; order is each counted line as it appears.
func draftLines(content []byte, stub func(string) bool) (order []string, count map[string]int) {
	count = map[string]int{}
	for l := range strings.SplitSeq(StripDraftBase(string(content)), "\n") {
		if l = strings.TrimRight(l, " \t\r"); l != "" && !stub(l) {
			order = append(order, l)
			count[l]++
		}
	}
	return order, count
}

// pickLines is the first n[l] occurrences of each line l of order, marked.
func pickLines(mark string, order []string, n map[string]int) []string {
	left := maps.Clone(n)
	var out []string
	for _, l := range order {
		if left[l] > 0 {
			left[l]--
			out = append(out, mark+l)
		}
	}
	return out
}
