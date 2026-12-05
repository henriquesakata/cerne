package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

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
}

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
	var items []HarvestItem
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name == "MEMORY.md" || !strings.HasSuffix(name, ".md") {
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
// <root>/projects/<main checkout path with / and . as ->/memory under the
// first Claude root that has it. from, when set, replaces the search.
func HarvestMemoryDir(projDir, from string) (string, error) {
	if from != "" {
		if st, err := os.Stat(from); err != nil || !st.IsDir() {
			return "", fmt.Errorf("%w: %s", ErrNoMemoryDir, from)
		}
		return from, nil
	}
	slug := strings.NewReplacer("/", "-", ".", "-").Replace(project.MainCheckout(projDir))
	for _, root := range cost.ClaudeRoots() {
		dir := filepath.Join(root, "projects", slug, "memory")
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir, nil
		}
	}
	return "", fmt.Errorf("%w for %s (use --from <folder>)", ErrNoMemoryDir, projDir)
}
