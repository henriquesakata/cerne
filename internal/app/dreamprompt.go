package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

const dreamPassFile = "dream-pass.json"

// SaveDreamPass keeps the pass in the project's cache between cerne dream and
// its --ingest, which checks every excerpt against these digests.
func SaveDreamPass(cacheDir string, pass DreamPass) error {
	data, err := json.Marshal(pass)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(cacheDir, dreamPassFile), data, 0o600)
}

// LoadDreamPass reads the pass SaveDreamPass kept.
func LoadDreamPass(cacheDir string) (DreamPass, error) {
	data, err := os.ReadFile(filepath.Join(cacheDir, dreamPassFile))
	if errors.Is(err, fs.ErrNotExist) {
		return DreamPass{}, ErrNoDreamPass
	}
	if err != nil {
		return DreamPass{}, err
	}
	var pass DreamPass
	if err := json.Unmarshal(data, &pass); err != nil {
		return DreamPass{}, fmt.Errorf("%s: %w", dreamPassFile, err)
	}
	return pass, nil
}

// dreamInstructionBudget caps the instruction files in the prompt, in characters.
const dreamInstructionBudget = 40000

// dreamCatalogMax caps the active notes the prompt lists.
const dreamCatalogMax = 300

// BuildDreamPrompt is the prompt for the host agent or the provider: the
// rules of a proposal, the project's focus, the instruction files (once, for
// the instruction that the sessions contradict), the active notes a proposal
// may target, the format of the answer and, last, one digest per session.
// Everything it quotes from the sessions was redacted when the pass was built;
// the instruction files are redacted here.
func BuildDreamPrompt(l doclang.Lang, pass DreamPass, instr []lint.InstructionFile, notes []store.Note, focus, answerPath string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are reviewing the last %d days of work on one project: %d sessions, %d with something to read below.\n", pass.Days, pass.Read, len(pass.Sessions))
	b.WriteString("Find what REPEATS across sessions, and propose changes to the project's notes. A note is durable knowledge every agent of the project is shown when it matters.\n\n")
	b.WriteString("How to work: analyze each session on its own (one subagent per session, when your harness has subagents), then join the analyses and propose only a pattern that shows up in at least 3 sessions. What happened in one session is noise: leave it out.\n\n")
	b.WriteString("Kinds of proposal (field \"kind\"):\n")
	b.WriteString("- new: a note that does not exist yet. Give a \"title\" and the note's \"text\".\n")
	b.WriteString("- errata: the note in \"target\" (an N- id from the list below) is right but incomplete; \"text\" is the addition.\n")
	b.WriteString("- supersede: the note in \"target\" is contradicted by the sessions; \"text\" is the whole corrected body, with an optional \"title\".\n")
	b.WriteString("- merge: two or more notes say one thing; \"target\" is their ids separated by commas, \"text\" the one body.\n")
	b.WriteString("- retire: the note in \"target\" is no longer true; \"text\" says why.\n")
	b.WriteString("- runbook: a sequence of steps that someone runs from start to end, seen in at least 3 sources. Give a \"title\" and the runbook as \"text\"; no \"target\"; the scope is \"project\".\n")
	b.WriteString("- instruction: a line of an instruction file below that the sessions contradict (an outdated command, for one). \"target\" is the file's path, \"line\" the line copied EXACTLY as it is in the file, \"text\" the line that replaces it, on one line.\n\n")
	b.WriteString("A merged PR's review comments below, with an id like pr:12, are a source like a session: a pattern in 2 PRs and 1 session is a pattern in 3 sources. Cite a PR as a session, with its id. A delivered card below, with an id like card:F-0012, is a card whose result and delivery were read: its learnings and what it went through. It counts as one source, like a session or a PR: a pattern in 2 cards and 1 session is a pattern in 3 sources. Cite a card as a session, with its id; the same rules hold (a literal excerpt, 3 sources at least, the scope). A session marked with a machine id ran on another machine and counts like any other: cite it with its session id.\n\nScope (field \"scope\", required): ask of each proposal whether it would stay true and useful to another person on another machine. If yes, \"project\". If it is a preference of whoever worked in these sessions (style, the language of the answers, a favorite tool), \"personal\": it never leaves this machine. Only kind \"new\" can be personal.\n\n")
	b.WriteString(dreamRunbookFormat(l, pass.Runbooks) + "This erratum takes the excerpts and the scope of any proposal.\n\n")
	if focus = strings.TrimSpace(focus); focus != "" {
		fmt.Fprintf(&b, "Focus of this project, from its owner:\n%s\n\n", focus)
	}

	b.WriteString("Instruction files of the project (read them to find an instruction the sessions contradict):\n")
	left := dreamInstructionBudget
	hasFile := false
	for _, f := range instr {
		if f.Symlink || strings.TrimSpace(f.Text) == "" || left <= 0 {
			continue
		}
		text := RedactSecrets(f.Text)
		if r := []rune(text); len(r) > left {
			text = string(r[:left]) + "\n[cut]"
		}
		left -= len([]rune(text))
		hasFile = true
		fmt.Fprintf(&b, "=== %s ===\n%s\n", f.Path, strings.TrimRight(text, "\n"))
	}
	if !hasFile {
		b.WriteString("(none)\n")
	}

	b.WriteString("\nActive notes (the only valid targets for errata, supersede, merge and retire):\n")
	listed := 0
	for _, n := range notes {
		if n.State != domain.NoteActive || listed >= dreamCatalogMax {
			continue
		}
		listed++
		fmt.Fprintf(&b, "%s  %s\n", n.ID, n.Title)
	}
	if listed == 0 {
		b.WriteString("(none)\n")
	}
	if len(pass.Components) > 0 && slices.ContainsFunc(pass.Sessions, DreamSession.isCard) { // a new note names its own (F-0698 crit. 10)
		fmt.Fprintf(&b, "\nComponents the project uses: %s\nIn a proposal of kind \"new\", \"components\" lists those of them the note is about (the subject of the lesson, not of the cards it came from); [] when none fits. A name not in this list is dropped.\n", strings.Join(pass.Components, ", "))
	}

	fmt.Fprintf(&b, `
Answer with ONE JSON array, written to %s, and nothing else in it. Each element:
{"kind": "new|errata|supersede|merge|retire|runbook|instruction", "scope": "project|personal", "title": "", "target": "", "line": "", "text": "", "reason": "why, in a sentence", "components": [],
 "excerpts": [{"session": "a session id", "text": "copied EXACTLY from that session's digest below, 300 characters at most"}]}
Give one excerpt for EACH session where the pattern showed up: a session counts only through an excerpt that is literally in its digest, and every excerpt is shown to the person. An excerpt that is not literally in the digest of the session it names, a pattern proved in fewer than 3 sessions, or a missing scope drops the proposal. An empty array [] is the answer only when you saw nothing. An excerpt is a quote: keep it in the language of the session, never translated.
Every pattern you saw must end in the answer, so the person knows it was seen: as a proposal when it shows up in 3 sessions or more, or else as an element {"kind": "left_out", "text": "what you saw", "reason": "why it is not a proposal: in 1 session, a one-off request..."}, the ones closest to a proposal first, 20 at most. Look at both scopes before you answer: what any person of the project needs, and what the person who worked prefers (the language of the answers, how big a change should be). A left_out element needs no scope, excerpt or other field, and goes nowhere: no note, no queue.

`, answerPath)
	writeDreamRecurrence(&b, pass)
	for _, s := range pass.Sessions {
		if s.isCard() {
			if s.Date.IsZero() {
				fmt.Fprintf(&b, "=== Delivered card %s ===\n%s\n", s.ID, s.Text)
			} else {
				fmt.Fprintf(&b, "=== Delivered card %s (completed %s) ===\n%s\n", s.ID, s.Date.Format("2006-01-02"), s.Text)
			}
			continue
		}
		if strings.HasPrefix(s.ID, "pr:") {
			fmt.Fprintf(&b, "=== Review comments of merged PR %s ===\n%s\n", s.ID, s.Text)
			continue
		}
		if s.Machine != "" {
			fmt.Fprintf(&b, "=== Session %s (machine %s) ===\n%s\n", s.ID, s.Machine, s.Text)
			continue
		}
		fmt.Fprintf(&b, "=== Session %s ===\n%s\n", s.ID, s.Text)
	}
	b.WriteString(doclang.Reply(l)) // the titles, texts and reasons are the project's notes (F-0447)
	return b.String()
}

// dreamRecurrenceCards caps the cards a repeated term names in the prompt.
const dreamRecurrenceCards = 8

// writeDreamRecurrence writes, when the pass has delivered cards, what repeats
// across them (dreamRecurrence) and how to work from it (F-0698 crit. 10): a
// prompt of hundreds of digests is not read one by one, so cerne counts the
// repetition and the model judges what it means.
func writeDreamRecurrence(b *strings.Builder, pass DreamPass) {
	if !slices.ContainsFunc(pass.Sessions, DreamSession.isCard) {
		return
	}
	b.WriteString("\nRepeated across delivered cards (counted by cerne over the card digests below: a term in backticks that 3 cards or more cite, the ones repeating most in the last 30 days first; the cards are listed newest first):\n")
	terms := dreamRecurrence(pass.Sessions, pass.Until)
	if len(terms) == 0 {
		b.WriteString("(none)\n")
	}
	for _, t := range terms {
		ids := t.Cards
		more := ""
		if len(ids) > dreamRecurrenceCards {
			ids, more = ids[:dreamRecurrenceCards], fmt.Sprintf(" and %d more", len(t.Cards)-dreamRecurrenceCards)
		}
		fmt.Fprintf(b, "- `%s`: %d cards (%s%s), %d in the last 30 days\n", t.Term, len(t.Cards), cardSource+strings.Join(ids, ", "+cardSource), more, t.Recent)
	}
	b.WriteString("Start from this list: for each term, read the cards that cite it and decide whether they share one failure or one lesson. When an active note already covers a failure that still repeats, the note is not enough: propose kind \"errata\" (or \"supersede\") on that note, quoting the newest cards, instead of a new note. Order your proposals by how recent and how many their sources are: a pattern of the last weeks comes before an old one.\n\n")
}
