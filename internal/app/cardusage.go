package app

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/version"
)

// The record of the knowledge a card used (F-0721). It goes to the backend,
// and git forgets nothing, so it is built from a closed list: ids of a known
// shape, counts, and contexts of a known form. No text of a search, a prompt
// or a command, no session id and no person ever enters it.

// CardNote is one note a card's sessions were shown.
type CardNote struct {
	ID       string   `json:"id"`
	Contexts []string `json:"contexts"`
	Times    int      `json:"times"`
	Opened   bool     `json:"opened,omitempty"`
	// NoteRow is the row of its first delivery and, for row 9, the highest
	// score it came with (F-0819).
	NoteRow
}

// HeldCardNote is a note row 8 of the table held and no delivery brought. It is
// never in Shown, which counts what arrived (F-0819).
type HeldCardNote struct {
	ID     string  `json:"id"`
	Score  float64 `json:"score,omitempty"`
	Opened bool    `json:"opened,omitempty"`
}

// CutNote is a note left out by a binding point's limit and opened anyway.
type CutNote struct {
	ID       string `json:"id"`
	Position int    `json:"position"`
}

// CardSearches counts the searches of a card's sessions.
type CardSearches struct {
	Total           int         `json:"total"`
	NoResult        int         `json:"no_result"`
	Unread          int         `json:"unread"`
	ReadsByPosition map[int]int `json:"reads_by_position,omitempty"`
}

// CardUsage is the record of one card, as this machine saw it.
type CardUsage struct {
	V          int        `json:"v"`
	Cerne      string     `json:"cerne"`
	SuggestMax int        `json:"suggest_max"`
	Shown      []CardNote `json:"shown,omitempty"`
	// Cut is null when no binding point of the card logged what it left out: an
	// older cerne, or a harness with none.
	Cut       *int         `json:"cut"`
	CutOpened []CutNote    `json:"cut_opened,omitempty"`
	Searches  CardSearches `json:"searches"`
	Opened    []string     `json:"opened,omitempty"`
	// Critic is the notes the critic's bundle of the card listed (F-0780):
	// they went to who checks, so they are in no count of Shown.
	Critic []string       `json:"critic,omitempty"`
	Held   []HeldCardNote `json:"held,omitempty"`
}

// beforeFirstBind is how far back from a card's first binding the logs are
// read: a binding point logs what it showed just before the hook binds, and
// what a session did before it counts on the card it binds next.
const beforeFirstBind = 24 * time.Hour

// The ids the record copies from a log, a file anyone can edit.
var (
	noteIDRe      = regexp.MustCompile(`^N-\d{4,6}$`)
	knowledgeIDRe = regexp.MustCompile(`^(?:N|D|RB|R|Q|` + domain.FeatureIDPrefix() + `)-\d{4,6}$`)
)

// buildRecord is BuildCardUsage; a var so the test of the recover can make it
// panic.
var buildRecord = BuildCardUsage

// cardRecord is the record complete writes for card id, as JSON; "" for an
// epic or a card with no use here. It runs outside the backend lock, and a
// panic is one more reason not to write it: the card concludes either way.
func cardRecord(repoDir, projDir, id string) (record string, err error) {
	defer func() {
		if p := recover(); p != nil {
			record, err = "", fmt.Errorf("panic: %v", p)
		}
	}()
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil || lint.IsEpic(domain.CanonicalID(id), all) {
		return "", err
	}
	u, err := buildRecord(filepath.Dir(repoDir), repoDir, projDir, id)
	if err != nil || u == nil {
		return "", err
	}
	raw, err := json.Marshal(u)
	return string(raw), err
}

// BuildCardUsage is the record of card id from this machine's logs, the logs
// beside the clone repoDir in cacheDir, of the project at projDir; nil with no
// use of the card here.
func BuildCardUsage(cacheDir, repoDir, projDir, id string) (*CardUsage, error) {
	u, err := buildCardUsage(cacheDir, repoDir, projDir, id, time.Now())
	if u != nil {
		u.Critic = criticNotes(cacheDir, domain.CanonicalID(id))
	}
	return u, err
}

func buildCardUsage(cacheDir, repoDir, projDir, id string, now time.Time) (*CardUsage, error) {
	id = domain.CanonicalID(id)
	b, err := cost.NewBinder(cacheDir, repoDir)
	if err != nil {
		return nil, err
	}
	sessions := b.Sessions(id)
	if len(sessions) == 0 {
		return nil, nil
	}
	since := b.FirstBind(id).Add(-beforeFirstBind)
	notes, err := decodeLines(filepath.Join(cacheDir, deliveryFile), since, func(d noteDelivery) bool { return d.Note != "" })
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(notes, func(a, b noteDelivery) int { return a.TS.Compare(b.TS) })
	reads, err := decodeLines(filepath.Join(cacheDir, readLogFile), since, loggedRead)
	if err != nil {
		return nil, err
	}
	queries, err := decodeLines(filepath.Join(cacheDir, queryLogFile), since, loggedQuery)
	if err != nil {
		return nil, err
	}
	cuts, err := decodeLines(filepath.Join(cacheDir, noteCutFile), since, func(c noteCut) bool { return c.Card != "" })
	if err != nil {
		return nil, err
	}
	// mine is whether an agent's line of session belongs to the card.
	mine := func(named, session string, at time.Time) bool {
		return slices.Contains(sessions, session) && cardOf(b, named, session, "", at) == id
	}

	u := &CardUsage{V: 1, Cerne: version.Version, SuggestMax: project.NoteSuggestMax(projDir)}
	opened := map[string]bool{}
	open := func(read string) {
		if x := domain.CanonicalID(read); x != id && knowledgeIDRe.MatchString(x) {
			opened[x] = true
		}
	}
	for _, d := range notes { // note show leaves only a use line: a read like any other
		if d.Channel == DeliveryUse {
			reads = append(reads, readRecord{TS: d.TS, ID: domain.CanonicalID(d.Note), Actor: "agent", Session: d.Session})
		}
	}
	var cardReads []readRecord
	sessionReads := map[string][]readRecord{}
	for _, r := range reads {
		if r.Actor != "agent" {
			continue
		}
		sessionReads[r.Session] = append(sessionReads[r.Session], r)
		if mine("", r.Session, r.TS) {
			cardReads = append(cardReads, r)
			open(r.ID)
		}
	}

	shown := shownTo(b, notes, id, sessions)
	if err := addShownNotes(u, repoDir, projDir, shown); err != nil {
		return nil, err
	}
	addCutNotes(u, cuts, shown, cardReads, mine)
	addSearches(u, queries, sessionReads, cardReads, mine, now)
	u.Opened = slices.Sorted(maps.Keys(opened))
	if u.Held, err = heldRecords(cacheDir, since, shown, opened, mine); err != nil {
		return nil, err
	}
	if len(u.Held)+len(u.Shown)+u.Searches.Total+len(u.Opened) == 0 && (u.Cut == nil || *u.Cut == 0) {
		return nil, nil
	}
	return u, nil
}

// heldRecords are the notes row 8 held from the card that no delivery brought,
// each once with its highest score; opened says which the card read (F-0819).
func heldRecords(cacheDir string, since time.Time, shown map[string]*ShownNote, opened map[string]bool, mine func(string, string, time.Time) bool) ([]HeldCardNote, error) {
	held, err := decodeLines(filepath.Join(cacheDir, noteHeldFile), since, func(h heldRecord) bool { return h.Line == 8 })
	if err != nil {
		return nil, err
	}
	best := map[string]float64{}
	for _, h := range held {
		if id := domain.CanonicalID(h.Note); noteIDRe.MatchString(id) && shown[id] == nil && mine(h.Card, h.Session, h.TS) {
			best[id] = max(best[id], h.Score)
		}
	}
	var out []HeldCardNote
	for _, id := range slices.Sorted(maps.Keys(best)) {
		out = append(out, HeldCardNote{id, best[id], opened[id]})
	}
	return out, nil
}

// addShownNotes adds the notes of shown, each context in its recorded form.
func addShownNotes(u *CardUsage, repoDir, projDir string, shown map[string]*ShownNote) error {
	if len(shown) == 0 {
		return nil
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return err
	}
	byID := map[string]store.Note{}
	for _, n := range notes {
		byID[domain.CanonicalID(n.ID)] = n
	}
	roots := []string{projDir, project.MainCheckout(projDir)}
	versioned := sync.OnceValue(func() map[string]bool {
		out := map[string]bool{}
		for _, dir := range slices.Compact(slices.Clone(roots)) {
			files, _ := versionedFiles(dir) // a dir with no git adds none
			maps.Copy(out, files)
		}
		return out
	})
	for id, n := range shown {
		if !noteIDRe.MatchString(id) {
			continue
		}
		var contexts []string
		for _, c := range n.Contexts {
			contexts = append(contexts, recordContext(c, byID[id].Components, roots, func(p string) bool {
				return versioned()[p] || noteNames(repoDir, byID[id], p)
			}))
		}
		slices.Sort(contexts)
		u.Shown = append(u.Shown, CardNote{id, slices.Compact(contexts), n.Shown, n.Read, n.NoteRow})
	}
	slices.SortFunc(u.Shown, func(a, b CardNote) int { return strings.Compare(a.ID, b.ID) })
	return nil
}

// noteNames is whether note n declares p in an edit: trigger or cites it.
func noteNames(repoDir string, n store.Note, p string) bool {
	if slices.Contains(n.When, "edit:"+p) {
		return true
	}
	body, _ := os.ReadFile(NoteDocPath(repoDir, n.ID)) // none: it cites nothing
	return slices.Contains(citedPaths(string(body)), p)
}

// addCutNotes counts the notes a binding point of the card cut and never
// showed it, and places in the whole list those the same session opened after
// the cut.
func addCutNotes(u *CardUsage, cuts []noteCut, shown map[string]*ShownNote, cardReads []readRecord, mine func(string, string, time.Time) bool) {
	seen, opened := map[string]bool{}, map[string]bool{}
	for _, c := range slices.Backward(cuts) { // the latest cut before the read places it
		if !mine(c.Card, c.Session, c.TS) {
			continue
		}
		if u.Cut == nil {
			u.Cut = new(int)
		}
		for i, raw := range c.Cut {
			x := domain.CanonicalID(raw)
			if shown[x] != nil || !noteIDRe.MatchString(x) {
				continue
			}
			if !seen[x] {
				seen[x] = true
				*u.Cut++
			}
			if !opened[x] && slices.ContainsFunc(cardReads, func(r readRecord) bool {
				return r.Session == c.Session && !r.TS.Before(c.TS) && domain.CanonicalID(r.ID) == x
			}) {
				opened[x] = true
				u.CutOpened = append(u.CutOpened, CutNote{x, c.Shown + i + 1})
			}
		}
	}
	slices.SortFunc(u.CutOpened, func(a, b CutNote) int { return a.Position - b.Position })
}

// addSearches counts the card's searches as the usage screen does, and each
// result opened by its position, on the latest search that had shown it. Both
// ways look only at the lines within readWindow, so the cost stays linear in
// the logs.
func addSearches(u *CardUsage, queries []QueryRecord, sessionReads map[string][]readRecord, cardReads []readRecord, mine func(string, string, time.Time) bool, now time.Time) {
	readAt := func(r readRecord) time.Time { return r.TS }
	queryAt := func(q QueryRecord) time.Time { return q.TS }
	for _, rs := range sessionReads {
		slices.SortStableFunc(rs, func(a, b readRecord) int { return a.TS.Compare(b.TS) })
	}
	slices.SortStableFunc(queries, func(a, b QueryRecord) int { return a.TS.Compare(b.TS) })
	detailed, own := map[string][]QueryRecord{}, map[string][]QueryRecord{}
	for _, q := range queries {
		if q.Command == "search" && q.Details {
			detailed[q.Session] = append(detailed[q.Session], q)
		}
	}
	for _, q := range queries {
		if q.Command != "search" || q.Actor != "agent" || !mine("", q.Session, q.TS) {
			continue
		}
		own[q.Session] = append(own[q.Session], q)
		u.Searches.Total++
		end := q.TS.Add(readWindow)
		switch {
		case q.Results == 0 && !baseLineRead(q, within(sessionReads[q.Session], readAt, q.TS, end)):
			u.Searches.NoResult++
		case followed(q, within(sessionReads[q.Session], readAt, q.TS, end)) || askedDetails(q, within(detailed[q.Session], queryAt, q.TS, end)):
		case now.Sub(q.TS) >= readWindow:
			u.Searches.Unread++
		}
	}
	type hit struct {
		session string
		search  int
		id      string
	}
	counted := map[hit]bool{}
	for _, r := range cardReads {
		qs := own[r.Session]
		i := sort.Search(len(qs), func(i int) bool { return qs[i].TS.After(r.TS) })
		for i--; i >= 0 && r.TS.Sub(qs[i].TS) <= readWindow; i-- {
			ids := qs[i].Shown
			if ids == nil { // a line from before F-0721
				ids = slices.Concat(qs[i].Current, qs[i].Top)
			}
			pos := slices.Index(ids, r.ID)
			if pos < 0 {
				continue
			}
			if h := (hit{r.Session, i, r.ID}); !counted[h] {
				counted[h] = true
				if u.Searches.ReadsByPosition == nil {
					u.Searches.ReadsByPosition = map[int]int{}
				}
				u.Searches.ReadsByPosition[pos+1]++
			}
			break
		}
	}
}

// within is the part of s, sorted by at, between from and to, both ends in.
func within[T any](s []T, at func(T) time.Time, from, to time.Time) []T {
	lo := sort.Search(len(s), func(i int) bool { return !at(s[i]).Before(from) })
	hi := sort.Search(len(s), func(i int) bool { return at(s[i]).After(to) })
	return s[lo:max(lo, hi)]
}

// recordContext is a delivery context in the only forms the record takes. A
// component is named only when the note declares it, a path only when known
// says it is one of the project's; a text of no known form is "other".
func recordContext(c string, components, roots []string, known func(string) bool) string {
	kind, value, _ := strings.Cut(c, ":")
	switch {
	case c == "link" || c == "prompt" || c == DeliveryEdit || c == DeliveryBash:
		return c
	case kind == DeliveryBash: // the trigger stays in the machine's log (F-0748)
		return kind
	case kind == "path" || kind == DeliveryEdit: // edit: is the record's path: (F-0825)
		if p := relativePath(value, roots); p != "" && known(p) {
			return "path:" + p
		}
		return "path:external"
	case kind == "component" || kind == "prompt":
		if slices.Contains(components, value) {
			return c
		}
		return kind
	}
	return "other"
}

// relativePath is p from the project root, from a worktree of it too; "" for
// one outside it.
func relativePath(p string, roots []string) string {
	if filepath.IsAbs(p) {
		rel := ""
		for _, root := range roots {
			for _, r := range []string{root, evalOr(root)} {
				if x, err := filepath.Rel(r, p); err == nil && filepath.IsLocal(x) && (rel == "" || len(x) < len(rel)) {
					rel = x
				}
			}
		}
		p = rel
	}
	p = path.Clean(filepath.ToSlash(p))
	if rest, ok := strings.CutPrefix(p, ".claude/worktrees/"); ok {
		if _, inside, ok := strings.Cut(rest, "/"); ok {
			p = inside
		}
	}
	if p == "." || !filepath.IsLocal(p) {
		return ""
	}
	return p
}

// evalOr is dir with its symlinks resolved, dir itself when it cannot be.
func evalOr(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return dir
}
