package cost

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
)

// Gauntlet roles by transcript (F-0396): a critic or judge usually runs as a
// general-purpose subagent, so its agentType says nothing; what it read and
// what it answered does.
var (
	// fenceRe is the start fence of the diff in a Gauntlet artifact, alone on
	// its line (a `cat -n` number prefix allowed): source code quoting the
	// fence sits inside quotes and is no diff. TestFenceMatchesTheArtifact pins
	// it to gauntlet.Assemble.
	fenceRe = regexp.MustCompile(`(?m)^[ \t]*(?:\d+[→\t])?=== DIFF \((?:início|start)\) ===[ \t]*$`)
	// critRe is the criteria fence of the same package: the diff fence alone
	// also shows in a pasted diff or a quoted example, and would make a
	// builder a critic for good (F-0396).
	critRe = regexp.MustCompile(`(?m)^[ \t]*(?:\d+[→\t])?=== (?:CRITÉRIOS \(início\)|CRITERIA \(start\)) ===[ \t]*$`)
	// askedA and askedB: the first message asks for the verdict line when it
	// spells out both letters ("VEREDITO: A|B|EMPATE" in a brief is no ask).
	askedA = regexp.MustCompile("(?:VEREDITO|VERDICT):[ \\t]*[*_`]*A(?:[^|\\w]|$)")
	askedB = regexp.MustCompile("(?:VEREDITO|VERDICT):[ \\t]*[*_`]*B(?:[^|\\w]|$)")

	// idRe is a feature-family id (F-, E-, T-, B-) cited in prose (F-0411, B-0021).
	// fenceBlockRe is a ``` block, to its end when never closed: a diff or
	// bundle the prompt embeds names features that are no citation.
	fenceBlockRe = regexp.MustCompile("(?s)```.*?(?:```|$)")
	idRe         = regexp.MustCompile(`\b` + domain.FeatureIDPrefix() + `-\d{4}\b`)

	// commitCmdRe is a `git commit` anywhere in a Bash command, `-C dir` or
	// `-c k=v` before it allowed (the shape of activity.go's testCmdRe, F-0601).
	commitCmdRe = regexp.MustCompile(`(?:^|[\s;&|(]|-c\s+["'])git(?:\s+-[Cc]\s+\S+)*\s+commit(?:\s|$)`)

	userKey    = []byte(`"type":"user"`)
	textKey    = []byte(`"type":"text"`)
	toolUseKey = []byte(`"tool_use"`)
	diffKey    = []byte(`DIFF (`)
)

// roleScan reads one subagent transcript line by line, in the pass its
// fileScan makes, and keeps only what classifyRole needs: no line is kept but
// the last reply's, and that one only until settle. The fields are exported
// for the scan cache (B-0184).
type roleScan struct {
	SeenFirst     bool
	Asked, Fenced bool
	Committed     bool     // a Bash call ran `git commit` (F-0601)
	Verdict       bool     // the last reply ends in the verdict line
	lastReply     []byte   // the last assistant line holding a text block, not yet settled
	Cited         []string // the feature ids (F-/T-) the first message cites, sorted (F-0411)
}

// settle turns the pending last reply into Verdict.
func (s *roleScan) settle() {
	if s.lastReply == nil {
		return
	}
	var l authorLine
	s.Verdict = false
	if json.Unmarshal(s.lastReply, &l) == nil {
		_, s.Verdict = gauntlet.VerdictLine(strings.Join(blockTexts(l.Message.Content, false), "\n"))
	}
	s.lastReply = nil
}

func (s *roleScan) feed(line []byte) {
	switch {
	case bytes.Contains(line, userKey):
		first := !s.SeenFirst
		s.SeenFirst = true
		if !first && !(bytes.Contains(line, toolResultKey) && bytes.Contains(line, diffKey)) {
			return
		}
		var l authorLine
		if json.Unmarshal(line, &l) != nil {
			return
		}
		for _, b := range blockTexts(l.Message.Content, !first) {
			s.Fenced = s.Fenced || fenceRe.MatchString(b) && critRe.MatchString(b)
			s.Asked = s.Asked || first && askedA.MatchString(b) && askedB.MatchString(b)
			if first {
				s.Cited = append(s.Cited, idRe.FindAllString(domain.WithoutBaseIDs(fenceBlockRe.ReplaceAllString(b, "")), -1)...)
			}
		}
	case bytes.Contains(line, assistantKey):
		if bytes.Contains(line, textKey) {
			s.lastReply = line
		}
		if !s.Committed && bytes.Contains(line, toolUseKey) {
			s.Committed = commits(line)
		}
	}
}

// classifyRole is the subagent's role by its transcript: "judge" when its last
// reply ends in the verdict line or its first message asked for it; "critic"
// when its agentType is code-reviewer or the diff fence reached it, in the
// first message or in a tool result; both signals, judge; else "". A dev subagent is never either.
func (s *roleScan) classifyRole(kind string) string {
	if kind == "dev" {
		return "" // a builder, whatever it read or quoted: the one precedence roleOf and the backfill share
	}
	s.settle()
	switch {
	case s.Asked || s.Verdict:
		return "judge"
	case kind == "code-reviewer" || s.Fenced:
		return "critic"
	}
	return ""
}

// blockTexts is the text of a message's content: a string, or the text blocks
// of a list — with results, the tool_result blocks' text instead.
func blockTexts(raw json.RawMessage, results bool) []string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []string{s}
	}
	var blocks []struct {
		Type    string          `json:"type"`
		Text    string          `json:"text"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	var out []string
	for _, b := range blocks {
		switch {
		case b.Type == "text" && !results:
			out = append(out, b.Text)
		case b.Type == "tool_result" && results:
			out = append(out, blockTexts(b.Content, false)...)
		}
	}
	return out
}

// citedIDs is the ids the first message cites, sorted, once each.
func (s *roleScan) citedIDs() []string {
	slices.Sort(s.Cited)
	s.Cited = slices.Compact(s.Cited)
	return s.Cited
}

// commits reports whether an assistant line holds a Bash call running git
// commit. Only each Bash call's command is decoded: a Write's content never is.
func commits(line []byte) bool {
	var l struct {
		Message struct {
			Content []struct {
				Name  string `json:"name"`
				Input struct {
					Command string `json:"command"`
				} `json:"input"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &l) != nil {
		return false
	}
	for _, b := range l.Message.Content {
		if b.Name == "Bash" && commitCmdRe.MatchString(b.Input.Command) {
			return true
		}
	}
	return false
}
