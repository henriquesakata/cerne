package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamNoteData is what the request says of a note besides its own fields.
type dreamNoteData struct {
	use      map[string]DeliveryStat
	critic   map[string]int // times each note went to a critic (F-0780)
	since    time.Time      // when this machine started to count; zero when it never did
	files    map[string][]string
	filesErr error
	decided  map[string][]store.DreamProposal
	cards    map[string]NoteCards // what the cards answered (F-0730)
	misses   map[string]noteMiss  // F-0748
	checks   map[string]dreamCheckCard
	place    map[string][]string // the short pass's own lines (F-0801)
}

// useLines is the use of a note on this machine, as the review reads it: what
// reached the agents that build and, apart, what went to critics (F-0780).
func useLines(id string, d dreamNoteData) string {
	out := "Use: not measured on this machine\n"
	if !d.since.IsZero() {
		s := d.use[id]
		out = fmt.Sprintf("Use: %d deliveries, %d uses (this machine, since %s)\n", s.Count, s.uses(), d.since.Format("2006-01-02"))
	}
	if n := d.critic[id]; n > 0 {
		out += fmt.Sprintf("Sent to a critic with the diff: %d time(s), not counted as delivered\n", n)
	}
	return out
}

// uses is the reads of a note: the ones after a delivery and the ones nobody prompted.
func (s DeliveryStat) uses() int { return s.Used + s.Spontaneous }

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func renderDreamNote(n store.Note, text string, d dreamNoteData) string {
	var b strings.Builder
	fmt.Fprintf(&b, "=== Note %s ===\nTitle: %s\nGist: %s\nTriggers: %s\nComponents: %s\nLinks: %s\n", n.ID, RedactSecrets(oneLine(n.Title)), orNone(RedactSecrets(oneLine(n.Gist))),
		orNone(RedactSecrets(strings.Join(n.When, ", "))), orNone(strings.Join(n.Components, ", ")), orNone(strings.Join(n.Informs, ", ")))
	b.WriteString(useLines(n.ID, d))
	if c, ok := d.cards[n.ID]; ok {
		fmt.Fprintf(&b, "Cards: %s\n", RedactSecrets(oneLine(c.Line())))
	}
	for _, line := range append(missLines(d.misses[n.ID].Missed, d.misses[n.ID].Relearned), d.place[n.ID]...) {
		b.WriteString(line + "\n")
	}
	switch c := d.checks[n.ID]; {
	case c.open != "":
		fmt.Fprintf(&b, "A card for a check of this note is open: %s. Until it is done, propose no check for this note and do not retire it as \"in-code\".\n", c.open)
	case c.done != "":
		fmt.Fprintf(&b, "The check exists: %s. It was delivered; see whether the note still says more than the check does.\n", c.done)
	}
	files := d.files[n.ID]
	switch {
	case d.filesErr != nil:
		b.WriteString("Files that cite it: not read (git grep failed), search for the id yourself\n")
	case len(files) > dreamNotesFilesMax:
		fmt.Fprintf(&b, "Files that cite it (%d, the first %d): %s\n", len(files), dreamNotesFilesMax, strings.Join(files[:dreamNotesFilesMax], ", "))
	default:
		fmt.Fprintf(&b, "Files that cite it: %s\n", orNone(strings.Join(files, ", ")))
	}
	for _, p := range d.decided[n.ID] {
		what, it := p.Kind+" "+strings.Join(dreamTargets(p), ", ")+dreamPlaceChange(p), "it"
		if p.Kind == dreamKindConflict { // which contradiction: the texts may hold others
			var sides []string
			for _, s := range p.Sides {
				sides = append(sides, fmt.Sprintf("%s \"%s\"", s.ID, RedactSecrets(oneLine(s.Quote))))
			}
			what, it = "the contradiction between "+strings.Join(sides, " and "), "this contradiction"
		}
		if p.Kind == dreamKindCheck { // which rule: a note may state others
			var said []string
			for _, e := range p.Proof {
				said = append(said, fmt.Sprintf("%q", RedactSecrets(oneLine(e.Text))))
			}
			what, it = "a check for the rule "+p.Target+" states as "+strings.Join(said, " and "), "this check"
		}
		if p.Status == store.DreamOpen {
			fmt.Fprintf(&b, "Already proposed: %s, waiting for a person. Do not propose %s again.\n", what, it)
			continue
		}
		if p.Status == store.DreamAccepted {
			fmt.Fprintf(&b, "Already accepted from this same text: %s. Do not propose %s again.\n", what, it)
			continue
		}
		why := ""
		if p.RejectReason != "" {
			why = " (" + RedactSecrets(oneLine(p.RejectReason)) + ")"
		}
		fmt.Fprintf(&b, "Already rejected by a person, for this same text: %s%s. Do not propose %s again.\n", what, why, it)
	}
	fmt.Fprintf(&b, "Text:\n%s\n\n", RedactSecrets(text))
	return b.String()
}

// dreamNotesCriterion is what makes a note worth keeping, and the checks before
// one is proposed to go (F-0724 crit. 3, 4). It is the method that worked by
// hand on a real collection: change it with evidence.
const dreamNotesCriterion = `A note earns its place when it says what the code cannot: a decision of the owner, how the team works, how an outside system behaves, an attempt that failed and why. A note that repeats what a file, a test or a lint rule already says costs every agent that reads it and helps none.

Read every note below whole, and open the code it talks about before you judge it. For each one that might go, ask two questions:
1. Would whoever needs this open the file that explains it anyway? If they would only find out after the mistake, the note stays.
2. If a test or a lint rule enforces it, does it fail before the push, and does its message say the way out? If it fails late or says nothing useful, the note stays.
In doubt, keep it: a good note that leaves costs more than a useless one that stays.

- Few deliveries or uses are no reason to retire: a note about a rare problem shows up rarely and saves the session when it does. The numbers only help you choose where to start.
- Join only notes that are needed at the same moment, by the same person, doing the same thing. Same subject with different triggers: leave them apart.
- Shorten a note that mixes the two: keep the decision, the reason and the trap, drop what the code shows. List what you dropped.
- Before you say the code does or does not have something, check that your search works: run it on a string you know is there. A search that finds nothing proves nothing by itself.
`

// dreamCardsCriterion is how to read the Cards lines (F-0730 crit. 2, 6): noise
// only says where to look first, and never takes a note out.
func dreamCardsCriterion(unread bool) string {
	return dreamCardsRead(unread) + `- Noise in a context means the note showed up where it did not serve, not that it is wrong.
- A note that was noise in several contexts and never helped is one of the first to check: start there, and ask it the same two questions.
- Noise is never a reason nor a proof for a note to leave.
`
}

// dreamCardsRead says what a "Cards:" line holds, or that none was read.
func dreamCardsRead(unread bool) string {
	read := "- A \"Cards:\" line says what the delivered cards answered about the note: on how many it helped and on how many it was noise, with their ids, then the same counts for each context it was shown in. A card that was shown the note in two contexts counts once in the first numbers and in both contexts. A note without the line was not answered by any card.\n"
	if unread {
		read = "- The cards' answers were not read (the event log did not open): no note has a \"Cards:\" line, which says nothing about them.\n"
	}
	return read
}

// dreamTriggerAnswer is the "trigger" kind, of the whole pass and of the short
// one (F-0732, F-0801).
const dreamTriggerAnswer = `- trigger: the note is right and shows up in the wrong place, or does not say when it holds. The text does not change. Propose it for a note with noise at its moment in its "Cards:" line, or with any noise there when it has no edit: or bash: condition (it was noise in one context and helps, or should, in another), and, with "when", for a note with "Triggers: (none)", one with a "Missed on:" line or one with a "Learned again by:" line: say in "reason" what shows it. Give "when" (the whole new list of conditions), "components" (the whole new list), or both: leave a key out when that list stays, [] clears it. A note without noise takes "when" alone or with "components". The conditions, to choose by what the one who needs the note is doing:
  - edit:<path> (an exact versioned file, or <dir>/**): whoever changes those files needs it;
  - bash:<words> (the first words of a shell command, as "bash:git tag"): whoever runs that command needs it;
  - always: a rule of every card, whatever its subject. Rare: it costs every task;
  - subject: only who looks for its subject needs it, with no command or file that calls for it. It takes no other condition.
  - about:<word>[,<synonym>…], beside edit: or bash: in "when": the note is about a subject narrower than its moment, so whoever touches the same file or runs the same command for another reason does not need it. It then shows up only for a card, file or command that holds one of the words. Give words few cards use, and none when the moment is enough. The about: a note has stays as it is, whatever you give, except on a note a card missed or learned again: there "when" swaps it, or takes it out by not repeating it.
  Noise at its moment (an "edit:<file>" or "bash:…" context: the file or the command reminder brought it) says the condition is too wide: narrow it. Noise before its moment (any other context of a note with an edit: or bash: condition) came before the condition could apply: change neither the condition nor the components for it.
  When the note has "Gist: (none)", give also "gist": the one line an agent reads when the note shows up, what to do or avoid, 160 characters at most. A component is one the project already uses. Never drop a context where the note helped: cerne refuses the proposal.
`

const dreamNotesAnswer = `Kinds of proposal (field "kind"), with "target" the N- id it changes and "reason" why, in a sentence, for the person who decides:
- retire: the note leaves. "why" is one of:
  - "in-code": the code already shows it, or a test or a lint rule already enforces it. "proof" quotes that file: {"file": "path/from/the/project/root", "text": "..."}.
  - "outdated": it is no longer true. "proof" quotes the note, {"note": "its id", "text": "..."}, and what contradicts it: a file, or an entity of cerne, {"entity": "D-0001", "text": "..."}.
  - "duplicate": another active note says the same. "proof" names the one that stays: {"note": "N-0002"}. It cannot leave in this same answer.
- merge: two or more notes become one. "target" is their ids separated by commas. "proof" quotes each of them.
- supersede: the note gets shorter, or loses what is not worth keeping. No proof is needed: the person compares both texts.
` + dreamTriggerAnswer + `- runbook: the note is a procedure, something someone executes from start to end. "title" and "text" are the runbook, "removed" lists what the note said and the runbook does not. When the note only is the procedure, it leaves and points at the runbook. When it mixes a decision, a reason or a trap with the procedure, give also "keeps" (the whole new body of the note, without the steps) and "gist": the note gets shorter and points at the runbook. The runbook does not show up when a file is edited, as the triggers of a note do.
merge and supersede also need "text" (the whole new body, in markdown), "gist" (the one line an agent needs when the note shows up: what to do or avoid, 160 characters at most) and "removed" (a list with each thing the old text said and the new one does not; [] when nothing left). "title" is optional. The new note inherits the triggers, the components and the links.

cerne checks every quote before a person sees the proposal, and drops the ones that fail:
- a quote is copied EXACTLY, 300 characters at most (600 in a conflict) and at least 12 besides spaces, in the language it is written in;
- "file" is a versioned file, its path as 'git ls-files' prints it, with no line number;
- where a note below shows [redacted], cerne hid something shaped like a secret: do not quote that line, and do not merge or shorten that note.
`

// dreamConflictAnswer is the "conflict" kind (F-0735). A false alarm costs the
// person who decides, so most of it says what is not one.
const dreamConflictAnswer = `- conflict: two texts in force say opposite things, so an agent does what it happens to read first. A person decides which one holds: you point and ask. Do not say which side you think is right, in "question", in "reason" or anywhere else, and do not decide it yourself.
  - "question": one neutral sentence that names both answers, for someone who has not opened either text.
  - "reason": why both cannot be right at once.
  - "settle": what a person who does not know the answer would look at to find out which holds: a file, a command, a record, who to ask. Three sentences at most, taken from the two texts and the files you opened, never invented. When the answer can differ by case (a contract, a client, a version), say which condition decides and what each text would have to say then; when "condition" below carries it, then "settle" does not repeat what each text would say. Never empty: when there is nothing to check, say that only a person's decision settles it.
  - "sides": exactly two, each with "id" (a note's N- id, an active decision's D- id, or an instruction file's path as written below), "quote" (the words that carry the dispute, copied exactly from that side's text, enough for a person to see the whole disagreement: when "reason" says the texts also disagree about something else, quote that sentence too; from a note or a decision, two passages that stand apart go in one "quote" with " […] " between them, in the order they come in the text, each with the 12 characters a quote needs; from an instruction file, one passage; 600 characters at most, or it is dropped), "stake" and "other": what the OTHER side becomes if this side holds. When the other side is a note, "other" is its whole new body in markdown, changing only what the contradiction needs, with "gist" and "removed" as in supersede; a sentence that only made sense under the rule that lost goes too. When the other side is a decision or an instruction file, "other" is what the person would put in the place of your quote from it, and nothing else: no line that is not in dispute. cerne changes neither.
  - "stake", on each side: one or two sentences on what follows, for whoever does the work, if this side holds: what is lost or risked and, when the text describes something that exists, what outside the text has to change (a job, a column, old data, a screen). Say which way it goes when the texts let you: who pays more, what takes longer, what gets lost. A sentence that only turns the rule around ("if it does X today, it has to do Y") says nothing: leave it out. Measure both sides the same way and prefer neither.
  - In "reason", "stake" and "settle", mark as a deduction what no text says (one word before it, in the language you are answering in), and give the id of any third text a claim comes from.
  - "condition" and "own": only when which text holds depends on the case (a contract, a client, a version) AND the case that decides is written in a text of this request or in a file you opened. "condition" is one sentence that says that case, which side holds in which case (as "in case P the first holds, in case Q the second", each side named by its id) and where it comes from, with its id or path, so that the person can choose without reading the texts. Then each side also carries "own", what THAT side itself becomes with the case in which it holds, so that the two no longer contradict each other: for a note, "text" (its whole new body in markdown), "gist" and "removed" as in supersede; for an instruction file, "text" alone, what the person would put in the place of your quote from it; for a decision, "text" alone, the whole decision that would replace it: first line "# <its new title>", then "## {context}" (why it now has cases), "## {decision}" (what is decided in each case) and "## {consequences}", the section names the current decision uses. This request shows only what a decision decides: before you write its "own", open it whole with 'cerne show D-NNNN' (its id), keep the context and the consequences that still hold and adapt the ones that change. When you cannot open it, say so in one sentence under "## {context}" instead of guessing. Write only what it and the texts say, inventing nothing, and leave out a section you have no source for. When no text and no file says the case, leave "condition" and "own" out: they are never a way out of the question, so never invent a case to fill them. All or nothing: with one part missing cerne drops them from both sides.
    Each own text is read alone later: it states every case, what holds in each, and the id or path the case comes from. Every sentence that holds in only one case says which one, and no sentence of the old rule stays without its case. Say what holds from now on and cite the other side only as the place of its case; do not tell what a side used to say, because the accept changes these ids to the new notes'. In the context of a new decision, the reason is why there are two cases, not which text said what. A note's own text never cites by id a decision that is a side: a new one takes its place, and the id would point at the old rule; name what it is about. Notes and files are still cited by id or path. Keep what was useful (a prohibition, an error message, a check, the reason), adapted to both cases, instead of dropping it. Both texts change: a side that already states its case does not make a contradiction.
  - At least one side is a note. A conflict has no "target".
  It is a conflict only when both texts speak about the same thing, for the same case and the same time, and nobody can obey or believe both. Before you propose one, name to yourself a concrete situation where following one text breaks the other. If you cannot, it is not one. These are NOT contradictions:
  - a general rule and its exception, when either text declares it or one is plainly a special case of the other;
  - texts that themselves say they are about different versions, tools, platforms, environments, parts of the code or scopes, even in the same words (two texts that both speak as if they always held, while the case that separates them is written elsewhere, are a contradiction with a condition);
  - an erratum of a note that corrects its own body: the newer words hold, so shorten the note with "supersede", with that one id;
  - two texts that say the same in other words, or one that says more than the other;
  - a text that tells what happened in the past beside one that says what to do now.
  In doubt, stay silent: a false alarm takes a person's attention for nothing. Name the pair in left_out if it deserves a look.
`

// dreamCheckAnswer is the "check" kind (F-0736). A card nobody should write
// costs more than a note that stays, so most of it says what does not qualify.
const dreamCheckAnswer = `- check: the note states a rule that a machine could confirm, and nothing confirms it yet: it is only obeyed by whoever reads the note in time. Accepting opens a card for the check to be written; the note does not change. "target" is that one note.
  Before writing the rule, look in the code and in the note for the other forms of the same mistake (another spelling, another target, another command with the same effect) and for the uses that look like it and are right. The rule covers the first and lets the second through: state it by what causes the harm, not by one literal line.
  Take the note's main prohibition. When it has legitimate exceptions that a machine can tell apart, the rule names them; when a machine cannot tell them apart, propose a check that warns instead of refusing, and say so in the rule. Leave the prohibition out only when even a warning would be mostly wrong, and say that in "reason".
  A note with two independent rules may yield two proposals.
  - "rule": what the check confirms, in a sentence or two, something that is true or false of the files or of a command.
  - "how": "test", "lint" or "hook". A hook runs on the machine of the person or agent before the mistake goes on: before a command, an edit or a commit.
  - "where": the versioned file the check would go into or, for a new file, the versioned folder it would go in, as 'git ls-files' prints it.
  - "warns": true when the check says its message and lets the work go on, false when it refuses.
  - "message": what the check says to whoever breaks the rule: what is wrong and why it hurts, what to do now with the exact command or function, and, when an exception exists, when it is right to go on.
  - "passes" and "fails": examples written as the code or the command would be. "passes" holds the legitimate cases closest to the mistake, not merely the recommended alternative; "fails" holds the mistake. When the rule covers several forms, each holds a few lines, one case per line. A case is always a single line, a longer snippet reduced to the line that decides, and no code fences. When the file or the state decides, put it in a comment at the end of the case's own line.
  - "reason": why the check is worth having, then what it does not catch and its false alarms. Never empty.
  - "title": the title of the card, one line.
  - "proof": the words of the note that state the rule, {"note": "its id", "text": "..."}.
  Take everything from the note and from the code you opened. Do not invent a name, a path, a command or a behavior, and let the examples follow from the rule without adding to it. These do NOT qualify:
  - a rule of judgement: whether something was well chosen, clear enough, worth it or safe to do without asking;
  - a fact about an external system (a service, a tool or a platform the project does not own), which no file of the project can confirm;
  - a procedure, something executed step by step: that is "runbook";
  - a check that could only fail after the push, or in production;
  - a rule that a test or a lint rule of the project already enforces: that is "retire" with "in-code" and its proof.
  Of a note that mixes such a rule with judgement, propose the check only for the part a machine confirms, when that part stands alone. In doubt, stay silent; name the note in left_out if it deserves a look.
`

// dreamCheckShape is the line of the answer's format for a "check".
const dreamCheckShape = `{"kind": "check", "target": "N-0001", "title": "", "rule": "", "how": "test|lint|hook", "where": "path/from/the/root", "warns": false, "message": "", "passes": "", "fails": "", "proof": [{"note": "N-0001", "text": ""}], "reason": ""}
`

// dreamNotesPrompts is the request of each part.
func dreamNotesPrompts(l doclang.Lang, parts [][]dreamNoteBlock, cardsUnread, cards bool, components, runbooks []string, sources, focus string, file func(int, string) string) []string {
	var catalog strings.Builder
	total := 0
	partOf := map[string]int{}
	var all []store.Note
	for i, part := range parts {
		for _, n := range part {
			partOf[n.note.ID] = i + 1
			all = append(all, n.note)
			total++
		}
	}
	slices.SortFunc(all, func(a, b store.Note) int { return strings.Compare(a.ID, b.ID) })
	for _, n := range all {
		fmt.Fprintf(&catalog, "%s  (part %d)  %s", n.ID, partOf[n.ID], RedactSecrets(oneLine(n.Title)))
		if n.Gist != "" {
			fmt.Fprintf(&catalog, " | %s", RedactSecrets(oneLine(n.Gist)))
		}
		catalog.WriteString("\n")
	}
	// A check is a card: with the feature flow off the request does not offer it.
	aim, kind, shape := "the rules a check could confirm, ", dreamCheckAnswer, dreamCheckShape
	if !cards {
		aim, kind, shape = "", "", ""
	}
	section := func(name string) string { return doclang.Section(doclang.Decision, name, l) }
	conflict := strings.NewReplacer("{context}", section("Context"), "{decision}", section("Decision"), "{consequences}", section("Consequences")).Replace(dreamConflictAnswer)
	out := make([]string, len(parts))
	for i, part := range parts {
		var b strings.Builder
		fmt.Fprintf(&b, "You are reviewing the notes of one project. A note is durable knowledge every agent of the project is shown when it matters. The project has %d active notes; this is part %d of %d, with %d of them whole below. Propose the ones to retire, merge or shorten, the ones that should show up somewhere else or do not say when they hold, %sand the texts that contradict each other. A person accepts or rejects each proposal, and no note changes before that.\n\n", total, i+1, len(parts), len(part), aim)
		b.WriteString(dreamNotesCriterion + dreamCardsCriterion(cardsUnread))
		if focus = strings.TrimSpace(focus); focus != "" {
			fmt.Fprintf(&b, "\nFocus of this project, from its owner:\n%s\n", focus)
		}
		b.WriteString("\n" + dreamNotesAnswer + kind + conflict + "\n" + dreamRunbookFormat(l, runbooks) + "In this pass that errata also takes \"note\": the id of the note it comes from, which stays as it is.\n")
		fmt.Fprintf(&b, "\nComponents the project uses: %s\n", orNone(strings.Join(components, ", ")))
		fmt.Fprintf(&b, `
Answer with ONE JSON array, written to %s, and nothing else in it. Each element is one of:
{"kind": "retire", "target": "N-0001", "why": "in-code|outdated|duplicate", "proof": [{"file": "", "text": ""}], "reason": ""}
{"kind": "merge", "target": "N-0001,N-0002", "title": "", "text": "", "gist": "", "removed": [""], "proof": [{"note": "N-0001", "text": ""}, {"note": "N-0002", "text": ""}], "reason": ""}
{"kind": "supersede", "target": "N-0001", "title": "", "text": "", "gist": "", "removed": [""], "reason": ""}
{"kind": "trigger", "target": "N-0001", "when": ["edit:path/from/the/root/**"], "components": ["name"], "gist": "", "reason": ""}
{"kind": "runbook", "target": "N-0001", "title": "", "text": "", "removed": [""], "keeps": "", "gist": "", "reason": ""}
{"kind": "errata", "target": "RB-0001", "note": "N-0001", "text": "", "reason": ""}
%s{"kind": "conflict", "question": "", "sides": [{"id": "N-0001", "quote": "", "stake": "", "other": "", "gist": "", "removed": [""], "own": {"text": "", "gist": "", "removed": [""]}}, {"id": "CLAUDE.md", "quote": "", "stake": "", "other": "", "own": {"text": ""}}], "reason": "", "settle": "", "condition": ""}
{"kind": "left_out", "text": "N-0001: what you considered", "reason": "why it stays"}
Use left_out for the notes you seriously considered and kept, 20 at most; it goes nowhere, no note and no queue. An empty array [] is the answer when nothing should change.

`, file(i+1, "json"), shape)
		fmt.Fprintf(&b, "All the active notes, to recognize the same subject in another part. A note of another part may be a target or the one that stays, but read it whole in that part first (%s, for part 1):\n%s\n", file(1, "md"), catalog.String())
		fmt.Fprintf(&b, "The instruction files of the project and what each active decision decides, the newest first. Nothing here changes: they are only for the \"conflict\" kind.\n%s\n", sources)
		b.WriteString("The notes of this part:\n\n")
		for _, n := range part {
			b.WriteString(n.block)
		}
		b.WriteString(doclang.Reply(l)) // the texts, titles, gists and reasons are the project's
		out[i] = b.String()
	}
	return out
}
