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

// reSuperpowersDate splits the leading YYYY-MM-DD- off a file name stem.
var reSuperpowersDate = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})-(.+)$`)

// spSuffixes are the kind suffixes stripped from a topic, one at most.
var spSuffixes = []string{"-design", "-plan", "-implementation"}

// parseSuperpowersName splits a file name into date and topic: the .md
// extension and the suffix are matched case-insensitively and exactly one
// trailing suffix is stripped. ok is false for a non-.md name.
func parseSuperpowersName(name string) (date, topic string, ok bool) {
	if len(name) < 3 || !strings.EqualFold(name[len(name)-3:], ".md") {
		return "", "", false
	}
	topic = name[:len(name)-3]
	if m := reSuperpowersDate.FindStringSubmatch(topic); m != nil {
		date, topic = m[1], m[2]
	}
	for _, suf := range spSuffixes {
		if len(topic) > len(suf) && strings.EqualFold(topic[len(topic)-len(suf):], suf) {
			topic = topic[:len(topic)-len(suf)]
			break
		}
	}
	return date, topic, true
}

// LeftOut is what the Superpowers import does not bring in.
type LeftOut struct {
	Older []string // rel paths of superseded versions of a topic (same kind, older date)
	Other int      // files under docs/superpowers/ outside specs/, plans/ and runbooks/
}

// spDoc is one spec or plan file of a topic.
type spDoc struct {
	date  string // "" when the name has no date: loses to any dated file
	name  string
	abs   string
	rel   string
	topic string // original-case topic, for the title fallback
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
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(superpowersDir), sub))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() { // directories, symlinks, devices
			continue
		}
		date, topic, ok := parseSuperpowersName(name)
		if !ok {
			continue
		}
		d := spDoc{
			date: date, name: name, topic: topic,
			abs: filepath.Join(root, filepath.FromSlash(superpowersDir), sub, name),
			rel: superpowersDir + "/" + sub + "/" + name,
		}
		key := strings.ToLower(topic)
		t := into[key]
		if t == nil {
			t = &spTopic{}
			into[key] = t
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
		var alt []string
		orig := ""
		state := "candidate"
		if len(t.specs) > 0 {
			b, err := os.ReadFile(t.specs[0].abs)
			if err != nil {
				return nil, nil, err
			}
			specBody = b
			files["spec.md"] = t.specs[0].abs
			alt = append(alt, t.specs[0].rel)
			orig = t.specs[0].topic
		}
		if len(t.plans) > 0 {
			b, err := os.ReadFile(t.plans[0].abs)
			if err != nil {
				return nil, nil, err
			}
			planBody = b
			files["plan.md"] = t.plans[0].abs
			alt = append(alt, t.plans[0].rel)
			if orig == "" {
				orig = t.plans[0].topic
			}
			state = planState(planBody)
		}
		title := firstHeading(specBody)
		if title == "" {
			title = firstHeading(planBody)
		}
		if title == "" {
			title = humanize(orig)
		}
		cands = append(cands, Candidate{Kind: "feature", Title: title, State: state, Files: files, Source: superpowersDir + "/" + n, Alt: alt})
	}
	sort.Strings(older)
	return cands, older, nil
}

var reCheckbox = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+\[([ xX])\]`)

// planState maps a plan's checkboxes (outside fenced blocks) to a feature
// state: all checked -> implemented, some -> in_development, none or no
// boxes -> approved (Superpowers writes the plan only after the design is
// approved, but an open box does not prove the work is pending).
func planState(plan []byte) string {
	checked, open := 0, 0
	var fence byte // opening character of the open fenced block, 0 outside one
	for _, line := range strings.Split(string(plan), "\n") {
		if mdlink.IsFenceDelim(line) {
			c := strings.TrimLeft(line, " \t")[0]
			if fence == 0 {
				fence = c
			} else if c == fence {
				fence = 0
			}
			continue
		}
		if fence != 0 {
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
// spec and plan of the same topic share a feature) and returns the older
// versions it skipped. Deterministic, no model.
func scanSuperpowers(root string) ([]Candidate, []string, error) {
	return collectSuperpowers(root)
}

// countOtherSuperpowers counts the files under docs/superpowers/ outside the
// .md files of specs/, plans/ and runbooks/.
func countOtherSuperpowers(root string) (LeftOut, error) {
	var left LeftOut
	base := filepath.Join(root, filepath.FromSlash(superpowersDir))
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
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
