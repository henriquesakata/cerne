package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// DreamNotesPass is what a pass over the notes read (F-0724): the mark of each
// active note's text, which its answer is checked against, and in how many
// parts the request went out.
type DreamNotesPass struct {
	DreamCarrier
	At     time.Time         `json:"at"`
	Parts  int               `json:"parts"`
	Hashes map[string]string `json:"hashes"`
	// Where each note shows up, for a "trigger" proposal (F-0732).
	When       map[string][]string `json:"when,omitempty"`
	Components map[string][]string `json:"components,omitempty"`
	// The instruction files the request showed (F-0735): the only ones a side of
	// a "conflict" proposal may be.
	Instructions []string `json:"instructions,omitempty"`
	// The notes of each part (F-0801), so that a collection says which were read.
	PartNotes [][]string `json:"part_notes,omitempty"`
	// Due: the short pass, over the notes in the wrong place alone (F-0801).
	Due bool `json:"due,omitempty"`
	// Collected: every part was, so the pass has no more cost to come.
	Collected bool `json:"collected,omitempty"`
}

// read is the notes of the answered parts, in order. A pass an older cerne
// wrote does not say which were in each: all of them, once every part has an
// answer, else none.
func (p DreamNotesPass) read(answered []int) []string {
	if p.PartNotes == nil {
		if len(answered) < p.Parts {
			return nil
		}
		return slices.Sorted(maps.Keys(p.Hashes))
	}
	var out []string
	for _, i := range answered {
		if i >= 1 && i <= len(p.PartNotes) {
			out = append(out, p.PartNotes[i-1]...)
		}
	}
	slices.Sort(out)
	return out
}

// dreamNotesPartChars is the most characters of notes one part of the request
// holds; a single note over it goes alone, whole.
const dreamNotesPartChars = 100_000

// dreamNotesFilesMax is how many of the files that cite a note the request
// names; it says how many there are.
const dreamNotesFilesMax = 30

// dreamNotesPassFile is where a pass is kept: the short one has its own, so
// neither takes the place of the other (F-0801).
func dreamNotesPassFile(due bool) string {
	if due {
		return "due-pass.json"
	}
	return "notes-pass.json"
}

// SaveDreamNotesPass keeps the pass in dir, beside the request it wrote and the
// answers to it: each worktree of the project has its own.
func SaveDreamNotesPass(dir string, pass DreamNotesPass) error {
	data, err := json.Marshal(pass)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, dreamNotesPassFile(pass.Due)), data, 0o600)
}

// LoadDreamNotesPass reads the pass SaveDreamNotesPass kept, the short one when
// due; ErrNoDreamPass when there is none.
func LoadDreamNotesPass(dir string, due bool) (DreamNotesPass, error) {
	var pass DreamNotesPass
	file := dreamNotesPassFile(due)
	data, err := os.ReadFile(filepath.Join(dir, file))
	if errors.Is(err, fs.ErrNotExist) {
		return pass, ErrNoDreamPass
	}
	if err != nil {
		return pass, err
	}
	if err := json.Unmarshal(data, &pass); err != nil {
		return pass, fmt.Errorf("%s: %w", file, err)
	}
	return pass, nil
}

// dreamNoteText is a note as an agent reads it: the body without its
// frontmatter and the errata.
func dreamNoteText(repoDir, id string) (string, error) {
	body, err := store.LoadNoteContent(repoDir, id)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	errata, err := store.LoadErrata(repoDir, id)
	if err != nil {
		return "", err
	}
	text := withoutFrontmatter(body)
	if errata = withoutFrontmatter(errata); errata != "" {
		text += "\n\n" + errata
	}
	return text, nil
}

func withoutFrontmatter(doc string) string {
	lines := strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n")
	if _, rest, opens, closed := doccheck.LeadingBlock(lines); opens && closed {
		lines = rest
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// noteCitationsTimeout bounds the one git grep behind noteCitations.
const noteCitationsTimeout = 10 * time.Second

var noteIDInText = regexp.MustCompile(`(?i)N-[0-9]+`)

// noteCitations is, per note id, the versioned files of the project that cite
// it. An error means the citations were not read, never that there are none.
func noteCitations(projDir string, ids []string) (map[string][]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), noteCitationsTimeout)
	defer cancel()
	cites, err := noteCiteLines(ctx, projDir, ids)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, c := range cites {
		file := c.Where[:strings.LastIndexByte(c.Where, ':')]
		for _, id := range c.IDs {
			if !slices.Contains(out[id], file) {
				out[id] = append(out[id], file)
			}
		}
	}
	return out, nil
}

// NoteCiteExcluded is what noteCiteLines does not read in projDir, as git
// pathspecs: .docs/ is the notes themselves, and the skills cerne installs and
// rewrites hold example ids.
func NoteCiteExcluded(projDir string) []string {
	out := []string{":(exclude).docs"}
	for _, dir := range skills.ManagedDirs(projDir) {
		out = append(out, ":(exclude)"+dir)
	}
	return out
}

// NoteCitePattern is the extended regular expression of a citation of ids, for
// a case-insensitive grep: an id glued to a letter or a digit, also through an
// underscore ("N-0001_v2"), or after a dash, is another word; the underscores of
// an emphasis ("_N-0001_") are not. citedIDs reads by the same rule.
func NoteCitePattern(ids []string) string {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = regexp.QuoteMeta(id)
	}
	return "(^|[^A-Za-z0-9_-])_*(" + strings.Join(quoted, "|") + ")_*($|[^A-Za-z0-9_])"
}

// noteCiteLines is the lines of the versioned files of the project that cite
// ids, in git's order, from one git grep for all of them.
func noteCiteLines(ctx context.Context, projDir string, ids []string) ([]NoteCite, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := gitback.CheckoutArgs("-C", projDir, "grep", "-I", "-n", "-z", "-i", "-F", "--no-color")
	for _, id := range ids {
		args = append(args, "-e", id)
	}
	cmd := exec.CommandContext(ctx, "git", append(append(args, "--", "."), NoteCiteExcluded(projDir)...)...)
	cmd.WaitDelay = time.Second // a child of git holding the pipe
	done := telemetry.Git()
	raw, err := cmd.Output()
	done()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, nil // git grep's "nothing found"
	}
	if err != nil {
		return nil, fmt.Errorf("reading the files that cite the notes: %w", err)
	}
	var out []NoteCite
	for _, line := range bytes.Split(raw, []byte("\n")) {
		file, rest, ok := bytes.Cut(line, []byte{0})
		if !ok {
			continue
		}
		num, text, ok := bytes.Cut(rest, []byte{0})
		if !ok {
			continue
		}
		cited := citedIDs(text, ids)
		if len(cited) > 0 {
			out = append(out, NoteCite{string(file) + ":" + string(num), cited})
		}
	}
	return out, nil
}

// citedIDs is which of ids, in canonical form, text cites, whatever the case.
func citedIDs(text []byte, ids []string) []string {
	var cited []string
	for _, m := range noteIDInText.FindAllStringIndex(domain.WithoutBaseIDs(string(text)), -1) {
		id := strings.ToUpper(string(text[m[0]:m[1]]))
		// a longer word ("RN-0001", "N-0001a") is another one: NoteCitePattern's rule
		before, after := bytes.TrimRight(text[:m[0]], "_"), bytes.TrimLeft(text[m[1]:], "_")
		if n := len(before); n > 0 && (before[n-1] == '-' || wordByte(before[n-1])) || len(after) > 0 && wordByte(after[0]) {
			continue
		}
		if slices.Contains(ids, id) && !slices.Contains(cited, id) {
			cited = append(cited, id)
		}
	}
	return cited
}

// wordByte reports an ASCII letter, digit or underscore.
func wordByte(b byte) bool { return pathChar(b) && b != '-' && b != '.' }

// dreamNoteBlock is one active note as the request shows it.
type dreamNoteBlock struct {
	note  store.Note
	block string
	size  int
}

// dreamNoteParts splits the notes into parts of at most limit characters,
// whole notes only: the notes of one first component stay together when they
// fit in a part, and a note over the limit goes alone.
func dreamNoteParts(notes []dreamNoteBlock, limit int) [][]dreamNoteBlock {
	groups := map[string][]dreamNoteBlock{}
	var names []string
	for _, n := range notes {
		name := ""
		if len(n.note.Components) > 0 {
			name = n.note.Components[0]
		}
		if groups[name] == nil {
			names = append(names, name)
		}
		groups[name] = append(groups[name], n)
	}
	slices.Sort(names)
	var parts [][]dreamNoteBlock
	var sizes []int
	open := func(size int) int { // the first part with room for size, or a new one
		for i := range parts {
			if sizes[i]+size <= limit {
				return i
			}
		}
		parts, sizes = append(parts, nil), append(sizes, 0)
		return len(parts) - 1
	}
	for _, name := range names {
		size := 0
		for _, n := range groups[name] {
			size += n.size
		}
		if size <= limit {
			i := open(size)
			parts[i], sizes[i] = append(parts[i], groups[name]...), sizes[i]+size
			continue
		}
		for _, n := range groups[name] {
			i := open(n.size)
			parts[i], sizes[i] = append(parts[i], n), sizes[i]+n.size
		}
	}
	return parts
}

// newDreamNotesPass is the pass over notes, with each one's mark and place.
func newDreamNotesPass(repoDir string, notes []store.Note, now time.Time) (DreamNotesPass, error) {
	pass := DreamNotesPass{At: now.UTC(), Hashes: map[string]string{}, When: map[string][]string{}, Components: map[string][]string{}}
	for _, n := range notes {
		h, err := store.ReviewContentHash(repoDir, "note", n.ID)
		if err != nil {
			return pass, err
		}
		pass.Hashes[n.ID], pass.When[n.ID], pass.Components[n.ID] = h, n.When, n.Components
	}
	return pass, nil
}

// dreamNoteBlocks is notes as the request shows them. d comes with what only
// the caller knows and leaves with the rest; a non-nil cardsErr says the
// answers of the cards were not read.
func dreamNoteBlocks(repoDir, projDir, cacheDir string, notes []store.Note, hashes map[string]string, d dreamNoteData) (blocks []dreamNoteBlock, cardsErr, err error) {
	queue, err := store.LoadDreamProposals(repoDir)
	if err != nil {
		return nil, nil, err
	}
	d.use, d.critic, d.since = NoteDeliveries(cacheDir), CriticDeliveries(cacheDir), NoteDeliveriesSince(cacheDir)
	d.decided = dreamNotesDecided(repoDir, projDir, queue, hashes)
	d.checks, _ = dreamCheckCards(repoDir) // unread: the ingestion holds every note
	d.files, d.filesErr = noteCitations(projDir, slices.Sorted(maps.Keys(hashes)))
	d.cards, cardsErr = noteCardCounts(repoDir) // unread: the request says so (N-0021)
	for _, n := range notes {
		text, err := dreamNoteText(repoDir, n.ID)
		if err != nil {
			return nil, nil, err
		}
		b := renderDreamNote(n, text, d)
		blocks = append(blocks, dreamNoteBlock{note: n, block: b, size: utf8.RuneCountInString(b)})
	}
	return blocks, cardsErr, nil
}

func dreamBlockIDs(blocks []dreamNoteBlock) []string {
	var ids []string
	for _, b := range blocks {
		ids = append(ids, b.note.ID)
	}
	return ids
}

// BuildDreamNotes writes the request of a pass over the notes (F-0724): every
// active note once, whole, with its use on this machine and the files that cite
// it, in as many parts as they need. file is the path of a part's request
// ("md") or answer ("json"). Nothing is written and no session is read.
func BuildDreamNotes(repoDir, projDir, cacheDir, focus string, file func(part int, ext string) string, now time.Time, instr ...lint.InstructionFile) (DreamNotesPass, []string, error) {
	all, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return DreamNotesPass{}, nil, err
	}
	active := slices.DeleteFunc(slices.Clone(all), func(n store.Note) bool { return n.State != domain.NoteActive })
	pass, err := newDreamNotesPass(repoDir, active, now)
	if err != nil {
		return pass, nil, err
	}
	misses, _ := noteMisses(repoDir, cacheDir) // unread: the ingestion drops the proposals
	blocks, cardsErr, err := dreamNoteBlocks(repoDir, projDir, cacheDir, active, pass.Hashes, dreamNoteData{misses: misses})
	if err != nil {
		return pass, nil, err
	}
	use, err := ComponentUsage(repoDir)
	if err != nil {
		return pass, nil, err
	}
	sources, shown, err := dreamNotesSources(repoDir, instr)
	if err != nil {
		return pass, nil, err
	}
	pass.Instructions = shown
	parts := dreamNoteParts(blocks, dreamNotesPartChars)
	pass.Parts = len(parts)
	for _, part := range parts {
		pass.PartNotes = append(pass.PartNotes, dreamBlockIDs(part))
	}
	return pass, dreamNotesPrompts(store.DocsLanguage(repoDir), parts, cardsErr != nil, project.FeaturesEnabled(projDir), slices.Sorted(maps.Keys(use)), DreamRunbookLines(repoDir), sources, focus, file), nil
}

// dreamNotesDecided is, per note, the proposals of an earlier pass over the
// notes that still stand for its present text: open ones and rejected ones.
func dreamNotesDecided(repoDir, projDir string, queue []store.DreamProposal, hashes map[string]string) map[string][]store.DreamProposal {
	out := map[string][]store.DreamProposal{}
	for _, p := range queue {
		if src := dreamSourceNote(p); src != "" { // accepted ones too: the note is as it was
			if p.NoteHashes[src] == hashes[src] {
				out[src] = append(out[src], p)
			}
			continue
		}
		if !dreamNotesStands(repoDir, projDir, p, hashes) {
			continue
		}
		for _, id := range dreamTargets(p) {
			out[id] = append(out[id], p)
		}
	}
	return out
}

// dreamNotesStands reports whether p, of an earlier pass over the notes, was
// rejected or waits for a person, with its notes as they are in hashes.
func dreamNotesStands(repoDir, projDir string, p store.DreamProposal, hashes map[string]string) bool {
	if p.From != store.DreamFromNotes {
		return false
	}
	if p.Kind == dreamKindConflict {
		return dreamConflictStands(repoDir, projDir, p, hashes)
	}
	// An accepted check changed no note: it stands while the text is the same.
	if p.Status == store.DreamAccepted && p.Kind != dreamKindCheck {
		return false
	}
	for _, id := range dreamTargets(p) {
		if h := hashes[id]; h == "" || h != p.NoteHashes[id] {
			return false
		}
	}
	if p.Status == store.DreamOpen && p.Kind != dreamKindCheck {
		_, why := DreamStale(repoDir, projDir, p) // the note that stays may have changed
		return why == ""
	}
	return true
}

// dreamTargets is the notes a proposal changes, by id.
func dreamTargets(p store.DreamProposal) []string {
	ids := strings.Split(p.Target, ",")
	slices.Sort(ids)
	return ids
}
