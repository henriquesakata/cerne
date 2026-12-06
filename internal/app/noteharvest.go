package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrNoMemoryDir: the project has no agent memory folder to harvest (F-0576).
var ErrNoMemoryDir = errors.New("no agent memory folder found")

// HarvestItem is one memory file as the harvest sees it (F-0576).
type HarvestItem struct {
	File        string         `json:"file"`
	Type        string         `json:"type"`
	Title       string         `json:"title"`
	Body        string         `json:"body"`
	Verdict     string         `json:"verdict"` // propose | local | machine | secret | similar
	Reason      string         `json:"reason,omitempty"`
	MachineLine string         `json:"machine_line,omitempty"`
	Similar     []SimilarMatch `json:"similar,omitempty"`
	Closest     []SimilarMatch `json:"closest,omitempty"`     // the notes the search finds for a proposed item: compare before taking
	State       string         `json:"state,omitempty"`       // harvested | left | changed
	Note        string         `json:"note,omitempty"`        // the note a harvest created
	SecretLine  string         `json:"secret_line,omitempty"` // the first credential-like line, masked
	sha         string
	rawTitle    string // Title before masking
	rawBody     string // Body before masking: what a forced take writes
	unreadable  bool   // the header is not closed: never taken, not even forced
}

var (
	ErrHarvestNotItem       = errors.New("not an item of the memory folder")
	ErrHarvestNotProposed   = errors.New("the item is not proposed for harvest")
	ErrHarvestUnreadable    = errors.New("the item header is unreadable")
	ErrHarvestDone          = errors.New("the item was already harvested")
	ErrHarvestSecretTitle   = errors.New("the item title carries a secret")
	ErrHarvestNotRemembered = errors.New("the note was created but the harvest was not recorded")
)

// HarvestTake is what a harvest passes to the note beyond the item's own title
// and body; the title replaces the item's when set.
type HarvestTake struct {
	Title                    string
	Facets, Components, When []string
	Gist                     string
	Force                    bool
}

// harvestFile is the append-only record of the decisions, at the cache root
// like notedelivery.ndjson (F-0572): one line per take or leave.
const harvestFile = "noteharvest.ndjson"

type harvestLine struct {
	TS     time.Time `json:"ts"`
	Dir    string    `json:"dir"`
	File   string    `json:"file"`
	SHA    string    `json:"sha"`
	Action string    `json:"action"` // take | leave
	Note   string    `json:"note,omitempty"`
}

func appendHarvest(cacheDir string, l harvestLine) error {
	line, err := json.Marshal(l)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(cacheDir, harvestFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(line, '\n'))
	return err
}

// harvestDir is the key of a memory folder in the record.
func harvestDir(memDir string) string {
	if abs, err := filepath.Abs(memDir); err == nil {
		memDir = abs
	}
	return filepath.Clean(memDir)
}

// lastHarvest is the last decision per file; a torn line is skipped.
func lastHarvest(cacheDir, memDir string) map[string]harvestLine {
	out := map[string]harvestLine{}
	raw, _ := os.ReadFile(filepath.Join(cacheDir, harvestFile))
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var h harvestLine
		if json.Unmarshal(l, &h) == nil && h.File != "" && h.Dir == harvestDir(memDir) {
			out[h.File] = h
		}
	}
	return out
}

// listedItem is the item named file, or ErrHarvestNotItem: only what the
// listing shows is ever acted on (the name may come from a browser).
func listedItem(repoDir, cacheDir, memDir, file string) (HarvestItem, error) {
	items, err := ListHarvest(repoDir, cacheDir, memDir)
	if err != nil {
		return HarvestItem{}, err
	}
	for _, it := range items {
		if it.File == file {
			return it, nil
		}
	}
	return HarvestItem{}, fmt.Errorf("%w: %q", ErrHarvestNotItem, file)
}

// TakeHarvest turns one proposed item into an active note through CreateNote
// (so its duplicate guard applies) and only then remembers it. An item that is
// not proposed (stays local, machine-specific, secret-looking, similar to an
// active note) or that was left local is refused unless o.Force; one already
// harvested is never taken again. The memory folder is never written.
func TakeHarvest(repoDir, projDir, cacheDir, memDir, file string, o HarvestTake) (store.Note, error) {
	it, err := listedItem(repoDir, cacheDir, memDir, file)
	if err != nil {
		return store.Note{}, err
	}
	if it.unreadable {
		return store.Note{}, fmt.Errorf("%w: %s (a header must never land in a note body)", ErrHarvestUnreadable, file)
	}
	if it.State == "harvested" || it.State == "changed" {
		return store.Note{}, doneErr(it)
	}
	if it.Title != it.rawTitle && strings.TrimSpace(o.Title) == "" {
		return store.Note{}, fmt.Errorf("%w: %s (pass --title: a token must not land in a note title or a commit message)", ErrHarvestSecretTitle, file)
	}
	if !o.Force && (it.Verdict != "propose" || it.State == "left") {
		why := it.Reason
		if it.State == "left" {
			why = "you chose to leave it local"
		}
		if it.Type == "user" || it.Type == "feedback" {
			why += "; forcing a personal item is the human's decision, not the agent's"
		}
		return store.Note{}, fmt.Errorf("%w: %s (%s); --force overrides this verdict, never the duplicate guard", ErrHarvestNotProposed, file, why)
	}
	title := firstNonEmpty(strings.TrimSpace(o.Title), it.rawTitle)
	n, err := CreateNote(repoDir, projDir, title, it.rawBody, nil, o.Facets, o.Components, o.When, o.Gist, nil, false, false) // --force never reaches the duplicate guard
	if err != nil {
		return store.Note{}, err
	}
	if err := appendHarvest(cacheDir, harvestLine{time.Now().UTC(), harvestDir(memDir), file, it.sha, "take", n.ID}); err != nil {
		return n, fmt.Errorf("%s created but not remembered (%v): %w", n.ID, err, ErrHarvestNotRemembered)
	}
	return n, nil
}

// doneErr refuses what a note already carries: complement it, do not repeat it.
func doneErr(it HarvestItem) error {
	return fmt.Errorf("%w: %s became %s; complement it with 'cerne note errata %s'", ErrHarvestDone, it.File, it.Note, it.Note)
}

// LeaveHarvest remembers the choice to keep one item local.
func LeaveHarvest(repoDir, cacheDir, memDir, file string) error {
	it, err := listedItem(repoDir, cacheDir, memDir, file)
	if err != nil {
		return err
	}
	if it.State == "harvested" || it.State == "changed" {
		return doneErr(it)
	}
	return appendHarvest(cacheDir, harvestLine{time.Now().UTC(), harvestDir(memDir), file, it.sha, "leave", ""})
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`) // Claude Code's folder rule

var (
	indexLink = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	// A path of this machine: preceded by a non-host character (so a URL such
	// as github.com/home/x/ is not one) and, for a home folder, followed by a
	// real name (so <name>, {id}, :id and $USER are placeholders, not hits).
	machinePath = regexp.MustCompile(`(?:(?:^|[^A-Za-z0-9._/-])|/mnt/[a-z]|://)/(?:Users|home)/([A-Za-z0-9_][A-Za-z0-9_.-]*)` + // group 1: the name (WSL and file:/// forms included)
		`|(?:^|[^A-Za-z0-9._/-])/root/` +
		`|(?:^|[^\\])\\\\[A-Za-z0-9_.-]+\\[A-Za-z0-9_$.-]+` + // UNC \\host\share
		`|(?:^|[^A-Za-z0-9])(?:[A-Z]:[\\/]|[a-z]:\\[A-Za-z0-9_]{2,})` + // drive root; lower case needs a path segment
		`|(?:^|[^A-Za-z0-9])-(?:Users|home)-[A-Za-z0-9_]+-`) // Claude's folder form of a home path
)

// ciHomes are home folders of CI runners and containers: team facts, not a machine.
var ciHomes = map[string]bool{"runner": true, "node": true}

// hasMachinePath reports a machine-path hit in one line.
func hasMachinePath(l string) bool {
	for _, m := range machinePath.FindAllStringSubmatch(l, -1) {
		if !ciHomes[m[1]] {
			return true
		}
	}
	return false
}

// ListHarvest reads and triages every item of memDir; it writes nothing.
func ListHarvest(repoDir, cacheDir, memDir string) ([]HarvestItem, error) {
	entries, err := os.ReadDir(memDir)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoMemoryDir, err)
	}
	titles := map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(memDir, "MEMORY.md")); err == nil {
		for _, l := range strings.Split(string(raw), "\n") {
			if m := indexLink.FindStringSubmatch(l); m != nil {
				titles[m[2]] = m[1]
			}
		}
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	last := lastHarvest(cacheDir, memDir)
	// The index is brought up to the clone's head, and built when missing, the way
	// search keeps it (F-0575); the notes are looked up by id from the search hits.
	refreshIndex(repoDir, true)
	dbPath := project.IndexPathForRepo(repoDir)
	byID := map[string]store.Note{}
	for _, n := range notes {
		byID[n.ID] = n
	}
	var items []HarvestItem
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || name == "MEMORY.md" || !strings.HasSuffix(name, ".md") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(memDir, name))
		if err != nil {
			return nil, err
		}
		it := HarvestItem{File: name}
		h := parseMemoryItem(string(raw))
		it.Type, it.Body, it.unreadable = h.typ, h.body, h.bad
		it.Title = firstNonEmpty(titles[name], h.desc, strings.TrimSuffix(name, ".md"))
		switch {
		case h.bad:
			it.Verdict, it.Reason = "local", "unreadable header"
		case h.conflict:
			it.Verdict, it.Reason = "local", "conflicting types in the header"
		case it.Type == "project" || it.Type == "reference":
			it.Verdict = "propose"
		case it.Type == "user" || it.Type == "feedback":
			it.Verdict, it.Reason = "local", "type "+it.Type+" is personal to the agent's person"
		default:
			it.Verdict, it.Reason = "local", "no known type in the header"
		}
		if line := machineLine(it.Title+"\n"+it.Body, home); line != "" {
			it.Verdict, it.Reason, it.MachineLine = "machine", "cites a path of this machine", maskText(line)
		}
		it.rawBody, it.rawTitle = it.Body, it.Title
		if ok, line := secretLine(it.Title + "\n" + it.Body); ok {
			it.Verdict, it.Reason, it.SecretLine = "secret", "may contain a secret", line
			it.Body, it.Title = maskText(it.Body), maskText(it.Title)
		}
		sum := sha256.Sum256(raw)
		it.sha = hex.EncodeToString(sum[:])
		if l, ok := last[name]; ok {
			switch {
			case l.SHA == it.sha && l.Action == "take":
				it.State, it.Note = "harvested", l.Note
			case l.SHA == it.sha:
				it.State = "left"
			case l.Action == "take":
				it.State, it.Note = "changed", l.Note
			}
		}
		it.Similar = similarToItem(repoDir, notes, it.rawTitle, it.rawBody, it.Note) // it.Note: the note the item became
		if it.Verdict == "propose" && len(it.Similar) > 0 {
			var ids []string
			for _, m := range it.Similar {
				ids = append(ids, m.ID)
			}
			it.Verdict = "similar"
			it.Reason = "shares the subject of " + strings.Join(ids, ", ") + ": compare; the same fact: 'cerne note errata " + it.Similar[0].ID + "'; not worth bringing: --leave; a different fact: --take --force (plus --title when its title hits the note new guard)"
		}
		if it.Verdict == "propose" && it.State == "" {
			it.Closest = closestNotes(dbPath, byID, repoDir, it.rawTitle, it.rawBody)
		}
		items = append(items, it)
	}
	return items, nil
}

// memHeader is a memory file split into its --- header and body.
type memHeader struct {
	typ, desc, body string
	conflict        bool // the header gives two different types
	bad             bool // the header is not closed
}

// parseMemoryItem splits the --- header after normalizing a BOM and CRLF. The
// type is a top-level `type:` or a `type:` directly under a top-level
// `metadata:` (both formats exist); any other nested `type:` is ignored and two
// different values conflict. The description is a top-level `description:`.
func parseMemoryItem(raw string) memHeader {
	raw = strings.ReplaceAll(strings.TrimPrefix(raw, "\ufeff"), "\r\n", "\n")
	// The header opens at the first non-blank line when it is `---` (trailing
	// spaces allowed) and closes at the next such line.
	lines := strings.Split(raw, "\n")
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	isRule := func(l string) bool { return strings.TrimRight(l, " \t") == "---" }
	if start >= len(lines) || !isRule(lines[start]) {
		return memHeader{body: raw}
	}
	end := -1
	for j := start + 1; j < len(lines); j++ {
		if isRule(lines[j]) {
			end = j
			break
		}
	}
	if end < 0 {
		return memHeader{body: raw, bad: true}
	}
	head, body := strings.Join(lines[start+1:end], "\n"), strings.Join(lines[end+1:], "\n")
	h := memHeader{body: body}
	var types []string
	inMeta, childIndent := false, -1
	for _, l := range strings.Split(head, "\n") {
		if strings.TrimSpace(l) == "" || strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		trimmed := strings.TrimLeft(l, " \t")
		k, v, _ := strings.Cut(trimmed, ":")
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if indent := len(l) - len(trimmed); indent > 0 {
			if inMeta {
				if childIndent < 0 {
					childIndent = indent
				}
				if indent == childIndent && k == "type" {
					types = append(types, v)
				}
			}
			continue
		}
		inMeta, childIndent = k == "metadata", -1
		switch k {
		case "type":
			types = append(types, v)
		case "description":
			h.desc = v
		}
	}
	for _, t := range types {
		if h.typ != "" && t != h.typ {
			h.conflict = true
		}
		if h.typ == "" {
			h.typ = t
		}
	}
	return h
}

// machineLine is the first line of text citing a path of this machine: the
// user's home folder, /Users/<n>, /home/<n>, /root/, a UNC share, a drive root
// or Claude's project-folder form of those. ~/ and $HOME/ are fine.
func machineLine(text, home string) string {
	var homeRe *regexp.Regexp
	if len(home) > 1 {
		homeRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9._/-])` + regexp.QuoteMeta(home) + `(?:$|[^A-Za-z0-9_.-])`)
	}
	for _, l := range strings.Split(text, "\n") {
		if hasMachinePath(l) || (homeRe != nil && homeRe.MatchString(l)) {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// HarvestMemoryDir is the Claude Code memory folder of the project at projDir:
// <root>/projects/<project path in the main checkout, every character that is
// not a letter or digit as ->/memory under the
// first Claude root that has it. from, when set, replaces the search.
func HarvestMemoryDir(projDir, from string) (string, error) {
	if from != "" {
		if st, err := os.Stat(from); err != nil || !st.IsDir() {
			return "", fmt.Errorf("%w: %s", ErrNoMemoryDir, from)
		}
		return from, nil
	}
	slug := nonAlnum.ReplaceAllString(project.MainCheckout(projDir), "-")
	for _, root := range cost.ClaudeRoots() {
		dir := filepath.Join(root, "projects", slug, "memory")
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir, nil
		}
	}
	return "", fmt.Errorf("%w for %s (use --from <folder>)", ErrNoMemoryDir, projDir)
}
