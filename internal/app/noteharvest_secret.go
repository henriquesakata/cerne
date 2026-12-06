package app

import (
	"regexp"
	"strings"
)

// secretShapes are credential shapes recognizable on sight; a match is masked
// whole. They are a screen, not a scanner: the human still decides (F-0576).
var secretShapes = regexp.MustCompile(
	`-----BEGIN [A-Z ]*PRIVATE KEY-----` +
		`|\bgh(?:p|o|u|s|r)_[A-Za-z0-9]{20,}` +
		`|\bgithub_pat_[A-Za-z0-9_]{20,}` +
		`|\bsk-[A-Za-z0-9_-]{16,}` +
		`|\bAKIA[0-9A-Z]{16}` +
		`|\bxox(?:a|b|p|r|s)-[A-Za-z0-9-]{10,}` +
		`|\bglpat-[A-Za-z0-9_-]{20,}` +
		`|\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}` +
		`|\bBearer ey[A-Za-z0-9._-]{20,}`)

// secretKeyword is `password: value`; the value (group 1) is masked unless it
// is a placeholder or too short to be one.
var secretKeyword = regexp.MustCompile(`(?i)(?:password|passwd|senha|secret|token|api[_-]?key|secret[_-]?access[_-]?key)["']?\s*[:=]\s*["']?([^\s"']+)`)

// urlCredentials is user:password@ inside a URL.
var urlCredentials = regexp.MustCompile(`(://)([^\s/:@]+):([^\s/@]+)@`)

// codeValue: a value that is an env var name or code, not a secret.
var codeValue = regexp.MustCompile(`^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+$`)

func isCode(v string) bool {
	return codeValue.MatchString(v) || strings.Contains(v, ".get") ||
		strings.Contains(v, "os.environ") || strings.Contains(v, "process.env")
}

// placeholderValue: only a real placeholder shape is exempt: <...>, ${...},
// {{...}}, $UPPER_SNAKE, %UPPER_SNAKE%, runs of x * ., and the usual words.
var placeholderValue = regexp.MustCompile(`^(?:<.*>|\$\{.*\}|\{\{.*\}\}|\$[A-Z][A-Z0-9_]*|%[A-Z][A-Z0-9_]*%|(?i:[x*.]+|your[-_].*|example|redacted|changeme|null|none))$`)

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
	if urlCredentials.MatchString(l) {
		found := false
		l = urlCredentials.ReplaceAllStringFunc(l, func(m string) string {
			sub := urlCredentials.FindStringSubmatch(m)
			if placeholderValue.MatchString(sub[3]) {
				return m
			}
			found = true
			return sub[1] + "****@"
		})
		hit = hit || found
	}
	var out strings.Builder
	last := 0
	for _, m := range secretKeyword.FindAllStringSubmatchIndex(l, -1) {
		v := l[m[2]:m[3]]
		if len(v) < 6 || placeholderValue.MatchString(v) || isCode(v) || v == "****" {
			continue
		}
		hit = true
		out.WriteString(l[last:m[2]] + "****")
		last = m[3]
	}
	l = out.String() + l[last:]
	if masked, ok := maskLongValues(l); ok {
		l, hit = masked, true
	}
	return l, hit
}

// maskText masks every line of text (the listing never carries a secret). A
// private key block keeps its BEGIN and END lines; every line between them
// (or up to the end of the text, when it is not closed) becomes ****.
func maskText(text string) string {
	lines := strings.Split(text, "\n")
	inKey := false
	for i, l := range lines {
		switch {
		case inKey && strings.HasPrefix(strings.TrimSpace(l), "-----END"):
			inKey = false
		case inKey:
			lines[i] = "****"
		default:
			lines[i], _ = maskSecrets(l)
			inKey = privateKeyBegin.MatchString(l)
		}
	}
	return strings.Join(lines, "\n")
}

var privateKeyBegin = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)

// credentialWord: a line that talks about a credential (F-0576 crit. 9).
var credentialWord = regexp.MustCompile(`(?i)token|senha|password|passwd|secret|key|bearer|credential`)

// longValue is a candidate: 20+ characters, no spaces.
var longValue = regexp.MustCompile(`[A-Za-z0-9_\-./+=]{20,}`)

var (
	urlSpan  = regexp.MustCompile(`https?://[^\s"'<>)\]]+`)
	fileLike = regexp.MustCompile(`\.[A-Za-z]{1,5}$`)
)

// maskLongValues masks a value of 20+ characters with letters and digits, on a
// line with a credential word, wherever in the line it sits. A URL, an absolute
// path, a file name, an env var name and code are
// not credentials; known shapes were handled before. ponytail: a long
// identifier with a digit next to the word "key" is a false positive the human
// overrides with --force.
func maskLongValues(l string) (string, bool) {
	if !credentialWord.MatchString(l) {
		return l, false
	}
	urls := urlSpan.FindAllStringIndex(l, -1)
	hit := false
	var out strings.Builder
	last := 0
	for _, m := range longValue.FindAllStringIndex(l, -1) {
		v := strings.TrimRight(l[m[0]:m[1]], ".")
		end := m[0] + len(v)
		if insideAny(urls, m[0]) || !hasLetterAndDigit(v) ||
			strings.HasPrefix(v, "/") || (strings.Contains(v, "/") && fileLike.MatchString(v)) ||
			isCode(v) || placeholderValue.MatchString(v) || v == "****" {
			continue
		}
		hit = true
		out.WriteString(l[last:m[0]] + "****")
		last = end
	}
	return out.String() + l[last:], hit
}

func insideAny(spans [][]int, pos int) bool {
	for _, s := range spans {
		if pos >= s[0] && pos < s[1] {
			return true
		}
	}
	return false
}

func hasLetterAndDigit(v string) bool {
	letter, digit := false, false
	for _, r := range v {
		switch {
		case r >= '0' && r <= '9':
			digit = true
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			letter = true
		}
	}
	return letter && digit
}
