package hooks

import (
	"regexp"
	"slices"
	"strings"
)

// This file says where lines can be pasted into a config.toml the install
// leaves alone (F-0662). A paste is offered only where it is valid by
// construction, since the decoder accepts some documents TOML forbids.

type tablePlace int

const (
	// tableClosed: written in another form (dotted keys, an inline table), or
	// under a parent that is. No paste.
	tableClosed tablePlace = iota
	// tableAbsent: the whole table can be pasted at the end.
	tableAbsent
	// tableHeaded: lines can be pasted under its header.
	tableHeaded
)

// tomlTablePlace says how the table of path takes lines by pasting; doc is the
// decoded file and sections is tomlSections of it.
func tomlTablePlace(doc map[string]any, sections map[string][]string, path ...string) tablePlace {
	node := doc
	for i, k := range path {
		v, ok := node[k]
		if !ok {
			return tableAbsent
		}
		name, last := strings.Join(path[:i+1], "."), i == len(path)-1
		if _, headed := sections[name]; last && headed {
			return tableHeaded
		}
		// A parent takes a new sub-table only when a header at or below it
		// shows it is neither inline nor made by dotted keys.
		below := false
		for h := range sections {
			below = below || h == name || strings.HasPrefix(h, name+".")
		}
		if node, ok = v.(map[string]any); last || !ok || !below {
			return tableClosed
		}
	}
	return tableClosed
}

// tomlHeader matches a table header of bare keys. A quoted one is not
// recognised, which only costs the paste.
var tomlHeader = regexp.MustCompile(`^\s*\[\s*([A-Za-z0-9_-]+(?:\s*\.\s*[A-Za-z0-9_-]+)*)\s*\]\s*(?:#.*)?$`)

// tomlSections is each header of a config.toml with the lines under it, leaving
// out comments and what is inside a multi-line string.
func tomlSections(raw string) map[string][]string {
	sections := map[string][]string{}
	name, quote := "", ""
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if quote == "" {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			if m := tomlHeader.FindStringSubmatch(line); m != nil {
				name = strings.Join(strings.Fields(strings.ReplaceAll(m[1], ".", " ")), ".")
				sections[name] = []string{}
				continue
			}
			sections[name] = append(sections[name], line)
		}
		for _, q := range []string{`"""`, `'''`} {
			if (quote == "" || quote == q) && strings.Count(line, q)%2 == 1 {
				quote = strings.TrimPrefix(q, quote)
			}
		}
	}
	delete(sections, "") // the root has no header to paste under
	return sections
}

// dottedKey reports whether a line of section writes key with dotted keys.
func dottedKey(section []string, key string) bool {
	return slices.ContainsFunc(section, func(l string) bool {
		rest, ok := strings.CutPrefix(strings.TrimSpace(l), key)
		return ok && strings.HasPrefix(strings.TrimSpace(rest), ".")
	})
}
