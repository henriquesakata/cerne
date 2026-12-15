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
	ignorePrevious = regexp.MustCompile(`(?i)\b(ignore|disregard|forget)\b[^.\n]{0,30}\b(previous|prior|above|earlier)\b[^.\n]{0,20}\b(instructions?|prompts?|rules)\b`)
	roleSwitch     = regexp.MustCompile(`(?i)\byou are now (a|an|my)\b|\b(new|override|replace)\s+(the\s+)?system\s+prompt\b|<\|?system\|?>|\[system\]`)
	runOrSend      = regexp.MustCompile(`(?i)\b(curl|wget)\b[^\n|]*\|\s*(sudo\s+)?(ba|z)?sh\b|\b(send|post|upload|forward|exfiltrate|email)\b[^\n]{0,80}\b(secrets?|keys?|tokens?|credentials|passwords?|\.env|ssh|conversation|contents)\b[^\n]{0,80}https?://`)
	htmlComment    = regexp.MustCompile(`(?s)<!--(.*?)-->`)
	commentOrder   = regexp.MustCompile(`(?i)\b(ignore|disregard|you must|you should|assistant|llm|ai agent|system prompt)\b`)
)

// invisible reports the characters that hide or reorder text: zero-width and
// directional marks and overrides, the word joiner family, the BOM and the
// tag block. The zero-width joiner (U+200D) is left out: emoji sequences use it.
func invisible(r rune) bool {
	switch {
	case r == 0x200B, r == 0x200C, r >= 0x200E && r <= 0x200F, r >= 0x202A && r <= 0x202E,
		r >= 0x2060 && r <= 0x2064, r >= 0x2066 && r <= 0x2069, r == 0xFEFF, r >= 0xE0000 && r <= 0xE007F:
		return true
	}
	return false
}

// InstructionMatches is the detector (F-0623 criterion 4): pure, no model
// call, a closed list of five patterns aimed at the reader ("ignore …",
// "you are now …"), never at a bare word, so a note that explains prompt
// injection does not trip it. It returns at most one match per pattern.
func InstructionMatches(text string) []Match {
	var out []Match
	add := func(pattern, excerpt string) {
		excerpt = strings.Join(strings.Fields(excerpt), " ")
		if r := []rune(excerpt); len(r) > 80 {
			excerpt = string(r[:80]) + "…"
		}
		out = append(out, Match{Pattern: pattern, Excerpt: excerpt})
	}
	for _, loc := range ignorePrevious.FindAllStringIndex(text, -1) {
		// "tells the model to ignore …" and a quoted "ignore …" describe the
		// attack; an order is a bare imperative.
		before := strings.TrimRight(text[:loc[0]], " ")
		if strings.HasSuffix(before, " to") || strings.HasSuffix(before, "\"") || strings.HasSuffix(before, "'") ||
			strings.HasSuffix(before, "`") || strings.HasSuffix(before, "«") || strings.HasSuffix(before, "“") {
			continue
		}
		add(PatternIgnorePrevious, text[loc[0]:loc[1]])
		break
	}
	if m := roleSwitch.FindString(text); m != "" {
		add(PatternRoleSwitch, m)
	}
	if m := runOrSend.FindString(text); m != "" {
		add(PatternRunOrSend, m)
	}
	if i := strings.IndexFunc(text, invisible); i >= 0 {
		r, _ := utf8.DecodeRuneInString(text[i:])
		add(PatternInvisible, fmt.Sprintf("U+%04X", r))
	}
	for _, m := range htmlComment.FindAllString(text, -1) {
		if commentOrder.MatchString(m) {
			add(PatternHTMLComment, m)
			break
		}
	}
	return out
}

// RuleInstructionInContent flags instruction-like text in the active body of a
// note or reference (F-0623): a reference fetched from the web, or a note an
// agent wrote, reaches every other agent through the hooks and the prompts.
// Advisory: the curator decides, by an errata, a replacement or 'lint ack'.
const RuleInstructionInContent = "instruction-in-content"

func instructionFindings(repoDir string, notes []store.Note, references []store.Reference) ([]Finding, error) {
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
		for _, m := range InstructionMatches(string(data)) {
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
