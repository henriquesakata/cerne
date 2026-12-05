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
	Verdict     string         `json:"verdict"` // propose | local | machine
	Reason      string         `json:"reason,omitempty"`
	MachineLine string         `json:"machine_line,omitempty"`
	Similar     []SimilarMatch `json:"similar,omitempty"`
	State       string         `json:"state,omitempty"` // harvested | left | changed
	Note        string         `json:"note,omitempty"`  // the note a harvest created
	sha         string
}

var (
	ErrHarvestNotItem     = errors.New("not an item of the memory folder")
	ErrHarvestNotProposed = errors.New("the item is not proposed for harvest")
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

// lastHarvest is the last decision per file; a torn line is skipped.
func lastHarvest(cacheDir string) map[string]harvestLine {
	out := map[string]harvestLine{}
	raw, _ := os.ReadFile(filepath.Join(cacheDir, harvestFile))
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var h harvestLine
		if json.Unmarshal(l, &h) == nil && h.File != "" {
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
// not proposed (stays local, machine-specific, already harvested or left) is
// refused unless o.Force. The memory folder is never written.
func TakeHarvest(repoDir, projDir, cacheDir, memDir, file string, o HarvestTake) (store.Note, error) {
	it, err := listedItem(repoDir, cacheDir, memDir, file)
	if err != nil {
		return store.Note{}, err
	}
	if !o.Force && (it.Verdict != "propose" || it.State != "") {
		why := it.Reason
		if it.State != "" {
			why = "already " + it.State
		}
		return store.Note{}, fmt.Errorf("%w: %s (%s); --force overrides", ErrHarvestNotProposed, file, why)
	}
	title := firstNonEmpty(strings.TrimSpace(o.Title), it.Title)
	n, err := CreateNote(repoDir, projDir, title, it.Body, nil, o.Facets, o.Components, o.When, o.Gist, nil, false, o.Force)
	if err != nil {
		return store.Note{}, err
	}
	if err := appendHarvest(cacheDir, harvestLine{time.Now().UTC(), file, it.sha, "take", n.ID}); err != nil {
		return n, fmt.Errorf("%s created but not remembered: %w", n.ID, err)
	}
	return n, nil
}

// LeaveHarvest remembers the choice to keep one item local.
func LeaveHarvest(repoDir, cacheDir, memDir, file string) error {
	it, err := listedItem(repoDir, cacheDir, memDir, file)
	if err != nil {
		return err
	}
	return appendHarvest(cacheDir, harvestLine{time.Now().UTC(), file, it.sha, "leave", ""})
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`) // Claude Code's folder rule

var (
	indexLink   = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	machinePath = regexp.MustCompile(`/Users/[^/\s]+/|/home/[^/\s]+/|\b[A-Za-z]:\\`)
)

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
	last := lastHarvest(cacheDir)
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
		var desc string
		it.Type, desc, it.Body = parseMemoryItem(string(raw))
		it.Title = firstNonEmpty(titles[name], desc, strings.TrimSuffix(name, ".md"))
		switch it.Type {
		case "project", "reference":
			it.Verdict = "propose"
		case "user", "feedback":
			it.Verdict, it.Reason = "local", "type "+it.Type+" is personal to the agent's person"
		default:
			it.Verdict, it.Reason = "local", "no known type in the header"
		}
		if line := machineLine(it.Body, home); line != "" {
			it.Verdict, it.Reason, it.MachineLine = "machine", "cites a path of this machine", line
		}
		for _, n := range similarNotes(notes, it.Title, "") {
			it.Similar = append(it.Similar, SimilarMatch{ID: n.ID, State: string(n.State), Title: n.Title})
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
		items = append(items, it)
	}
	return items, nil
}

// parseMemoryItem splits the --- header: the type comes from `type:` or from
// `metadata.type:` (both formats exist), the description from `description:`.
func parseMemoryItem(raw string) (typ, desc, body string) {
	rest, ok := strings.CutPrefix(raw, "---\n")
	if !ok {
		return "", "", raw
	}
	head, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return "", "", raw
	}
	for _, l := range strings.Split(head, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(l), ":")
		switch k {
		case "type":
			typ = strings.Trim(strings.TrimSpace(v), `"'`)
		case "description":
			desc = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return typ, desc, body
}

// machineLine is the first body line citing the home folder, a /Users/<n>/ or
// /home/<n>/ path or a drive root; a bare ~/ is not machine-specific.
func machineLine(body, home string) string {
	for _, l := range strings.Split(body, "\n") {
		if machinePath.MatchString(l) || (len(home) > 1 && strings.Contains(l, home)) {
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
