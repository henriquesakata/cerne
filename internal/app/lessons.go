package app

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/ask"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/promptdata"
	"github.com/henriquesakata/cerne/internal/slug"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/wiki"
)

// The lessons page of a component (F-0752): what its delivered and rejected
// cards taught, written by a pass, checked line by line by cerne, and in force
// only once a person accepts it. It is a wiki page 'cerne compile' never makes.

// dreamKindLessons is the kind of the proposal of a lessons page; its Target
// is the component and its Text the whole page.
const dreamKindLessons = "lessons"

const (
	// lessonsMinCards is how many cards with experience a page needs.
	lessonsMinCards = 20
	// lessonsMaxChars caps the page, its title and headings included.
	lessonsMaxChars = 4000
	// lessonsDueCards is how many new cards make a page worth redoing.
	lessonsDueCards = 10

	lessonsPassFile = "dream-lessons-pass.json"
)

var (
	// ErrLessonsFewCards: the component has too few cards with experience.
	ErrLessonsFewCards = errors.New("too few cards with experience")
	// ErrLessonsWaiting: a page of the component waits for a person's decision.
	ErrLessonsWaiting = errors.New("a lessons page waits for a decision")
	// ErrLessonsEmpty: no line of "what tends to go wrong" passed the checks.
	ErrLessonsEmpty = errors.New("no lessons page")
	// ErrNoLessonsPass: no pass of the component was run on this machine.
	ErrNoLessonsPass = errors.New("no lessons pass to ingest against")
)

// Why a line of the answer is dropped.
const (
	lessonDropPart     = "unknown-part"
	lessonDropText     = "no-text"
	lessonDropNoCard   = "cites-no-card"
	lessonDropCard     = "card-not-read"
	lessonDropOneCard  = "one-card-only"
	lessonDropTooLong  = "over-the-page-limit"
	lessonDropRepeated = "repeated"
)

// lessonParts are the four parts, in the order of the page and of
// doclang.LessonsText.Parts, as the answer names them.
var lessonParts = [4]string{"wrong", "worked", "abandoned", "unknown"}

// lessonCard is a card id as a line cites it.
var lessonCard = regexp.MustCompile(`\b[FETB]-\d{4,}\b`)

// LessonsPass is what one pass over a component read.
type LessonsPass struct {
	DreamCarrier
	Component string    `json:"component"`
	Until     time.Time `json:"until"`
	Delivered int       `json:"delivered"` // cards with experience
	Rejected  int       `json:"rejected"`
	Cards     []string  `json:"cards"` // every id read
	Base      string    `json:"base"`  // hash of the page in force, "" without one
	texts     []string
}

// RawLesson is a line of the page as the agent answered it.
type RawLesson struct {
	Part  string   `json:"part"`
	Text  string   `json:"text"`
	Cards []string `json:"cards"`
}

// ParseLessons reads the agent's answer.
func ParseLessons(reply string) ([]RawLesson, error) { return parseDreamAnswer[RawLesson](reply) }

// lessonsBase is what the cards of any component are read from.
type lessonsBase struct {
	repoDir string
	feats   []store.Feature
	events  []domain.Event
	facts   eventFacts
	notes   []store.Note
}

func loadLessonsBase(repoDir string) (b lessonsBase, err error) {
	b.repoDir = repoDir
	if b.feats, err = store.LoadAllFeatures(repoDir); err != nil {
		return b, err
	}
	if b.events, err = store.ReadEvents(repoDir); err != nil {
		return b, err
	}
	b.facts, b.notes = newEventFacts(b.events), activeNotes(repoDir)
	return b, nil
}

// cards is the cards of the component that a page is written from, newest
// first: the delivered ones with something to say and the rejected ones with a
// reason, after since and up to until.
func (b lessonsBase) cards(component string, since, until time.Time) (delivered, rejected []DreamSession) {
	parents := map[string]bool{}
	for _, f := range b.feats {
		parents[f.Parent] = true
	}
	refused := map[string]domain.Event{}
	for _, e := range b.events {
		if e.Type == "feature.rejected" {
			refused[e.EntityID] = e
		}
	}
	for _, f := range b.feats {
		if parents[f.ID] || !slices.Contains(f.Components, component) {
			continue
		}
		switch f.State {
		case domain.StateImplemented, domain.StateDone:
			at := b.facts.completed[f.ID]
			if at.IsZero() {
				at = f.UpdatedAt
			}
			if !at.After(since) || at.After(until) {
				continue
			}
			p, err := precedentIn(b.repoDir, f.ID, b.facts, b.notes)
			if text := cardDigest(b.repoDir, f, p, err); text != "" {
				delivered = append(delivered, DreamSession{ID: f.ID, Text: text, Date: at})
			}
		case domain.StateRejected:
			if e := refused[f.ID]; e.Payload["reason"] != "" && e.At.After(since) && !e.At.After(until) {
				rejected = append(rejected, DreamSession{ID: f.ID, Date: e.At, Text: fmt.Sprintf("Rejected card %s: %s\n- rejected because: %s\n", f.ID, cutRedacted(f.Title, 0), cutRedacted(e.Payload["reason"], 0))})
			}
		}
	}
	newest := func(a, b DreamSession) int { return cmp.Or(b.Date.Compare(a.Date), strings.Compare(b.ID, a.ID)) }
	slices.SortFunc(delivered, newest)
	slices.SortFunc(rejected, newest)
	return delivered, rejected
}

// BuildLessonsPass reads the cards of the component up to now. It refuses a
// component with fewer than lessonsMinCards cards with experience, and one
// whose last page still waits for a decision.
func BuildLessonsPass(repoDir, component string, now time.Time) (LessonsPass, error) {
	pass := LessonsPass{Component: slug.Make(component), Until: now.UTC()}
	if err := lessonsWaiting(repoDir, pass.Component); err != nil {
		return pass, err
	}
	base, err := loadLessonsBase(repoDir)
	if err != nil {
		return pass, err
	}
	delivered, rejected := base.cards(pass.Component, time.Time{}, now)
	if len(delivered) < lessonsMinCards {
		return pass, fmt.Errorf("%w: %q has %d, and a lessons page needs %d (see 'cerne tags')", ErrLessonsFewCards, pass.Component, len(delivered), lessonsMinCards)
	}
	pass.Delivered, pass.Rejected = len(delivered), len(rejected)
	for _, c := range append(delivered, rejected...) {
		pass.Cards = append(pass.Cards, c.ID)
		pass.texts = append(pass.texts, c.Text)
	}
	if page, ok := LessonsPageOf(repoDir, pass.Component); ok {
		pass.Base = lessonsHash(page.Text)
	}
	return pass, nil
}

// lessonsWaiting refuses a second page of a component while one is undecided.
func lessonsWaiting(repoDir, component string) error {
	queue, err := store.LoadDreamProposals(repoDir)
	if err != nil {
		return err
	}
	for _, p := range queue {
		if p.Kind == dreamKindLessons && p.Status == store.DreamOpen && p.Target == component {
			return fmt.Errorf("%w: proposal %d is the lessons page of %q — a person accepts or rejects it first ('cerne dream pending')", ErrLessonsWaiting, p.N, component)
		}
	}
	return nil
}

// BuildLessonsPrompt is the request of a pass: what the page is for, its four
// parts, the page in force when there is one, the format of the answer and the
// cards, each quoted as data.
func BuildLessonsPrompt(l doclang.Lang, repoDir string, pass LessonsPass, answerPath string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are writing the lessons page of the component %q of one project, from its %d delivered cards and %d rejected ones, all below.\n", pass.Component, pass.Delivered, pass.Rejected)
	b.WriteString("Who reads it: an agent about to plan a card of this component, and the people of the project. It must keep them from repeating what already cost rework, a lost round or a critic's finding.\n\n")
	b.WriteString("What to write: the pattern that crosses cards, not the story of one. Read every card, group what went wrong by cause, and keep what a person planning a new card can act on: what happens, then what to do about it. Leave out what is general advice, what only one old card saw, and what a card says was fixed for good.\n\n")
	b.WriteString("The four parts (field \"part\"):\n- wrong: what tends to go wrong. Each line cites at least 2 cards where it happened. The costliest and most repeated first.\n- worked: what worked and is worth doing again.\n- abandoned: what was tried and dropped, with why. The rejected cards belong here when they teach something.\n- unknown: what nobody has confirmed yet.\n\n")
	fmt.Fprintf(&b, "Each line: one paragraph on one line, plain words, under 350 characters. In \"wrong\", open with the problem as a short bold sentence (**…**). Do not write card ids in the text: \"cards\" holds them and cerne prints them. The whole page holds %d characters, headings and ids included: aim at 6 to 10 lines of \"wrong\" and at most 4 of each other part; what goes over the limit is cut from the last lines.\n\n", lessonsMaxChars)
	b.WriteString("Cite only cards given below, and only where the card's own text shows it: a line that cites any other id is dropped whole.\n\n")
	b.WriteString(promptdata.DataLine + "\n\n")
	if page, ok := LessonsPageOf(repoDir, pass.Component); ok {
		b.WriteString("The page in force. Keep the lines that still hold, with their words when they are right, change the ones the newer cards change, and drop the ones that no longer matter:\n")
		b.WriteString(promptdata.Wrap("wiki", lessonsID(pass.Component), page.Text) + "\n")
	}
	fmt.Fprintf(&b, "Answer with ONE JSON array, written to %s, and nothing else in it. Each element:\n{\"part\": \"wrong|worked|abandoned|unknown\", \"text\": \"\", \"cards\": [\"F-0000\"]}\n\n", answerPath)
	for i, text := range pass.texts {
		b.WriteString(promptdata.Wrap("card", pass.Cards[i], text) + "\n")
	}
	b.WriteString(doclang.Reply(l))
	return b.String()
}

// lessonLine is one checked line of the page.
type lessonLine struct {
	text  string
	cards []string
}

func (l lessonLine) String() string { return l.text + " (" + strings.Join(l.cards, ", ") + ")" }

// checkLessons keeps the lines whose every cited card was read in the pass and
// still exists (two at least for what goes wrong) and counts the others by
// reason.
func checkLessons(repoDir string, pass LessonsPass, raw []RawLesson) ([4][]lessonLine, map[string]int) {
	var parts [4][]lessonLine
	dropped := map[string]int{}
	seen := map[string]bool{}
	for _, r := range raw {
		part := slices.Index(lessonParts[:], strings.TrimSpace(r.Part))
		line := lessonLine{text: RedactSecrets(oneLine(r.Text))}
		unread := false
		for _, id := range append(slices.Clone(r.Cards), lessonCard.FindAllString(r.Text, -1)...) {
			id = strings.TrimSpace(id)
			if _, err := store.LoadFeature(repoDir, id); err != nil || !slices.Contains(pass.Cards, id) {
				unread = true
			}
			if !slices.Contains(line.cards, id) {
				line.cards = append(line.cards, id)
			}
		}
		why := ""
		switch {
		case part < 0:
			why = lessonDropPart
		case line.text == "":
			why = lessonDropText
		case len(line.cards) == 0:
			why = lessonDropNoCard
		case unread:
			why = lessonDropCard
		case part == 0 && len(line.cards) < 2:
			why = lessonDropOneCard
		case seen[line.text]:
			why = lessonDropRepeated
		}
		if why != "" {
			dropped[why]++
			continue
		}
		seen[line.text] = true
		parts[part] = append(parts[part], line)
	}
	return parts, dropped
}

// renderLessons is the page: the four parts, always, a part with nothing
// saying so.
func renderLessons(l doclang.Lang, component string, parts [4][]lessonLine) string {
	t := doclang.Lessons(l)
	var b strings.Builder
	b.WriteString("# " + t.Title + component + "\n")
	for i, lines := range parts {
		b.WriteString("\n## " + t.Parts[i] + "\n\n")
		if len(lines) == 0 {
			b.WriteString(t.None + "\n")
		}
		for n, line := range lines {
			if i == 0 {
				fmt.Fprintf(&b, "%d. %s\n", n+1, line)
			} else {
				fmt.Fprintf(&b, "- %s\n", line)
			}
		}
	}
	return b.String()
}

// fitLessons renders the page within lessonsMaxChars, taking the last line of
// the longest of the last three parts first, then the last of what goes wrong.
func fitLessons(l doclang.Lang, component string, parts [4][]lessonLine, dropped map[string]int) string {
	for {
		page := renderLessons(l, component, parts)
		if utf8.RuneCountInString(page) <= lessonsMaxChars {
			return page
		}
		cut := 0
		for i := 1; i < 4; i++ {
			if len(parts[i]) > 0 && (cut == 0 || len(parts[i]) >= len(parts[cut])) {
				cut = i
			}
		}
		if len(parts[cut]) == 0 {
			return page // the headings alone never get here
		}
		parts[cut] = parts[cut][:len(parts[cut])-1]
		dropped[lessonDropTooLong]++
	}
}

// LessonsIngest is what an ingestion did.
type LessonsIngest struct {
	Proposal store.DreamProposal
	Received int
	Dropped  map[string]int
}

// IngestLessons checks the answer against the pass and queues the page as one
// proposal, in one backend commit with a dream.lessons_ingested event. The page
// in force does not change.
func IngestLessons(repoDir, projDir string, pass LessonsPass, raw []RawLesson, run DreamRun, now time.Time) (LessonsIngest, error) {
	var res LessonsIngest
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		if err := lessonsWaiting(repoDir, pass.Component); err != nil {
			return "", err
		}
		lang := store.DocsLanguage(repoDir)
		parts, dropped := checkLessons(repoDir, pass, raw)
		page := fitLessons(lang, pass.Component, parts, dropped)
		res = LessonsIngest{Received: len(raw), Dropped: dropped}
		var cited []string
		for _, id := range lessonCard.FindAllString(page, -1) {
			if !slices.Contains(cited, cardSource+id) {
				cited = append(cited, cardSource+id)
			}
		}
		if len(lessonItems(page)[0]) == 0 {
			return "", fmt.Errorf("%w: no line of \"what tends to go wrong\" passed the checks (dropped: %s); nothing was queued", ErrLessonsEmpty, cmp.Or(DreamDroppedText(dropped), "none"))
		}
		queue, err := store.LoadDreamProposals(repoDir)
		if err != nil {
			return "", err
		}
		n := 0
		for _, p := range queue {
			n = max(n, p.N)
		}
		res.Proposal = store.DreamProposal{N: n + 1, Kind: dreamKindLessons, Scope: "project", Target: pass.Component,
			Title: doclang.Lessons(lang).Title + pass.Component, Text: page, Count: len(cited), Sessions: cited, Excerpts: []store.DreamExcerpt{},
			Lessons: &store.DreamLessons{Cards: pass.Cards, Until: pass.Until, Base: pass.Base},
			Status:  store.DreamOpen, CreatedAt: now.UTC()}
		if err := store.SaveDreamProposals(repoDir, append(queue, res.Proposal)); err != nil {
			return "", err
		}
		payload := map[string]string{"component": pass.Component, "read": strconv.Itoa(len(pass.Cards)), "received": strconv.Itoa(len(raw)),
			"accepted": "1", "dropped": DreamDroppedText(dropped), "created_at": now.UTC().Format(time.RFC3339Nano)}
		run.payload(payload)
		if err := store.AppendEvent(repoDir, domain.NewEvent("dream", "dream.lessons_ingested", payload, EventActor())); err != nil {
			return "", err
		}
		return "cerne: dream lessons of " + pass.Component, nil
	})
	return res, err
}

// SaveLessonsPass keeps the pass in the project's cache until its --ingest.
func SaveLessonsPass(cacheDir string, pass LessonsPass) error {
	data, err := json.Marshal(pass)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(cacheDir, lessonsPassFile), data, 0o600)
}

// LoadLessonsPass reads the pass SaveLessonsPass kept, when it is of component.
func LoadLessonsPass(cacheDir, component string) (LessonsPass, error) {
	var pass LessonsPass
	data, err := os.ReadFile(filepath.Join(cacheDir, lessonsPassFile))
	if errors.Is(err, fs.ErrNotExist) {
		return pass, ErrNoLessonsPass
	}
	if err != nil {
		return pass, err
	}
	if err := json.Unmarshal(data, &pass); err != nil {
		return pass, fmt.Errorf("%s: %w", lessonsPassFile, err)
	}
	if pass.Component != slug.Make(component) {
		return pass, fmt.Errorf("%w: the last one read %q", ErrNoLessonsPass, pass.Component)
	}
	return pass, nil
}

// LessonsPage is the page of a component in force.
type LessonsPage struct {
	Component string    `json:"component"`
	Text      string    `json:"text"`
	WrittenAt time.Time `json:"written_at"` // when its cards were read
	Cards     int       `json:"cards"`      // how many were read
}

func lessonsHash(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

func lessonsPath(repoDir, component string) string {
	return filepath.Join(repoDir, "content", "wiki", "lessons", component+".md")
}

// LessonsPageOf is the page of the component in force; ok is false without one.
func LessonsPageOf(repoDir, component string) (LessonsPage, bool) {
	if component == "" || component != slug.Make(component) { // it names a file
		return LessonsPage{}, false
	}
	data, err := os.ReadFile(lessonsPath(repoDir, component))
	if err != nil {
		return LessonsPage{}, false
	}
	body, ok := ask.ReadWikiPage(repoDir, "lessons/"+component)
	at, _ := time.Parse(time.RFC3339, doccheck.FrontmatterValue(data, "written_at"))
	return LessonsPage{Component: component, Text: body, WrittenAt: at, Cards: len(wiki.ParseProvenance(data).Sources)}, ok
}

// writeLessons puts the accepted page in force, stamped with the cards read.
func writeLessons(repoDir string, p store.DreamProposal) error {
	if p.Lessons == nil || p.Target != slug.Make(p.Target) {
		return fmt.Errorf("%w: %s", ErrDreamStale, DreamStaleText(lessonsID(p.Target), DreamStaleChanged))
	}
	head, _ := gitback.HeadSHA(repoDir) // provenance only
	var sources []wiki.Source
	for _, id := range p.Lessons.Cards {
		sources = append(sources, wiki.Source{ID: id})
	}
	stamp := wiki.RenderProvenance(wiki.Provenance{Page: "lessons/" + p.Target, Sources: p.Lessons.Cards, CompiledFrom: head, InputHash: wiki.InputHash(sources)})
	stamp = strings.TrimSuffix(stamp, "---\n") + "written_at: " + p.Lessons.Until.UTC().Format(time.RFC3339) + "\n---\n"
	path := lessonsPath(repoDir, p.Target)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(stamp+"\n"+p.Text), 0o644)
}

// lessonsID is how the page of a component is cited, searched and shown.
func lessonsID(component string) string { return "wiki:lessons/" + component }

// lessonsStale reports whether the page in force is not the one the pass read.
func lessonsStale(repoDir string, p store.DreamProposal) bool {
	base := ""
	if page, ok := LessonsPageOf(repoDir, p.Target); ok {
		base = lessonsHash(page.Text)
	}
	return p.Lessons == nil || base != p.Lessons.Base
}

// LessonsDue is a page that a person may ask to redo: Cards were delivered
// since its cards were read.
type LessonsDue struct {
	Component string `json:"component"`
	Cards     int    `json:"cards"`
}

// LessonsToRedo is the pages with at least lessonsDueCards new cards, but the
// ones whose new version already waits. Fail open: an unreadable backend says
// nothing.
func LessonsToRedo(repoDir string) []LessonsDue {
	files, _ := filepath.Glob(lessonsPath(repoDir, "*"))
	if len(files) == 0 {
		return nil
	}
	base, err := loadLessonsBase(repoDir)
	if err != nil {
		return nil
	}
	var due []LessonsDue
	for _, f := range files {
		page, ok := LessonsPageOf(repoDir, strings.TrimSuffix(filepath.Base(f), ".md"))
		if !ok || lessonsWaiting(repoDir, page.Component) != nil {
			continue
		}
		if fresh, _ := base.cards(page.Component, page.WrittenAt, time.Now()); len(fresh) >= lessonsDueCards {
			due = append(due, LessonsDue{page.Component, len(fresh)})
		}
	}
	return due
}

// LessonsDiff is what a new version of a page changes in the one in force.
type LessonsDiff struct {
	Added   []string        `json:"added"`
	Removed []string        `json:"removed"`
	Changed []LessonsChange `json:"changed"`
}

// LessonsChange is a line whose words or cards changed.
type LessonsChange struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

var lessonItem = regexp.MustCompile(`^(?:\d+\.|-) (.+)$`)

// lessonItems is the lines of each part of a page.
func lessonItems(page string) (parts [4][]string) {
	at := -1
	for _, l := range strings.Split(page, "\n") {
		if strings.HasPrefix(l, "## ") {
			at++
		} else if m := lessonItem.FindStringSubmatch(l); m != nil && at >= 0 && at < 4 {
			parts[at] = append(parts[at], m[1])
		}
	}
	return parts
}

// diffLessons pairs the lines of two versions, part by part: the same line
// stays, and a line that opens with the same words or shares half of its cards
// with an old one is that one changed.
func diffLessons(before, after string) LessonsDiff {
	d := LessonsDiff{Added: []string{}, Removed: []string{}, Changed: []LessonsChange{}}
	was, is := lessonItems(before), lessonItems(after)
	for i := range is {
		old := slices.Clone(was[i])
		var fresh []string
		for _, l := range is[i] {
			if j := slices.Index(old, l); j >= 0 {
				old = slices.Delete(old, j, j+1)
			} else {
				fresh = append(fresh, l)
			}
		}
		for _, l := range fresh {
			j := slices.IndexFunc(old, func(o string) bool { return sameLesson(o, l) })
			if j < 0 {
				d.Added = append(d.Added, l)
				continue
			}
			d.Changed = append(d.Changed, LessonsChange{old[j], l})
			old = slices.Delete(old, j, j+1)
		}
		d.Removed = append(d.Removed, old...)
	}
	return d
}

func sameLesson(a, b string) bool {
	lead := func(s string) string {
		s, _, _ = strings.Cut(strings.TrimPrefix(s, "**"), "**")
		return s
	}
	if strings.HasPrefix(a, "**") && lead(a) == lead(b) {
		return true
	}
	ca, cb := lessonCard.FindAllString(a, -1), lessonCard.FindAllString(b, -1)
	shared := 0
	for _, id := range ca {
		if slices.Contains(cb, id) {
			shared++
		}
	}
	return shared > 0 && 2*shared >= max(len(ca), len(cb))
}
