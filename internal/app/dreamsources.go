package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// writeDreamInstructions writes the instruction files under
// dreamInstructionBudget, redacted, and returns what is left of it, the files
// written (the last one maybe cut) and the ones that did not fit at all.
func writeDreamInstructions(b *strings.Builder, instr []lint.InstructionFile) (left int, shown, out []string) {
	left = dreamInstructionBudget
	for _, f := range instr {
		if f.Symlink || strings.TrimSpace(f.Text) == "" {
			continue
		}
		if left <= 0 {
			out = append(out, f.Path)
			continue
		}
		text := RedactSecrets(f.Text)
		if r := []rune(text); len(r) > left {
			text = string(r[:left]) + "\n[cut]"
		}
		left -= len([]rune(text))
		shown = append(shown, f.Path)
		fmt.Fprintf(b, "=== %s ===\n%s\n", f.Path, strings.TrimRight(text, "\n"))
	}
	return left, shown, out
}

// dreamDecisionText is what an active decision decides, in either language,
// with its errata, which may correct it; false when it is not in force or says
// nothing there.
func dreamDecisionText(repoDir, id string) (string, bool) {
	d, err := store.LoadDecision(repoDir, id)
	if err != nil || d.State != domain.DecisionActive {
		return "", false
	}
	doc, err := os.ReadFile(filepath.Join(repoDir, "content", dreamEntityDirs["D"], id+".md"))
	if err != nil {
		return "", false
	}
	text, _ := decisionSection(string(doc))
	if errata, _ := store.LoadErrata(repoDir, id); text != "" && errata != "" {
		text += "\n\n" + withoutFrontmatter(errata)
	}
	return text, text != ""
}

// decisionSection is what doc says under its Decision heading, in either
// language and outside code blocks; found is false when it has none.
func decisionSection(doc string) (text string, found bool) {
	var out []string
	in := false
	var fence doccheck.Fence
	for _, l := range strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n") {
		fenced := fence.Line(l) // a "# " in a code block is not a heading
		if h, ok := strings.CutPrefix(l, "## "); !fenced && (ok || strings.HasPrefix(l, "# ")) {
			in = slices.ContainsFunc([]doclang.Lang{doclang.PT, doclang.EN}, func(lang doclang.Lang) bool {
				return strings.TrimSpace(h) == doclang.Section(doclang.Decision, "Decision", lang)
			})
			found = found || in
			continue
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n")), found
}

// dreamNotesSources is the instruction files and the decisions of the request
// of the pass over the notes, under one budget, the newest decision first. It
// also returns the files shown: the only ones a "conflict" may quote.
func dreamNotesSources(repoDir string, instr []lint.InstructionFile) (string, []string, error) {
	var b strings.Builder
	left, shown, out := writeDreamInstructions(&b, instr)
	all, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return "", nil, err
	}
	slices.SortStableFunc(all, func(a, b store.Decision) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	var silent []string // active, with nothing this request can read
	for _, d := range all {
		text, ok := dreamDecisionText(repoDir, d.ID)
		if !ok {
			if d.State == domain.DecisionActive {
				silent = append(silent, d.ID)
			}
			continue
		}
		text = RedactSecrets(text)
		if n := len([]rune(text)); n <= left {
			left -= n
			fmt.Fprintf(&b, "=== Decision %s: %s ===\n%s\n", d.ID, RedactSecrets(oneLine(d.Title)), text)
		} else {
			out = append(out, d.ID)
		}
	}
	if b.Len() == 0 {
		b.WriteString("(none)\n")
	}
	if len(out) > 0 {
		fmt.Fprintf(&b, "Left out for size, not shown: %s\n", strings.Join(out, ", "))
	}
	if len(silent) > 0 {
		fmt.Fprintf(&b, "No Decision section, not shown: %s\n", strings.Join(silent, ", "))
	}
	return b.String(), shown, nil
}
