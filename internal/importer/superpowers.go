package importer

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/henriquesakata/cerne/internal/mdlink"
)

const superpowersDir = "docs/superpowers"

// reSuperpowersName splits a Superpowers file name into date, topic and the
// optional kind suffix: 2026-01-02-export-design.md.
var reSuperpowersName = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})-(.+?)(-design|-plan|-implementation)?\.md$`)

// LeftOut is what the Superpowers import does not bring in.
type LeftOut struct {
	Older []string // rel paths of superseded versions of a topic (same kind, older date)
	Other int      // files under docs/superpowers/ outside specs/, plans/ and runbooks/
}

// spDoc is one spec or plan file of a topic.
type spDoc struct {
	date string // "" when the name has no date: loses to any dated file
	name string
	abs  string
	rel  string
}

// newer reports whether a beats b: later date, then greater name.
func (a spDoc) newer(b spDoc) bool {
	if a.date != b.date {
		return a.date > b.date
	}
	return a.name > b.name
}

// spTopic groups the files of one topic, newest first within each kind.
type spTopic struct {
	specs, plans []spDoc
}

// readSuperpowersDir lists the .md files of docs/superpowers/<sub>, grouped by
// topic into into[topic]; kind is "specs" or "plans".
func readSuperpowersDir(root, sub string, into map[string]*spTopic) error {
	names, err := readDirNames(filepath.Join(root, filepath.FromSlash(superpowersDir), sub), false)
	if err != nil {
		return err
	}
	for _, name := range names {
		if !strings.HasSuffix(name, ".md") {
			continue
		}
		d := spDoc{
			name: name,
			abs:  filepath.Join(root, filepath.FromSlash(superpowersDir), sub, name),
			rel:  superpowersDir + "/" + sub + "/" + name,
		}
		topic := strings.TrimSuffix(name, ".md")
		if m := reSuperpowersName.FindStringSubmatch(name); m != nil {
			d.date, topic = m[1], m[2]
		} else {
			topic = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(topic, "-design"), "-plan"), "-implementation")
		}
		t := into[topic]
		if t == nil {
			t = &spTopic{}
			into[topic] = t
		}
		if sub == "specs" {
			t.specs = append(t.specs, d)
		} else {
			t.plans = append(t.plans, d)
		}
	}
	return nil
}

// newestFirst sorts docs newest first.
func newestFirst(docs []spDoc) {
	sort.Slice(docs, func(i, j int) bool { return docs[i].newer(docs[j]) })
}

// collectSuperpowers groups specs and plans by topic and returns the feature
// candidates (topics alphabetical) plus the rel paths of the older versions
// that lost to a newer file of the same topic and kind.
func collectSuperpowers(root string) ([]Candidate, []string, error) {
	topics := map[string]*spTopic{}
	if err := readSuperpowersDir(root, "specs", topics); err != nil {
		return nil, nil, err
	}
	if err := readSuperpowersDir(root, "plans", topics); err != nil {
		return nil, nil, err
	}
	names := make([]string, 0, len(topics))
	for n := range topics {
		names = append(names, n)
	}
	sort.Strings(names)

	var cands []Candidate
	var older []string
	for _, n := range names {
		t := topics[n]
		newestFirst(t.specs)
		newestFirst(t.plans)
		for _, d := range t.specs[min(1, len(t.specs)):] {
			older = append(older, d.rel)
		}
		for _, d := range t.plans[min(1, len(t.plans)):] {
			older = append(older, d.rel)
		}
		files := map[string]string{}
		var specBody, planBody []byte
		source := ""
		state := "candidate"
		if len(t.specs) > 0 {
			b, err := os.ReadFile(t.specs[0].abs)
			if err != nil {
				return nil, nil, err
			}
			specBody = b
			files["spec.md"] = t.specs[0].abs
			source = t.specs[0].rel
		}
		if len(t.plans) > 0 {
			b, err := os.ReadFile(t.plans[0].abs)
			if err != nil {
				return nil, nil, err
			}
			planBody = b
			files["plan.md"] = t.plans[0].abs
			if source == "" {
				source = t.plans[0].rel
			}
			state = planState(planBody)
		}
		title := firstHeading(specBody)
		if title == "" {
			title = firstHeading(planBody)
		}
		if title == "" {
			title = humanize(n)
		}
		cands = append(cands, Candidate{Kind: "feature", Title: title, State: state, Files: files, Source: source})
	}
	sort.Strings(older)
	return cands, older, nil
}

var reCheckbox = regexp.MustCompile(`^\s*[-*+]\s+\[([ xX])\]`)

// planState maps a plan's checkboxes (outside fenced blocks) to a feature
// state: all checked -> implemented, some -> in_development, none or no
// boxes -> approved (Superpowers writes the plan only after the design is
// approved, but an open box does not prove the work is pending).
func planState(plan []byte) string {
	checked, open := 0, 0
	fenced := false
	for _, line := range strings.Split(string(plan), "\n") {
		if mdlink.IsFenceDelim(line) {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if m := reCheckbox.FindStringSubmatch(line); m != nil {
			if m[1] == " " {
				open++
			} else {
				checked++
			}
		}
	}
	switch {
	case checked > 0 && open == 0:
		return "implemented"
	case checked > 0:
		return "in_development"
	}
	return "approved"
}

// scanSuperpowers maps docs/superpowers/ to feature candidates (one per topic:
// spec and plan of the same topic share a feature) and, through
// scanRunbooks, runbook candidates. Deterministic, no model.
func scanSuperpowers(root string) ([]Candidate, error) {
	cands, _, err := collectSuperpowers(root)
	return cands, err
}

// SuperpowersLeftOut reports what scanSuperpowers skipped.
func SuperpowersLeftOut(root string) (LeftOut, error) {
	_, older, err := collectSuperpowers(root)
	if err != nil {
		return LeftOut{}, err
	}
	left := LeftOut{Older: older}
	base := filepath.Join(root, filepath.FromSlash(superpowersDir))
	err = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(base, p)
		dir := filepath.ToSlash(filepath.Dir(rel))
		if (dir == "specs" || dir == "plans" || dir == "runbooks") && strings.HasSuffix(rel, ".md") {
			return nil
		}
		left.Other++
		return nil
	})
	return left, err
}
