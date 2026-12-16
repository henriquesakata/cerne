package app

import (
	"regexp"
	"strings"
)

// dreamExcerptMax is the most characters an excerpt keeps (F-0618).
const dreamExcerptMax = 300

const redacted = "[redacted]"

// dreamSecrets are the shapes swapped for [redacted], in order: the wide
// ones (a key block, a header) before the narrow ones inside them. A group 1,
// when there is one, is the part that stays (the key's name, the separator).
var dreamSecrets = []struct {
	re   *regexp.Regexp
	keep string // the replacement
}{
	{regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`), redacted},
	{regexp.MustCompile(`(?i)(\bauthorization\s*[:=]\s*)(?:(?:bearer|basic|token)\s+)?[^\s"']+`), "${1}" + redacted},
	{regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{8,}`), redacted},
	{regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`), redacted},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}`), redacted},
	{regexp.MustCompile(`\bxox[a-z][-][A-Za-z0-9-]{10,}`), redacted},
	{regexp.MustCompile(`\bxapp[-][A-Za-z0-9-]{10,}`), redacted},
	{regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), redacted},
	{regexp.MustCompile(`\bglpat[-][A-Za-z0-9_-]{16,}`), redacted},
	{regexp.MustCompile(`\bnpm_[A-Za-z0-9]{20,}`), redacted},
	{regexp.MustCompile(`\b[sr]k_(?:live|test)_[A-Za-z0-9]{10,}`), redacted},
	{regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{30,}`), redacted},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]+`), redacted},
	{regexp.MustCompile(`(://[^/\s:@]+:)[^/\s@]+@`), "${1}" + redacted + "@"},
	{regexp.MustCompile(`(?i)(--?(?:password|passwd|token|secret|api-?key)[ =])[^\s"']+`), "${1}" + redacted},
	// A name and its value: = takes any value, : (prose often has "token: x") a value of 6 or more.
	{regexp.MustCompile(`(?i)(\b[A-Za-z0-9_]*(?:password|passwd|pwd|pass|senha|secret|token|api[_-]?key)[A-Za-z0-9_]*["']?\s*=\s*["']?)[^\s"'&;]+`), "${1}" + redacted},
	{regexp.MustCompile(`(?i)(\b[A-Za-z0-9_]*(?:password|passwd|pwd|pass|senha|secret|token|api[_-]?key)[A-Za-z0-9_]*["']?\s*:\s*["']?)[^\s"'&;,]{6,}`), "${1}" + redacted},
}

// dreamBareSecret is a secret word followed by a value with no = or :, as in
// "TOKEN abc123". Only a value with a digit counts, so "token budget" stays.
var dreamBareSecret = regexp.MustCompile(`(?i)(\b(?:password|passwd|senha|secret|token|api[_-]?key)\b)(\s+)([A-Za-z0-9_./+=-]{6,})`)

// RedactSecrets swaps text shaped like a secret (a token, an API key, a
// password, an authorization header, a private key) for [redacted]. It runs on
// what a session said before that goes to a prompt or to the shared backend
// (F-0618). Biased to over-redact: a token budget stays, a token= does not.
func RedactSecrets(s string) string {
	for _, p := range dreamSecrets {
		s = p.re.ReplaceAllString(s, p.keep)
	}
	return dreamBareSecret.ReplaceAllStringFunc(s, func(m string) string {
		sub := dreamBareSecret.FindStringSubmatch(m)
		if !strings.ContainsAny(sub[3], "0123456789") {
			return m
		}
		return sub[1] + sub[2] + redacted
	})
}

// ClipExcerpt redacts s, then keeps at most dreamExcerptMax characters: the
// cut comes second, so it can never leave the start of a secret behind.
func ClipExcerpt(s string) string {
	if r := []rune(RedactSecrets(s)); len(r) > dreamExcerptMax {
		return string(r[:dreamExcerptMax])
	}
	return RedactSecrets(s)
}
