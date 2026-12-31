package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Declared note triggers (F-0457): the events a note asks to show up on.
// Two forms — edit:<path> (an exact repo-relative path or <dir>/**, the
// [component_paths] glob language) and bash:<words> (consecutive words of a
// shell command). A note may also say it holds always, or only for who looks
// for its subject (F-0748).

const (
	triggerEdit = "edit:"
	triggerBash = "bash:"
	// triggerAbout restricts a note to the cards about its words (F-0816).
	triggerAbout = "about:"
	// TriggerAlways is the note that holds in every card (F-0748).
	TriggerAlways = "always"
	// TriggerSubject is the note only for who looks for its subject (F-0748).
	TriggerSubject = "subject"
)

// triggerForms is the hint every refusal carries.
const triggerForms = "accepted forms: edit:<path> (an exact repo-relative path or <dir>/**) and bash:<words> (e.g. bash:git tag)"

var (
	// ErrTriggerKind is a trigger with neither the edit: nor the bash: prefix.
	ErrTriggerKind = errors.New("unknown trigger kind")
	// ErrTriggerPath is an edit: path that is absolute, escapes the repository
	// or uses a glob outside the trailing /**.
	ErrTriggerPath = errors.New("invalid trigger path")
	// ErrTriggerEmpty is a trigger with nothing after its prefix.
	ErrTriggerEmpty = errors.New("empty trigger")
	// ErrTriggerWords is a bash: trigger holding a shell operator: commands
	// are split on them, so such words could never match.
	ErrTriggerWords = errors.New("invalid trigger words")
	// ErrTriggerSubject is a note holding only for its subject and also on
	// another condition.
	ErrTriggerSubject = errors.New("subject takes no other condition")
	// ErrTriggerAbout is an about: condition where it does not fit (F-0816).
	ErrTriggerAbout = errors.New("invalid about condition")
	// ErrAboutShort is an about: word too short to name a subject (F-0816).
	ErrAboutShort = errors.New("subject word too short")
)

// NormalizeNoteTriggers is NormalizeTriggers for a note, which may also hold
// always or only for its subject, the latter with no other condition, and may
// restrict where it shows up to the cards about some words (F-0816).
func NormalizeNoteTriggers(in []string) ([]string, error) {
	var rest, abouts []string
	var always, subject bool
	for _, raw := range in {
		t := strings.TrimSpace(raw)
		switch {
		case t == TriggerAlways:
			always = true
		case t == TriggerSubject:
			subject = true
		case strings.HasPrefix(t, triggerAbout):
			abouts = append(abouts, strings.TrimPrefix(t, triggerAbout))
		default:
			rest = append(rest, raw)
		}
	}
	out, err := NormalizeTriggers(rest)
	if errors.Is(err, ErrTriggerKind) {
		return nil, fmt.Errorf("%w; a note also takes %s, %s or %s<word>[,<synonym>…]", err, TriggerAlways, TriggerSubject, triggerAbout)
	}
	if err != nil {
		return nil, err
	}
	if always {
		out = append([]string{TriggerAlways}, out...)
	}
	if subject && len(out) > 0 {
		return nil, fmt.Errorf("%w: it says the note is only for who looks for it, so give %s alone or drop it", ErrTriggerSubject, TriggerSubject)
	}
	if len(abouts) > 0 {
		if always || subject || len(abouts) > 1 {
			return nil, fmt.Errorf("%w: a note takes one %s condition, and not beside %s or %s", ErrTriggerAbout, triggerAbout, TriggerAlways, TriggerSubject)
		}
		words, err := normalizeAbout(abouts[0])
		if err != nil {
			return nil, err
		}
		out = append(out, AboutTrigger(words))
	}
	if subject {
		return []string{TriggerSubject}, nil
	}
	return out, nil
}

// aboutMin is the fewest characters a subject word has: a shorter one is in
// every text.
const aboutMin = 3

// normalizeAbout is the words of an about: condition, lowercased and without
// repeats.
func normalizeAbout(list string) ([]string, error) {
	var out []string
	for _, w := range strings.Split(list, ",") {
		w = strings.ToLower(strings.Join(strings.Fields(w), " "))
		switch {
		case w == "" || slices.Contains(out, w):
		case utf8.RuneCountInString(w) < aboutMin:
			return nil, fmt.Errorf("%w: %q has less than %d letters", ErrAboutShort, w, aboutMin)
		default:
			out = append(out, w)
		}
	}
	if out == nil {
		return nil, fmt.Errorf("%w: %s takes the words, as in %sjira,atlassian", ErrTriggerEmpty, triggerAbout, triggerAbout)
	}
	return out, nil
}

// AboutTrigger is the about: condition of words.
func AboutTrigger(words []string) string { return triggerAbout + strings.Join(words, ",") }

// AboutWords are the words of the about: condition in when, nil without one.
func AboutWords(when []string) []string {
	for _, t := range when {
		if list, ok := strings.CutPrefix(t, triggerAbout); ok {
			return strings.Split(list, ",")
		}
	}
	return nil
}

// WithoutAbout is when less its about: condition: what says where a note shows
// up, since about: only restricts it.
func WithoutAbout(when []string) []string {
	var out []string
	for _, t := range when {
		if !strings.HasPrefix(t, triggerAbout) {
			out = append(out, t)
		}
	}
	return out
}

// UnionTriggers is the joined triggers of several notes as one valid set:
// subject leaves when another condition is there, which shows the note in more
// places; their subject words make one about: condition, and none when one of
// the notes had none (F-0816).
func UnionTriggers(lists ...[]string) []string {
	var out, words []string
	about := true
	for _, l := range lists {
		w := AboutWords(l)
		about = about && w != nil
		for _, x := range w {
			if !slices.Contains(words, x) {
				words = append(words, x)
			}
		}
		for _, t := range WithoutAbout(l) {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	if len(out) > 1 {
		out = slices.DeleteFunc(out, func(t string) bool { return t == TriggerSubject })
	}
	if about && words != nil {
		out = append(out, AboutTrigger(words))
	}
	return out
}

// shellOperators separate commands, so no bash: trigger holds one.
const shellOperators = ";&|()"

// NormalizeTriggers validates each trigger and returns them in canonical form,
// blanks dropped and duplicates removed (order-preserving): edit: paths with
// forward slashes and no leading "./", bash: words joined by one space. Any
// invalid trigger yields an error naming it and no partial result.
func NormalizeTriggers(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range in {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		var norm string
		switch {
		case strings.HasPrefix(t, triggerEdit):
			p, err := normalizeTriggerPath(strings.TrimSpace(strings.TrimPrefix(t, triggerEdit)))
			if err != nil {
				return nil, fmt.Errorf("%w: %q — %s", err, raw, triggerForms)
			}
			norm = triggerEdit + p
		case strings.HasPrefix(t, triggerBash):
			words := strings.Fields(strings.TrimPrefix(t, triggerBash))
			if len(words) == 0 {
				return nil, fmt.Errorf("%w: %q — %s", ErrTriggerEmpty, raw, triggerForms)
			}
			if strings.ContainsAny(strings.Join(words, ""), shellOperators) {
				return nil, fmt.Errorf("%w: %q holds a shell operator (%s); one trigger per command — %s", ErrTriggerWords, raw, shellOperators, triggerForms)
			}
			norm = triggerBash + strings.Join(words, " ")
		default:
			return nil, fmt.Errorf("%w: %q — %s", ErrTriggerKind, raw, triggerForms)
		}
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out, nil
}

func normalizeTriggerPath(p string) (string, error) {
	p = strings.ReplaceAll(p, `\`, "/")
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	switch {
	case p == "":
		return "", ErrTriggerEmpty
	case strings.HasPrefix(p, "/"), len(p) > 1 && p[1] == ':':
		return "", ErrTriggerPath // absolute (POSIX or a Windows drive)
	case strings.HasSuffix(p, "/"):
		return "", ErrTriggerPath // a bare dir never matches a file: <dir>/**
	}
	base := strings.TrimSuffix(p, "/**")
	if base == "" || base == "**" || strings.Contains(base, "*") {
		return "", ErrTriggerPath
	}
	for _, seg := range strings.Split(base, "/") {
		if seg == ".." || seg == "." || seg == "" {
			return "", ErrTriggerPath
		}
	}
	return p, nil
}

// MatchGlob reports whether the slash path matches glob: an exact path, or a
// "dir/**" suffix that matches anything under dir. Broader glob semantics
// (intra-segment '*') are out of scope (F-0113, F-0457).
func MatchGlob(glob, path string) bool {
	if glob == path {
		return true
	}
	if strings.HasSuffix(glob, "/**") {
		prefix := strings.TrimSuffix(glob, "**") // keep the trailing slash: "dir/"
		return strings.HasPrefix(path, prefix)
	}
	return false
}

// GlobRegexp turns a path glob into a case-insensitive full-path regexp:
// ** crosses directories, * and ? stay inside one. The MCP file finder and
// the risk gate's sensitive paths (F-0516) share it.
func GlobRegexp(glob string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("(?i)^")
	for i := 0; i < len(glob); i++ {
		switch {
		case strings.HasPrefix(glob[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(glob[i:], "**"):
			b.WriteString(".*")
			i++
		case glob[i] == '*':
			b.WriteString("[^/]*")
		case glob[i] == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(glob[i])))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// PathTriggerScore rates how specifically trig matches the repo-relative
// slash path rel: 2 for an exact edit: path, 1 for an edit: <dir>/**, 0 when
// it does not match (or trig is not an edit: trigger).
func PathTriggerScore(trig, rel string) int {
	g, ok := strings.CutPrefix(trig, triggerEdit)
	if !ok || !MatchGlob(g, rel) {
		return 0
	}
	if g == rel {
		return 2
	}
	return 1
}

// CommandTriggerWords is the number of words of the bash: trigger trig when
// they are the first words of a command cmd runs, 0 otherwise (or when trig is
// not a bash: trigger). A text inside quotes, a heredoc or a comment runs
// nothing (F-0748), and a program invoked by path (./bin/cerne) also answers
// to its base name.
func CommandTriggerWords(trig, cmd string) int {
	w, ok := strings.CutPrefix(trig, triggerBash)
	if !ok {
		return 0
	}
	want := strings.Fields(w)
	if len(want) == 0 || !triggerAt(want, cmd, 0) {
		return 0
	}
	return len(want)
}
