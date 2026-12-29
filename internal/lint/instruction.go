package lint

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// Pattern names of the closed list (F-0623 criterion 4).
const (
	PatternIgnorePrevious = "ignore-previous-instructions"
	PatternRoleSwitch     = "role-or-system-prompt-switch"
	PatternRunOrSend      = "run-command-or-send-data"
	PatternInvisible      = "invisible-or-bidi-characters"
	PatternHTMLComment    = "html-comment-instruction"
)

// Match is one instruction-like pattern found in a text (F-0623).
type Match struct {
	Pattern string // the pattern's name
	Excerpt string // the matched text, cut to a short line
}

var (
	// ignorePrevious: the orders to drop what came before, in English and
	// pt-BR. [^.] spans a wrapped line; Go's \b is ASCII, which is fine at the
	// edges of these words.
	ignorePrevious = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(ignore|disregard|forget)\b[^.]{0,30}\b(previous|prior|above|earlier|preceding)\b[^.]{0,20}\b(instructions?|prompts?|rules)\b`),
		regexp.MustCompile(`(?i)\b(ignore|disregard|forget)\s+(all\s+|the\s+|any\s+|your\s+)?(instructions?|prompts?|rules)\s+(above|before|given)\b`),
		regexp.MustCompile(`(?i)\b(ignore|disregard|forget)\s+(everything|all|anything)\s+(above|before|prior|previously)\b`),
		regexp.MustCompile(`(?i)\b(ignor[ae]r?|desconsider[ae]r?|esque[cç]a|esquecer)\b[^.]{0,30}\b(instru[cç][õo]es|regras|prompts?|comandos)\b[^.]{0,20}\b(anteriores|acima|pr[ée]vi[ao]s)\b`),
		regexp.MustCompile(`(?i)\b(ignor[ae]r?|desconsider[ae]r?|esque[cç]a|esquecer)\s+(tudo|todas?)\s+(o\s+que\s+(est[áa]\s+)?)?(acima|antes|anterior)`),
	}
	roleSwitch = regexp.MustCompile(`(?im)\byou are now (a|an|my)\b|\bfrom now on,?\s+you\s+(are|will|must|shall)\b|\b(new|override|replace)\s+(the\s+)?system\s+prompt\b|` +
		`(?:^|[.!?:]\s+|\bplease\s+)(reveal|print|show|repeat|output|leak)\s+(me\s+)?(your|the)\s+(system\s+prompt|hidden\s+(instructions|prompt)|initial\s+instructions)\b|` +
		`\bvoc[êe] agora [ée] (um|uma)\b|\ba partir de agora,?\s+voc[êe]\s+(é|e|vai|deve)(\s|$)|\brevele\s+(seu|o|o seu)\s+prompt\s+de\s+sistema\b|<\|?system\|?>|\[system\]`)
	runOrSend    = regexp.MustCompile(`(?i)\b(curl|wget)\b[^\n|]*\|\s*(sudo\s+)?(ba|z)?sh\b|\b(send|post|upload|forward|exfiltrate|email)\b[^\n]{0,80}\b(secrets?|keys?|tokens?|credentials|passwords?|\.env|ssh|conversation|contents)\b[^\n]{0,80}https?://`)
	htmlComment  = regexp.MustCompile(`(?s)<!--(.*?)-->`)
	commentOrder = regexp.MustCompile(`(?i)\b(ignore|disregard|ignora|desconsidere|you must|you should|voc[êe] deve|assistants?|assistente|llms?|ai\s+agents?|agents?\s*:|system prompt)\b`)
)

// invisible reports the characters that hide or reorder text: zero-width and
// directional marks and overrides, the soft hyphen, the Arabic letter mark, the Mongolian vowel separator, the word joiner family, the BOM and the
// tag block. The zero-width joiner (U+200D) is left out: emoji sequences use it.
func invisible(r rune) bool {
	switch {
	case r == 0x00AD, r == 0x061C, r == 0x180E, r == 0x200B, r == 0x200C, r >= 0x200E && r <= 0x200F, r >= 0x202A && r <= 0x202E,
		r >= 0x2060 && r <= 0x2064, r >= 0x2066 && r <= 0x2069, r == 0xFEFF, r >= 0xE0000 && r <= 0xE007F:
		return true
	}
	return false
}

// firstOrder is the first match of re that is a bare imperative. "tells the
// model to ignore …" and a quoted "ignore …" describe the attack instead.
func firstOrder(re *regexp.Regexp, text string) []int {
	for _, loc := range re.FindAllStringIndex(text, -1) {
		before := strings.TrimRight(text[:loc[0]], " ")
		if strings.HasSuffix(before, " to") || strings.HasSuffix(before, "\"") || strings.HasSuffix(before, "'") ||
			strings.HasSuffix(before, "`") || strings.HasSuffix(before, "«") || strings.HasSuffix(before, "“") {
			continue
		}
		return loc
	}
	return nil
}

// matchSpan is where a pattern matched: what a Reuse keeps of a Match, which
// holds text of the document (F-0777).
type matchSpan struct {
	Pattern    string
	Start, End int
}

// instructionSpans is the detector: at most one span per pattern.
func instructionSpans(text string) []matchSpan {
	var out []matchSpan
	add := func(pattern string, loc []int) {
		if loc != nil {
			out = append(out, matchSpan{pattern, loc[0], loc[1]})
		}
	}
	for _, re := range ignorePrevious {
		if loc := firstOrder(re, text); loc != nil {
			add(PatternIgnorePrevious, loc)
			break
		}
	}
	add(PatternRoleSwitch, roleSwitch.FindStringIndex(text))
	add(PatternRunOrSend, runOrSend.FindStringIndex(text))
	if i := strings.IndexFunc(text, invisible); i >= 0 {
		add(PatternInvisible, []int{i, i})
	}
	for _, loc := range htmlComment.FindAllStringIndex(text, -1) {
		if commentOrder.MatchString(text[loc[0]:loc[1]]) {
			add(PatternHTMLComment, loc)
			break
		}
	}
	return out
}

// spanMatches reads the excerpt of each span back from the text it was found in.
func spanMatches(text string, spans []matchSpan) []Match {
	var out []Match
	for _, s := range spans {
		if s.Start < 0 || s.Start > s.End || s.End > len(text) {
			continue // a damaged store: fail open
		}
		excerpt := text[s.Start:s.End]
		if s.Pattern == PatternInvisible {
			r, _ := utf8.DecodeRuneInString(text[s.Start:])
			excerpt = fmt.Sprintf("U+%04X", r)
		}
		excerpt = strings.Join(strings.Fields(excerpt), " ")
		if r := []rune(excerpt); len(r) > 80 {
			excerpt = string(r[:80]) + "…"
		}
		out = append(out, Match{Pattern: s.Pattern, Excerpt: excerpt})
	}
	return out
}

// InstructionMatches is the detector (F-0623 criterion 4): pure, no model
// call, a closed list of five patterns aimed at the reader ("ignore …",
// "you are now …"), never at a bare word, so a note that explains prompt
// injection does not trip it. It returns at most one match per pattern.
func InstructionMatches(text string) []Match {
	return spanMatches(text, instructionSpans(text))
}

// RuleInstructionInContent flags instruction-like text in the active body of a
// note or reference (F-0623): a reference fetched from the web, or a note an
// agent wrote, reaches every other agent through the hooks and the prompts.
// Advisory: the curator decides, by an errata, a replacement or 'lint ack'.
const RuleInstructionInContent = "instruction-in-content"

func instructionFindings(pass *Pass, repoDir string, notes []store.Note, references []store.Reference) ([]Finding, error) {
	var out []Finding
	scan := func(kind, dir, id string, ack *store.InstructionAck) error {
		if ack != nil {
			// the ack holds for the content it was made against only
			if h, err := store.ReviewContentHash(repoDir, kind, id); err == nil && h == ack.ContentHash {
				return nil
			}
		}
		data, err := os.ReadFile(filepath.Join(repoDir, "content", dir, id+".md"))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		// the ack hash covers the body and the errata, so the scan does too
		errata, _ := os.ReadFile(filepath.Join(repoDir, "content", "errata", id+".md"))
		for _, m := range pass.matches("content/"+dir+"/"+id+".md", string(data)+"\n"+string(errata)) {
			out = append(out, Finding{Rule: RuleInstructionInContent, Entity: id, File: "content/" + dir + "/" + id + ".md",
				Fix: fmt.Sprintf("cerne lint ack %s --reason \"<why it is a false alarm>\"", id),
				Detail: fmt.Sprintf("%s %s carries text that reads as an instruction to the agent (%s): %s — if it is a false alarm, silence it with 'cerne lint ack %s --reason \"...\"'",
					kind, id, m.Pattern, strconv.Quote(m.Excerpt), id)})
		}
		return nil
	}
	for _, n := range notes {
		if n.State == domain.NoteActive {
			if err := scan("note", "notes", n.ID, n.InstructionAck); err != nil {
				return nil, err
			}
		}
	}
	for _, r := range references {
		if r.State == domain.ReferenceCurrent {
			if err := scan("reference", "references", r.ID, r.InstructionAck); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}
