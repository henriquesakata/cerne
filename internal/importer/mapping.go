package importer

import (
	"regexp"
	"strings"
)

// State heuristics scan a bounded prefix of each document so a stray keyword
// deep in the body never flips the mapped state.
const (
	featureStateScanLines  = 40
	decisionStateScanLines = 10
)

var (
	// reCaseDir matches a case folder name: NNNN_kebab-name.
	reCaseDir = regexp.MustCompile(`^(\d+)_(.+)$`)
	// reADRFile matches an ADR filename: adr-NNN-kebab-title.md.
	reADRFile = regexp.MustCompile(`^adr-(\d+)-(.+)\.md$`)
	// reStatusLine matches a spec's real `Status:` metadata line (line start,
	// optional bold, colon); group 1 is what follows the colon. A keyword in a
	// table cell or prose never counts.
	reStatusLine = regexp.MustCompile(`(?im)^\s*\**\s*status\**\s*:(.*)$`)
	// reStatusSuperseded: the case was superseded, discontinued, absorbed,
	// cancelled, abandoned, rejected or dropped. Word-bounded, so "abandoned"
	// is not "done".
	reStatusSuperseded = regexp.MustCompile(`(?i)\b(supersed\w*|descontinuad\w*|absorvid\w*|cancelad\w*|cancel{1,2}ed|abandoned|rejected|dropped)`)
	// reStatusDelivered: the case shipped. Word-bounded on the left, so
	// "incomplete" and "unimplemented" do not match.
	reStatusDelivered = regexp.MustCompile(`(?i)\b(done|conclu[íi]d\w*|complet(e|ed|o|a)|merged|implement(ed|ad\w*)|shipped|released)\b`)
	// reStatusNegation blocks a delivered match on the same line.
	reStatusNegation = regexp.MustCompile(`(?i)\b(not|never|n[ãa]o)\b`)
	// reStatusApproved: the spec was approved (not yet delivered).
	reStatusApproved = regexp.MustCompile(`(?i)\b(approved|aprovad\w*)`)
	// reDecisionSuperseded marks an ADR superseded by a newer one: either a
	// status line carrying the keyword, or a directed "Superseded by /
	// Substituído por" callout (e.g. the Nygard `> Superseded by adr-NNN`
	// convention). A bare prose mention of the keyword is not enough.
	reDecisionSuperseded = regexp.MustCompile(`(?im)^\s*>?\s*\**\s*(status\**\s*:.*?(supersed|substitu[íi]d)|(supersed|substitu[íi]d)\w*\s+(by|por)\b)`)
)

// featureState maps a case to a feature state from its spec body (first 40
// lines, frontmatter included) and the presence of plan.md / result.md.
func featureState(specBody []byte, hasPlan, hasResult bool) string {
	status := specStatus(headLines(specBody, featureStateScanLines))
	switch {
	case status == "superseded":
		return "superseded"
	case status == "implemented" || hasResult:
		return "implemented"
	case hasPlan:
		return "in_development"
	default:
		return "candidate"
	}
}

// specStatus reads the state a spec's own Status: line gives within head:
// "superseded", "implemented", "approved" or "" (no line, or none of those). A
// negation ("not", "não") on the line blocks the delivered and approved reads.
func specStatus(head string) string {
	var delivered, approved bool
	for _, m := range reStatusLine.FindAllStringSubmatch(head, -1) {
		line := m[1]
		if reStatusSuperseded.MatchString(line) {
			return "superseded"
		}
		if reStatusNegation.MatchString(line) {
			continue
		}
		delivered = delivered || reStatusDelivered.MatchString(line)
		approved = approved || reStatusApproved.MatchString(line)
	}
	switch {
	case delivered:
		return "implemented"
	case approved:
		return "approved"
	}
	return ""
}

// decisionState maps an ADR body (first 10 lines) to active or superseded.
func decisionState(body []byte) string {
	if reDecisionSuperseded.MatchString(headLines(body, decisionStateScanLines)) {
		return "superseded"
	}
	return "active"
}

// headLines returns the first n lines of body joined by "\n".
func headLines(body []byte, n int) string {
	lines := strings.Split(string(body), "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}

// firstHeading returns the text of the first "# " level-1 heading, skipping
// a leading frontmatter block; "" when the document has none.
func firstHeading(body []byte) string {
	lines := strings.Split(strings.TrimPrefix(string(body), bom), "\n")
	start := 0
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for j := 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "---" {
				start = j + 1
				break
			}
		}
	}
	for _, line := range lines[start:] {
		if title, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok {
			return strings.TrimSpace(title)
		}
	}
	return ""
}

// humanize converts a kebab/snake name into a display title:
// "export-csv" -> "Export csv".
func humanize(name string) string {
	s := strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(name))
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}
