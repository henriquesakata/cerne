package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// DreamSession is one session of the pass: its id and its digest as text,
// already redacted (F-0618).
type DreamSession struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// URL and Links are set on a merged PR's summary (id "pr:<n>", F-0632):
	// the PR's link and, for each comment line of Text, the comment's link.
	URL   string      `json:"url,omitempty"`
	Links []DreamLink `json:"links,omitempty"`
	// Date is when the session was written. Machine and RanBy are set on a
	// digest another machine shared (F-0633): the machine's anonymous id and
	// the actor that ran the pass that shared it. A local session has neither.
	Date    time.Time `json:"date,omitzero"`
	Machine string    `json:"machine,omitempty"`
	RanBy   string    `json:"ran_by,omitempty"`
}

// DreamLink is one line of a PR's summary and the comment it came from.
type DreamLink struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

// DreamPass is what one pass read: the window, how many sessions the project
// had in it and the digests of the ones with something to say.
type DreamPass struct {
	DreamCarrier
	Days     int            `json:"days"`
	Since    time.Time      `json:"since"`
	Until    time.Time      `json:"until"`
	Read     int            `json:"read"`
	Sessions []DreamSession `json:"sessions"`
	// The merged PRs of the window (F-0632): how many had their comments read,
	// how many the forge left out, and why (the first reason, or why none was asked).
	PRs        int    `json:"prs,omitempty"`
	PRsLeftOut int    `json:"prs_left_out,omitempty"`
	PRsWhy     string `json:"prs_why,omitempty"`
	// The delivered cards of the window (F-0698): how many were read, how many
	// had something to say, and the components the project uses, which a new
	// note may take.
	Cards         int      `json:"cards,omitempty"`
	CardsWithText int      `json:"cards_with_text,omitempty"`
	Components    []string `json:"components,omitempty"`
	// Runbooks is the active runbooks as the request lists them (F-0734).
	Runbooks []string `json:"-"`
	// The digests other machines shared (F-0633): how many were read, how many
	// were left out (unreadable or over the size cap) and why.
	Remote        int    `json:"remote,omitempty"`
	RemoteLeftOut int    `json:"remote_left_out,omitempty"`
	RemoteWhy     string `json:"remote_why,omitempty"`
}

// dreamSlug is the folder name Claude Code gives the project's main checkout
// under projects/ (the rule HarvestMemoryDir uses).
func dreamSlug(projDir string) string {
	return nonAlnum.ReplaceAllString(project.MainCheckout(projDir), "-")
}

// BuildDreamPass digests the project's sessions of the last days days, the
// main checkout's and its worktrees'. The digest of a session is what it
// said, the agent's last reply of each turn, what failed in it, the searches
// that found nothing and the notes it was given; every digest is redacted here, before it goes to a prompt or is
// checked against an excerpt (F-0618). A session with nothing to say counts as
// read and is left out of Sessions.
func BuildDreamPass(cacheDir, projDir string, roots []string, now time.Time, days int) (DreamPass, error) {
	pass := DreamPass{Days: days, Since: now.AddDate(0, 0, -days).UTC(), Until: now.UTC()}
	sessions := cost.ProjectSessions(roots, dreamSlug(projDir), pass.Since)
	pass.Read = len(sessions)
	misses := map[string][]string{}
	for _, q := range readQueries(cacheDir) {
		if q.Results == 0 && q.Command != "guide" && q.Session != "" && !q.TS.Before(pass.Since) {
			misses[q.Session] = append(misses[q.Session], q.Query)
		}
	}
	notes := deliveredBySession(cacheDir, pass.Since)
	for _, s := range sessions {
		d, err := cost.DigestSession(s.Path)
		if err != nil {
			return DreamPass{}, fmt.Errorf("reading session %s: %w", s.ID, err)
		}
		if text := renderDreamDigest(d, misses[s.ID], notes[s.ID]); text != "" {
			pass.Sessions = append(pass.Sessions, DreamSession{ID: s.ID, Text: RedactSecrets(text), Date: s.Mod.UTC()})
		}
	}
	return pass, nil
}

// linkOf is the link of the comment an excerpt quotes, else the PR's own; ""
// for a session, which has none.
func (s DreamSession) linkOf(excerpt string) string {
	for _, l := range s.Links {
		if strings.Contains(l.Text, excerpt) {
			return l.URL
		}
	}
	return s.URL
}

// isMine reports whether the session is its own machine's, or was shared by a
// pass run by the same named actor. A PR's comments and a delivered card are other people's, and the
// actor "local" names nobody (F-0633).
func (s DreamSession) isMine(me string) bool {
	switch {
	case strings.HasPrefix(s.ID, "pr:"), s.isCard():
		return false
	case s.Machine == "":
		return true
	}
	return s.RanBy != "" && s.RanBy == me && me != "local"
}

// oneLine collapses every run of whitespace, so an excerpt is a single line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// dreamReplyChars caps the agent's reply kept per turn: its start, where the
// agent usually says what it found (a document that does not exist, say).
const dreamReplyChars = 400

func renderDreamDigest(d cost.SessionDigest, misses, notes []string) string {
	var b strings.Builder
	section := func(title string, items []string) {
		if len(items) == 0 {
			return
		}
		b.WriteString(title + "\n")
		for _, it := range items {
			b.WriteString("- " + it + "\n")
		}
	}
	var typed, replies, failed, missed []string
	for _, t := range d.Typed {
		typed = append(typed, oneLine(t))
	}
	for _, r := range d.Replies {
		// redacted before the cut: a secret across the cut would leave its prefix
		replies = append(replies, cutText(RedactSecrets(r), dreamReplyChars))
	}
	for _, f := range d.Failures {
		failed = append(failed, fmt.Sprintf("`%s` -> %s", oneLine(f.Command), oneLine(f.Error)))
	}
	for _, m := range misses {
		missed = append(missed, oneLine(m))
	}
	section("The person said:", typed)
	section("The agent answered:", replies)
	section("Tool calls that failed:", failed)
	section("Searches that found nothing:", missed)
	if len(notes) > 0 {
		b.WriteString("Notes given to the agent: " + strings.Join(notes, ", ") + "\n")
	}
	return b.String()
}

// deliveredBySession is the notes each session was given since since, from the
// delivery log on this machine, each id once.
func deliveredBySession(cacheDir string, since time.Time) map[string][]string {
	out := map[string][]string{}
	raw, err := os.ReadFile(filepath.Join(cacheDir, deliveryFile))
	if err != nil {
		return out
	}
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var d noteDelivery
		if json.Unmarshal(l, &d) == nil && d.Session != "" && d.Channel != DeliveryUse && !d.TS.Before(since) && !slices.Contains(out[d.Session], d.Note) {
			out[d.Session] = append(out[d.Session], d.Note)
		}
	}
	return out
}

// Why the ingestion drops a proposal (F-0618); the keys of the counts it prints.
const (
	DreamDropKind        = "unknown-kind"
	DreamDropScope       = "bad-scope"
	DreamDropText        = "no-text"
	DreamDropFewSessions = "too-few-sessions"
	DreamDropSession     = "unknown-session"
	DreamDropNoExcerpt   = "no-excerpt"
	DreamDropExcerpt     = "excerpt-not-in-session"
	DreamDropTarget      = "bad-target"
	DreamDropLine        = "instruction-line"
	DreamDropLineSecret  = "instruction-line-secret"
)

var ErrDreamReply = errors.New("unreadable dream proposals")

// ErrNoDreamPass: no pass was run on this machine before --ingest.
var ErrNoDreamPass = errors.New("no dream pass to ingest against")

// RawDreamExcerpt is an excerpt as the agent answered it.
type RawDreamExcerpt struct {
	Session string `json:"session"`
	Text    string `json:"text"`
}

// RawDreamProposal is a proposal as the agent answered it, before any check.
type RawDreamProposal struct {
	Kind       string            `json:"kind"`
	Scope      string            `json:"scope"`
	Title      string            `json:"title"`
	Target     string            `json:"target"`
	Line       string            `json:"line"`
	Text       string            `json:"text"`
	Reason     string            `json:"reason"`
	Excerpts   []RawDreamExcerpt `json:"excerpts"`
	Components []string          `json:"components"`
	// When is read by the pass over the notes alone (F-0732).
	When []string `json:"when"`
}

// ParseDreamProposals reads the agent's answer: the JSON array between the
// first "[" and the last "]", so a fence or a line of prose around it is fine.
func ParseDreamProposals(reply string) ([]RawDreamProposal, error) {
	return parseDreamAnswer[RawDreamProposal](reply)
}

func parseDreamAnswer[T any](reply string) ([]T, error) {
	i, j := strings.Index(reply, "["), strings.LastIndex(reply, "]")
	if i < 0 || j < i {
		return nil, fmt.Errorf("%w: no JSON array in the answer", ErrDreamReply)
	}
	var out []T
	if err := json.Unmarshal([]byte(reply[i:j+1]), &out); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDreamReply, err)
	}
	return out, nil
}

// dreamMinSessions is how many sessions a pattern must show up in to become a
// proposal: with 2 a quiet week already produces one, with 3 only what repeats.
const dreamMinSessions = 3

// dreamMaxCited is the most excerpts the ingestion reads from an answer, one
// per session that shows the pattern; the proposal keeps them all, so every
// session it counts shows its excerpt.
const dreamMaxCited = 30

var dreamNoteID = regexp.MustCompile(`^N-\d+$`)

var dreamKinds = []string{"new", "errata", "supersede", "merge", "retire", "instruction", dreamKindRunbook}

// FilterDreamProposals keeps the proposals that pass every check and counts
// the others by reason (the DreamDrop constants): a known kind and scope, a
// text, at least dreamMinSessions distinct sessions, all of them read in the
// pass, one excerpt per session, literally in the digest of the session it
// cites, a target that exists, and, for an instruction, a file the lint knows
// that holds the quoted line literally (F-0618). The excerpts it keeps are
// clipped and redacted again. It writes nothing.
func FilterDreamProposals(repoDir string, pass DreamPass, instr []lint.InstructionFile, raw []RawDreamProposal) ([]store.DreamProposal, map[string]int, error) {
	digests := map[string]DreamSession{}
	for _, s := range pass.Sessions {
		digests[s.ID] = s
	}
	dropped := map[string]int{}
	var kept []store.DreamProposal
	for _, r := range raw {
		p, reason, err := checkDreamProposal(repoDir, digests, instr, r)
		if err != nil {
			return nil, nil, err
		}
		if reason != "" {
			dropped[reason]++
			continue
		}
		kept = append(kept, p)
	}
	return kept, dropped, nil
}

func checkDreamProposal(repoDir string, digests map[string]DreamSession, instr []lint.InstructionFile, r RawDreamProposal) (store.DreamProposal, string, error) {
	// Everything the agent wrote goes to the shared backend and, on accept, into
	// a note: the free text is redacted like the excerpts (F-0618 crit. 5).
	p := store.DreamProposal{Kind: r.Kind, Scope: r.Scope, Title: RedactSecrets(strings.TrimSpace(r.Title)), Target: strings.TrimSpace(r.Target), Line: RedactSecrets(r.Line),
		Text: RedactSecrets(strings.TrimSpace(r.Text)), Reason: RedactSecrets(strings.TrimSpace(r.Reason)), Status: store.DreamOpen,
		Components: dreamComponents(r.Components)}
	if p.Line != r.Line {
		// The quoted line must be literally the file's: one that changes when
		// redacted holds a secret and cannot be quoted.
		return p, DreamDropLineSecret, nil
	}
	switch {
	case !slices.Contains(dreamKinds, r.Kind):
		return p, DreamDropKind, nil
	case r.Scope != "project" && r.Scope != "personal", r.Scope == "personal" && r.Kind != "new":
		return p, DreamDropScope, nil
	case p.Text == "":
		return p, DreamDropText, nil
	}
	// A session counts only when an excerpt of it is literally in its digest:
	// the sessions the agent merely names prove nothing. So the answer carries
	// an excerpt for each session where the pattern showed up, and the proposal
	// keeps them all, one per session: a session counted shows its excerpt.
	if len(r.Excerpts) == 0 {
		return p, DreamDropNoExcerpt, nil
	}
	var sessions []string
	var kept []store.DreamExcerpt
	me := EventActor()
	for _, e := range r.Excerpts[:min(len(r.Excerpts), dreamMaxCited)] {
		text := strings.TrimSpace(e.Text)
		src, ok := digests[e.Session]
		switch {
		case !ok:
			return p, DreamDropSession, nil
		case text == "" || !strings.Contains(src.Text, text):
			return p, DreamDropExcerpt, nil
		case r.Scope == "personal" && !src.isMine(me):
			// a preference of one person is never shown by the session of another (F-0633)
		case !slices.Contains(sessions, e.Session):
			sessions = append(sessions, e.Session)
			kept = append(kept, store.DreamExcerpt{Session: e.Session, Text: ClipExcerpt(text), URL: src.linkOf(text), Machine: src.Machine})
		}
	}
	if len(sessions) < dreamMinSessions {
		return p, DreamDropFewSessions, nil
	}
	slices.Sort(sessions)
	p.Sessions, p.Count, p.Excerpts = sessions, len(sessions), kept
	switch r.Kind {
	case dreamKindRunbook:
		p.Target, p.Line = "", ""
		if reason := dreamRunbookDrop(repoDir, r.Title, r.Text); reason != "" {
			return p, reason, nil
		}
	case "errata", "supersede", "retire":
		if r.Kind == "errata" && dreamActiveRunbook(repoDir, p.Target) {
			break
		}
		if !dreamNoteTarget(repoDir, p.Target, r.Kind != "errata") {
			return p, DreamDropTarget, nil
		}
	case "merge":
		ids := strings.Fields(strings.ReplaceAll(p.Target, ",", " "))
		if len(ids) < 2 {
			return p, DreamDropTarget, nil
		}
		for _, id := range ids {
			if !dreamNoteTarget(repoDir, id, true) {
				return p, DreamDropTarget, nil
			}
		}
		p.Target = strings.Join(ids, ",")
	case "instruction":
		if r.Scope != "project" {
			return p, DreamDropScope, nil
		}
		if strings.ContainsAny(p.Text, "\r\n") || !dreamInstructionLine(instr, p.Target, r.Line) {
			return p, DreamDropLine, nil
		}
	}
	return p, "", nil
}

// dreamNoteTarget reports whether id is a note in the backend, and, when
// active is set, an active one.
func dreamNoteTarget(repoDir, id string, active bool) bool {
	if !dreamNoteID.MatchString(id) {
		return false
	}
	n, err := store.LoadNote(repoDir, id)
	return err == nil && (!active || n.State == domain.NoteActive)
}

// dreamInstructionLine reports whether path is one of the instruction files
// the lint knows and holds line as one of its lines, literally.
func dreamInstructionLine(instr []lint.InstructionFile, path, line string) bool {
	if strings.TrimSpace(line) == "" || strings.ContainsAny(line, "\r\n") {
		return false
	}
	for _, f := range instr {
		if f.Path == path && !f.Symlink {
			return slices.Contains(strings.Split(strings.ReplaceAll(f.Text, "\r\n", "\n"), "\n"), line)
		}
	}
	return false
}

// DreamLeftOut is a pattern the pass saw and did not propose, with why.
type DreamLeftOut struct {
	Text   string
	Reason string
}

// dreamLeftOutMax caps the left-out items an ingestion lists.
const dreamLeftOutMax = 20

// DreamIngest is what an ingestion did.
type DreamIngest struct {
	Received     int
	Project      []store.DreamProposal
	Personal     []store.DreamProposal
	Dropped      map[string]int
	LeftOut      []DreamLeftOut
	LeftOutTotal int
}

// leftOut reports whether r is a pattern seen and not proposed.
func (r RawDreamProposal) leftOut() bool {
	return strings.EqualFold(strings.TrimSpace(r.Kind), "left_out")
}

// splitDreamLeftOut takes the left_out items out of the answer: they are no
// proposal, so they are neither checked nor counted as dropped. The first
// dreamLeftOutMax with a text are kept, on one line, redacted and clipped.
func splitDreamLeftOut(raw []RawDreamProposal) ([]RawDreamProposal, []DreamLeftOut, int) {
	var props []RawDreamProposal
	var left []DreamLeftOut
	total := 0
	for _, r := range raw {
		if !r.leftOut() {
			props = append(props, r)
			continue
		}
		text := oneLine(r.Text)
		if text == "" {
			continue
		}
		total++
		if len(left) < dreamLeftOutMax {
			left = append(left, DreamLeftOut{Text: ClipExcerpt(RedactSecrets(text)), Reason: ClipExcerpt(RedactSecrets(oneLine(r.Reason)))})
		}
	}
	return props, left, total
}

// DreamDroppedText is "reason: n, reason: n" sorted by reason.
func DreamDroppedText(dropped map[string]int) string {
	var parts []string
	for reason, n := range dropped {
		parts = append(parts, fmt.Sprintf("%s: %d", reason, n))
	}
	slices.Sort(parts)
	return strings.Join(parts, ", ")
}

// IngestDream filters raw against the pass and queues what passes, with one
// backend commit and a dream.ingested event carrying the window, the sessions
// read and the accepted and dropped proposals. The project ones go to the
// backend's queue; the personal ones go to the project's local cache and never
// to the backend. Each queue numbers apart, never reusing a number. No note, no
// instruction file changes (F-0618).
func IngestDream(repoDir, projDir, cacheDir string, pass DreamPass, instr []lint.InstructionFile, answer []RawDreamProposal, run DreamRun, now time.Time) (DreamIngest, error) {
	var res DreamIngest
	var personal []store.DreamProposal
	raw, leftOut, leftOutTotal := splitDreamLeftOut(answer)
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		kept, dropped, err := FilterDreamProposals(repoDir, pass, instr, raw)
		if err != nil {
			return "", err
		}
		queue, err := store.LoadDreamProposals(repoDir)
		if err != nil {
			return "", err
		}
		mine, err := store.LoadPersonalDream(cacheDir)
		if err != nil {
			return "", err
		}
		// The two queues number apart: the backend does not know the personal ones.
		nProj, nPers := 0, 0
		for _, p := range queue {
			nProj = max(nProj, p.N)
		}
		for _, p := range mine {
			nPers = max(nPers, p.N)
		}
		res = DreamIngest{Received: len(raw), Dropped: dropped, LeftOut: leftOut, LeftOutTotal: leftOutTotal}
		personal = slices.Clone(mine)
		for _, p := range kept {
			if dreamTitleWaits(repoDir, projDir, p, queue) {
				dropped[DreamDropAlready]++
				continue
			}
			p.CreatedAt = now.UTC()
			if p.Scope == "personal" {
				nPers++
				p.N = nPers
				res.Personal = append(res.Personal, p)
				personal = append(personal, p)
			} else {
				nProj++
				p.N = nProj
				res.Project = append(res.Project, p)
				queue = append(queue, p)
			}
		}
		if len(res.Project) > 0 {
			if err := store.SaveDreamProposals(repoDir, queue); err != nil {
				return "", err
			}
		}
		payload := map[string]string{
			"days": strconv.Itoa(pass.Days), "since": pass.Since.Format(time.RFC3339), "until": pass.Until.Format(time.RFC3339),
			"read": strconv.Itoa(pass.Read), "received": strconv.Itoa(len(raw)),
			"accepted": strconv.Itoa(len(res.Project)), "personal": strconv.Itoa(len(res.Personal)), "dropped": DreamDroppedText(dropped),
			"left_out": strconv.Itoa(leftOutTotal),
		}
		payload["created_at"] = now.UTC().Format(time.RFC3339Nano) // the proposals of this collection carry it
		run.payload(payload)
		if err := store.AppendEvent(repoDir, domain.NewEvent("dream", "dream.ingested", payload, EventActor())); err != nil {
			return "", err
		}
		return "cerne: dream pass", nil
	})
	if err != nil {
		return DreamIngest{}, err
	}
	// The personal queue is the cache's, outside the backend commit: written
	// once the commit stands, from the numbers the last run of the closure took.
	if len(res.Personal) > 0 {
		if err := store.SavePersonalDream(cacheDir, personal); err != nil {
			return res, err
		}
	}
	return res, nil
}

const dreamEmptyFile = "dream-empty-pass"

// RecordEmptyDreamPass remembers, in the project's local cache, that a pass
// found no session with anything to read. It leaves no event in the backend,
// but cerne next must not remind again on every call (F-0618).
func RecordEmptyDreamPass(cacheDir string, now time.Time) error {
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(cacheDir, dreamEmptyFile), []byte(now.UTC().Format(time.RFC3339)), 0o600)
}

func lastEmptyDreamPass(cacheDir string) time.Time {
	raw, err := os.ReadFile(filepath.Join(cacheDir, dreamEmptyFile))
	if err != nil {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339, strings.TrimSpace(string(raw)))
	return t
}

// DreamDue reports whether cerne next should remind to run cerne dream: the
// switch is on, the last pass (the newest dream.ingested event) is older than
// intervalDays days or there is none, and the project has a session written
// since that pass. The sessions are only listed by file time: no transcript is
// opened, so the reminder costs a few stat calls (F-0618).
func DreamDue(projDir, cacheDir string, enabled bool, intervalDays int, events []domain.Event, roots []string, now time.Time) bool {
	if !enabled {
		return false
	}
	var last time.Time
	for _, e := range events {
		if e.Type == "dream.ingested" && e.At.After(last) {
			last = e.At
		}
	}
	if t := lastEmptyDreamPass(cacheDir); t.After(last) {
		last = t // a pass that found nothing to read counts as a pass
	}
	if !last.IsZero() && now.Sub(last) <= time.Duration(intervalDays)*24*time.Hour {
		return false
	}
	return len(cost.ProjectSessions(roots, dreamSlug(projDir), last)) > 0
}

// dreamComponents is the components a proposal named, trimmed and normalized
// like any writer's (F-0698).
func dreamComponents(raw []string) []string {
	trimmed := make([]string, 0, len(raw))
	for _, c := range raw {
		trimmed = append(trimmed, strings.TrimSpace(c))
	}
	return domain.NormalizeComponents(trimmed)
}
