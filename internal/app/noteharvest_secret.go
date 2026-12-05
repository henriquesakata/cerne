package app

import (
	"regexp"
	"strings"
)

// secretShapes are credential shapes recognizable on sight; a match is masked
// whole. They are a screen, not a scanner: the human still decides (F-0576).
var secretShapes = regexp.MustCompile(
	`-----BEGIN [A-Z ]*PRIVATE KEY-----` +
		`|\b(?:ghp|gho)_[A-Za-z0-9]{20,}` +
		`|\bgithub_pat_[A-Za-z0-9_]{20,}` +
		`|\bsk-[A-Za-z0-9_-]{16,}` +
		`|\bAKIA[0-9A-Z]{16}` +
		`|\bxox(?:b|p)-[A-Za-z0-9-]{10,}`)

// secretKeyword is `password: value`; the value (group 1) is masked unless it
// is a placeholder or too short to be one.
var secretKeyword = regexp.MustCompile(`(?i)(?:password|passwd|secret|token|api[_-]?key)["']?\s*[:=]\s*["']?([^\s"']+)`)

var placeholderValue = regexp.MustCompile(`(?i)^(?:[<{$%\[(].*|[x*.]+|your[-_].*|example|redacted|changeme|null|none)$`)

// secretLine reports whether text has a credential shape and returns the first
// such line with the secret masked as ****.
func secretLine(text string) (bool, string) {
	for _, l := range strings.Split(text, "\n") {
		if masked, hit := maskSecrets(l); hit {
			return true, strings.TrimSpace(masked)
		}
	}
	return false, ""
}

// maskSecrets masks every credential in one line.
func maskSecrets(l string) (string, bool) {
	hit := false
	if secretShapes.MatchString(l) {
		hit = true
		l = secretShapes.ReplaceAllStringFunc(l, func(m string) string {
			if strings.HasPrefix(m, "-----BEGIN") {
				return m // the header names the shape and holds no secret
			}
			return "****"
		})
	}
	var out strings.Builder
	last := 0
	for _, m := range secretKeyword.FindAllStringSubmatchIndex(l, -1) {
		v := l[m[2]:m[3]]
		if len(v) < 6 || placeholderValue.MatchString(v) || v == "****" {
			continue
		}
		hit = true
		out.WriteString(l[last:m[2]] + "****")
		last = m[3]
	}
	return out.String() + l[last:], hit
}

// maskText masks every line of text (the listing never carries a secret).
func maskText(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i], _ = maskSecrets(l)
	}
	return strings.Join(lines, "\n")
}
