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

// spDoc is one spec or plan file.
type spDoc struct {
	date  string // "" when the name has no date: loses to any dated file
	name  string
	abs   string
	rel   string
	topic string // original-case topic, for the title fallback
	body  []byte
}

// key is the case-insensitive topic the file name alone points to.
func (a spDoc) key() string { return strings.ToLower(a.topic) }

// newer reports whether a beats b: later date, then greater name.
func (a spDoc) newer(b spDoc) bool {
	if a.date != b.date {
		return a.date > b.date
	}
	return a.name > b.name
}

// readSuperpowersDir lists the regular .md files of docs/superpowers/<sub>
// with their bodies.
func readSuperpowersDir(root, sub string) ([]spDoc, error) {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(superpowersDir), sub))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var docs []spDoc
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() { // directories, symlinks, devices
			continue
		}
		date, topic, ok := parseSuperpowersName(name)
		if !ok {
			continue
		}
		abs := filepath.Join(root, filepath.FromSlash(superpowersDir), sub, name)
		body, err := os.ReadFile(abs)
		if err != nil {
			return nil, err
		}
		docs = append(docs, spDoc{date: date, name: name, topic: topic, abs: abs, rel: superpowersDir + "/" + sub + "/" + name, body: body})
	}
	return docs, nil
}

// newestFirst sorts docs newest first.
func newestFirst(docs []spDoc) {
	sort.Slice(docs, func(i, j int) bool { return docs[i].newer(docs[j]) })
}

const spCitationLines = 30

var (
	// reSpecHeader is the Superpowers v7 plan header line: **Spec:** <path>.
	reSpecHeader = regexp.MustCompile(`(?im)^\s*\**\s*spec\**\s*:(.*)$`)
	// reMdToken is a path-like token ending in .md.
	reMdToken = regexp.MustCompile("[^\\s()\\[\\]`'\"<>]+\\.[mM][dD]")
	// reSpecsPath is a docs/superpowers/specs/<file>.md path anywhere.
	reSpecsPath = regexp.MustCompile("(?i)docs/superpowers/specs/([^\\s()\\[\\]`'\"<>/]+\\.md)")
	// reRefLink is a reference link: [text][label], [label][] or [label].
	reRefLink = regexp.MustCompile(`\[([^\]]*)\](?:\[([^\]]*)\])?`)
	// reRefDef is a link reference definition: [label]: <dest>.
	reRefDef = regexp.MustCompile(`(?m)^ {0,3}\[([^\]]+)\]:[ \t]*<?([^\s>]+)`)
)

// refLabel normalizes a reference label: case-folded, inner spaces collapsed.
func refLabel(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// refTargets appends to line the destinations its reference links resolve to
// through the definitions anywhere in the plan, so a [text][spec] citation
// reads like the direct path it stands for.
func refTargets(plan []byte, line string) string {
	defs := map[string]string{}
	for _, d := range reRefDef.FindAllStringSubmatch(string(plan), -1) {
		if l := refLabel(d[1]); defs[l] == "" { // the first definition wins
			defs[l] = d[2]
		}
	}
	for _, r := range reRefLink.FindAllStringSubmatch(line, -1) {
		label := r[2]
		if label == "" {
			label = r[1]
		}
		if dest, ok := defs[refLabel(label)]; ok {
			line += " " + dest
		}
	}
	return line
}

// citedSpec returns the topic key of the existing spec a plan cites: its
// **Spec:** header line first (direct paths, then reference links resolved by
// their definitions anywhere in the plan), then any
// docs/superpowers/specs/<file>.md path in its first lines, but only when the
// plan's own name matches no spec (nameMatches). byName maps a lower-case spec
// file name to its key.
func citedSpec(plan []byte, byName map[string]string, nameMatches bool) (string, bool) {
	head := headLines(plan, spCitationLines)
	for _, m := range reSpecHeader.FindAllStringSubmatch(head, -1) {
		for _, tok := range reMdToken.FindAllString(refTargets(plan, m[1]), -1) {
			if k, ok := byName[strings.ToLower(filepath.Base(tok))]; ok {
				return k, true
			}
		}
	}
	if nameMatches { // a loose mention never beats an exact name match
		return "", false
	}
	for _, m := range reSpecsPath.FindAllStringSubmatch(head, -1) {
		if k, ok := byName[strings.ToLower(m[1])]; ok {
			return k, true
		}
	}
	return "", false
}

// spTopic groups the files of one topic.
type spTopic struct {
	specs, plans []spDoc
}

// collectSuperpowers groups specs and plans by topic and returns the feature
// candidates (topics alphabetical) plus the rel paths of the older versions
// that lost to a newer file of the same topic, kind and base name. A plan
// belongs to the spec it cites, else to the topic its own name gives; plans of
// different base names on one topic are phases, joined in date order.
func collectSuperpowers(root string) ([]Candidate, []string, error) {
	specs, err := readSuperpowersDir(root, "specs")
	if err != nil {
		return nil, nil, err
	}
	plans, err := readSuperpowersDir(root, "plans")
	if err != nil {
		return nil, nil, err
	}
	topics := map[string]*spTopic{}
	get := func(k string) *spTopic {
		if topics[k] == nil {
			topics[k] = &spTopic{}
		}
		return topics[k]
	}
	byName := map[string]string{}
	hasSpec := map[string]bool{}
	for _, d := range specs {
		get(d.key()).specs = append(get(d.key()).specs, d)
		byName[strings.ToLower(d.name)] = d.key()
		hasSpec[d.key()] = true
	}
	for _, d := range plans {
		k, ok := citedSpec(d.body, byName, hasSpec[d.key()])
		if !ok {
			k = d.key()
		}
		get(k).plans = append(get(k).plans, d)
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
		var alt []string
		var specBody []byte
		orig := ""
		files := map[string]string{}
		if len(t.specs) > 0 {
			for _, d := range t.specs[1:] {
				older = append(older, d.rel)
			}
			specBody = t.specs[0].body
			files["spec.md"] = t.specs[0].abs
			alt = append(alt, t.specs[0].rel)
			orig = t.specs[0].topic
		}
		// Per base name the newest plan wins; the winners are the phases.
		newestFirst(t.plans)
		seen := map[string]bool{}
		var phases []spDoc
		for _, d := range t.plans {
			if seen[d.key()] {
				older = append(older, d.rel)
				continue
			}
			seen[d.key()] = true
			phases = append(phases, d)
		}
		sort.Slice(phases, func(i, j int) bool { return phases[j].newer(phases[i]) })
		var planBody []byte
		parts := map[string][]DocPart{}
		if len(t.specs) > 0 {
			parts["spec.md"] = []DocPart{{Source: t.specs[0].rel, Label: t.specs[0].name, Body: t.specs[0].body}}
		}
		if len(phases) > 0 {
			files["plan.md"] = phases[0].abs
			if orig == "" {
				orig = phases[0].topic
			}
			planBody = phases[0].body
			if len(phases) > 1 {
				planBody = joinParts(planParts(phases), func(p DocPart) []byte { return p.Body })
			}
			parts["plan.md"] = planParts(phases)
			for _, d := range phases {
				alt = append(alt, d.rel)
			}
		}
		title := firstHeading(specBody)
		if title == "" {
			title = firstHeading(phases0(phases))
		}
		if title == "" {
			title = humanize(orig)
		}
		cands = append(cands, Candidate{
			Kind: "feature", Title: title, State: superpowersState(specBody, planBody, len(phases) > 0),
			Files: files, Parts: parts, Source: superpowersDir + "/" + n, Alt: alt,
		})
	}
	sort.Strings(older)
	return cands, older, nil
}

func planParts(phases []spDoc) []DocPart {
	parts := make([]DocPart, 0, len(phases))
	for _, d := range phases {
		parts = append(parts, DocPart{Source: d.rel, Label: d.name, Body: d.body})
	}
	return parts
}

// phases0 is the body of the first phase, or nil.
func phases0(phases []spDoc) []byte {
	if len(phases) == 0 {
		return nil
	}
	return phases[0].body
}

// superpowersState: the spec's status line wins (the case importer's rules,
// same bounded prefix); without one the plan's checkboxes decide, and a spec
// with no plan is a candidate.
func superpowersState(spec, plan []byte, hasPlan bool) string {
	switch status := specStatus(headLines(spec, featureStateScanLines)); {
	case status == "superseded" || status == "implemented":
		return status
	case hasPlan:
		return planState(plan)
	case status == "approved":
		return "approved"
	}
	return "candidate"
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
		if (dir == "specs" || dir == "plans" || dir == "runbooks") && strings.HasSuffix(strings.ToLower(rel), ".md") {
			return nil
		}
		left.Other++
		return nil
	})
	return left, err
}
