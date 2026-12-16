package app

import "regexp"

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
	{regexp.MustCompile(`\bxox[bpas][-][A-Za-z0-9-]{10,}`), redacted},
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), redacted},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]+`), redacted},
	{regexp.MustCompile(`(://[^/\s:@]+:)[^/\s@]+@`), "${1}" + redacted + "@"},
	{regexp.MustCompile(`(?i)(--?(?:password|passwd|token|secret|api-?key)[ =])[^\s"']+`), "${1}" + redacted},
	// A name and its value: = takes any value, : (prose often has "token: x") a value of 6 or more.
	{regexp.MustCompile(`(?i)(\b(?:password|passwd|pwd|senha|secret|token|api[_-]?key)["']?\s*=\s*["']?)[^\s"'&;]+`), "${1}" + redacted},
	{regexp.MustCompile(`(?i)(\b(?:password|passwd|pwd|senha|secret|token|api[_-]?key)["']?\s*:\s*["']?)[^\s"'&;,]{6,}`), "${1}" + redacted},
}

// RedactSecrets swaps text shaped like a secret (a token, an API key, a
// password, an authorization header, a private key) for [redacted]. It runs on
// what a session said before that goes to a prompt or to the shared backend
// (F-0618). Biased to over-redact: a token budget stays, a token= does not.
func RedactSecrets(s string) string {
	for _, p := range dreamSecrets {
		s = p.re.ReplaceAllString(s, p.keep)
	}
	return s
}

// ClipExcerpt redacts s, then keeps at most dreamExcerptMax characters: the
// cut comes second, so it can never leave the start of a secret behind.
func ClipExcerpt(s string) string {
	if r := []rune(RedactSecrets(s)); len(r) > dreamExcerptMax {
		return string(r[:dreamExcerptMax])
	}
	return RedactSecrets(s)
}
