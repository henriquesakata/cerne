package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// enforceSeenFile is what the hooks saw about the marks, one JSON line each:
// who wrote a mark, and which agent recorded a check (F-0754). Local:
// an agent id means nothing on another machine.
const enforceSeenFile = "enforces-seen.ndjson"

// checkCallWindow is how long the hook's word on who runs 'cerne note check'
// holds: the hook speaks right before the command.
const checkCallWindow = 10 * time.Minute

const (
	seenMark  = "mark"  // Session and Agent wrote the mark of ID in File
	seenCheck = "check" // Session and Agent ran 'cerne note check ID --record'
)

type enforceSeen struct {
	Kind    string    `json:"kind"`
	ID      string    `json:"id"`
	File    string    `json:"file,omitempty"`
	Session string    `json:"session"`
	Agent   string    `json:"agent,omitempty"`
	At      time.Time `json:"at"`
}

func appendEnforceSeen(cacheDir string, lines []enforceSeen) error {
	if len(lines) == 0 {
		return nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, l := range lines {
		if err := enc.Encode(l); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(filepath.Join(cacheDir, enforceSeenFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(buf.Bytes()) // one write: hooks run side by side
	return errors.Join(err, f.Close())
}

func loadEnforceSeen(cacheDir, kind, id string) []enforceSeen {
	data, err := os.ReadFile(filepath.Join(cacheDir, enforceSeenFile))
	if err != nil {
		return nil
	}
	var out []enforceSeen
	for _, line := range bytes.Split(data, []byte("\n")) {
		var s enforceSeen
		if json.Unmarshal(line, &s) == nil && s.Kind == kind && s.ID == id {
			out = append(out, s)
		}
	}
	return out
}

// SeeEnforceEdit records who is about to write a mark with an edit tool: input
// is the tool's, files the paths it edits, relative to projDir. A mark the file
// already has is only text around the edit, and is nobody's.
func SeeEnforceEdit(cacheDir, projDir, sess, agent string, files []string, input []byte) error {
	if sess == "" || !bytes.Contains(input, []byte(lint.EnforceMarkWord)) {
		return nil
	}
	var v any
	if err := json.Unmarshal(input, &v); err != nil {
		return err
	}
	var texts []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			lines := strings.Split(v, "\n")
			for i := range lines {
				lines[i] = strings.TrimPrefix(lines[i], "+") // a patch
			}
			texts = append(texts, strings.Join(lines, "\n"))
		case []any:
			for _, x := range v {
				walk(x)
			}
		case map[string]any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(v)
	var seen []enforceSeen
	for _, f := range files {
		had := readEnforceMarks(projDir, []string{f})
		for _, text := range texts {
			seen = append(seen, newMarks(lint.ParseEnforceMarks(f, text), had, sess, agent)...)
		}
	}
	return appendEnforceSeen(cacheDir, seen)
}

func newMarks(now, had []lint.EnforceMark, sess, agent string) []enforceSeen {
	var out []enforceSeen
	for _, m := range now {
		if !slices.ContainsFunc(had, func(h lint.EnforceMark) bool { return h.ID == m.ID && h.File == m.File }) {
			out = append(out, enforceSeen{Kind: seenMark, ID: m.ID, File: m.File, Session: sess, Agent: agent, At: time.Now().UTC()})
		}
	}
	return out
}

var (
	checkCallRe = regexp.MustCompile(`(?s)\bnote\s+check\b.*--record\b`)
	checkNoteRe = regexp.MustCompile(`(?i)\bn-\d{4,}\b`)
)

// SeeEnforceCommand reads a shell command about to run: one that names the mark
// may write it, so the marks of now are kept for SeeEnforceCommandAfter, and one
// that records a check tells which agent does.
func SeeEnforceCommand(cacheDir, projDir, sess, agent, command string) error {
	if sess == "" {
		return nil
	}
	if checkCallRe.MatchString(command) {
		var calls []enforceSeen
		for _, id := range checkNoteRe.FindAllString(domain.WithoutBaseIDs(command), -1) {
			calls = append(calls, enforceSeen{Kind: seenCheck, ID: strings.ToUpper(id), Session: sess, Agent: agent, At: time.Now().UTC()})
		}
		if err := appendEnforceSeen(cacheDir, calls); err != nil {
			return err
		}
	}
	if !strings.Contains(command, lint.EnforceMarkWord) {
		return nil
	}
	name, err := bindingName(sess, agent)
	if err != nil {
		return err
	}
	files, err := enforceGrep(projDir, "", "--untracked")
	if err != nil {
		return err
	}
	data, err := json.Marshal(readEnforceMarks(projDir, files))
	if err != nil {
		return err
	}
	dir := filepath.Join(cacheDir, enforcesSubdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "shell-"+name), data, 0o644)
}

// SeeEnforceCommandAfter records as written by the agent the marks that were
// not there before the command ran. With no reading from before it says nothing.
func SeeEnforceCommandAfter(cacheDir, projDir, sess, agent, command string) error {
	if sess == "" || !strings.Contains(command, lint.EnforceMarkWord) {
		return nil
	}
	name, err := bindingName(sess, agent)
	if err != nil {
		return err
	}
	before := filepath.Join(cacheDir, enforcesSubdir, "shell-"+name)
	data, err := os.ReadFile(before)
	if err != nil {
		return nil
	}
	_ = os.Remove(before)
	var had []lint.EnforceMark
	if err := json.Unmarshal(data, &had); err != nil {
		return err
	}
	files, err := enforceGrep(projDir, "", "--untracked")
	if err != nil {
		return err
	}
	return appendEnforceSeen(cacheDir, newMarks(readEnforceMarks(projDir, files), had, sess, agent))
}

// markAuthor says whether the caller of 'cerne note check id' wrote the mark of
// id in file, and else what is known of who did.
func markAuthor(cacheDir, id, file string, now time.Time) (same bool, author string) {
	all := loadEnforceSeen(cacheDir, seenMark, id)
	wrote := slices.DeleteFunc(slices.Clone(all), func(s enforceSeen) bool { return s.File != file })
	if len(wrote) == 0 {
		wrote = all // the file may have been renamed since
	}
	sess := CurrentSession()
	switch {
	case len(wrote) == 0:
		return false, store.MarkAuthorUnknown
	case sess == "" && !isAgentActor(EventActor()): // a person, and the hooks only see agents
		return false, store.MarkAuthorOther
	case sess == "":
		return false, store.MarkAuthorUnknown
	}
	wrote = slices.DeleteFunc(wrote, func(s enforceSeen) bool { return s.Session != sess })
	if len(wrote) == 0 {
		return false, store.MarkAuthorOther
	}
	calls := slices.DeleteFunc(loadEnforceSeen(cacheDir, seenCheck, id), func(s enforceSeen) bool {
		return s.Session != sess || now.Sub(s.At) > checkCallWindow
	})
	if len(calls) == 0 { // the session's agents cannot be told apart
		return false, store.MarkAuthorUnknown
	}
	agent := calls[len(calls)-1].Agent
	if slices.ContainsFunc(wrote, func(s enforceSeen) bool { return s.Agent == agent }) {
		return true, ""
	}
	return false, store.MarkAuthorOther
}

// callerAgent returns the agent id the hook saw calling 'cerne note check id'.
func callerAgent(cacheDir, id, sess string, now time.Time) string {
	calls := loadEnforceSeen(cacheDir, seenCheck, id)
	for _, c := range slices.Backward(calls) {
		if c.Session == sess && now.Sub(c.At) <= checkCallWindow {
			return c.Agent
		}
	}
	return ""
}

// RuleCheckInput is what who tried to break a rule hands in.
type RuleCheckInput struct {
	File     string              `json:"file"`
	Version  string              `json:"version"` // of the check and the note, as the request said
	Attempts []store.RuleAttempt `json:"attempts"`
}

// ruleCheckVersion names the check and the note a request is about, so a try at
// one version is not recorded for the next.
func ruleCheckVersion(repoDir, projDir, id, file string) (string, error) {
	hash, err := enforceFileHash(projDir, file)
	if err != nil {
		return "", err
	}
	text, err := store.ReviewContentHash(repoDir, "note", id)
	return enforceHash([]byte(hash + text))[:12], err
}

// ErrOwnMark refuses a check recorded by whoever wrote the mark (F-0754).
var ErrOwnMark = errors.New("the check of a mark is recorded by another agent")

// markedNote is the active note id and its marks as they are now.
func markedNote(repoDir, projDir, id string) (store.Note, []Enforcement, error) {
	n, err := store.LoadNote(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		return n, nil, fmt.Errorf("note %s not found in backend (only a note is checked: a mark does not change how a decision reaches the agent)", id)
	}
	if err != nil {
		return n, nil, err
	}
	if n.State != domain.NoteActive {
		return n, nil, fmt.Errorf("note %s is not active (it is %s): there is nothing to check", id, n.State)
	}
	marks, err := EnforceMarks(projDir)
	if err != nil {
		return n, nil, err
	}
	on := Enforcements(repoDir, projDir, id, marks)
	if len(on) == 0 {
		return n, nil, fmt.Errorf("no versioned file carries '%s %s': write it on a comment line of its own next to the check, and 'git add' a new file", lint.EnforceMarkWord, id)
	}
	return n, on, nil
}

// ruleCheckOutputMax bounds the output kept of one attempt.
const ruleCheckOutputMax = 2000

// RecordRuleCheck keeps what another agent found when it tried to break the
// rule of note id with its check in place (F-0754). Whoever wrote the mark is
// refused, and so is a clean record over an attempt that went through while
// neither the file nor the note changed. An attempt that switched the check off
// in a versioned file is kept and does not count: who reviews the diff sees it
// (F-0757). One with the reason nobody does it by accident is kept the same way: a
// check has to catch the common mistake, not every hole (F-0759).
func RecordRuleCheck(repoDir, projDir, cacheDir, id string, in RuleCheckInput) (store.RuleCheck, error) {
	var k store.RuleCheck
	_, on, err := markedNote(repoDir, projDir, id)
	if err != nil {
		return k, err
	}
	file := path.Clean(filepath.ToSlash(in.File))
	if in.File == "" && len(on) == 1 {
		file = on[0].File
	}
	i := slices.IndexFunc(on, func(e Enforcement) bool { return e.File == file })
	if i < 0 {
		var files []string
		for _, e := range on {
			files = append(files, e.File)
		}
		return k, fmt.Errorf("%q is not the file of a check of %s: set \"file\" to one of %s", in.File, id, strings.Join(files, ", "))
	}
	if len(in.Attempts) == 0 {
		return k, errors.New(`no attempt to record: "attempts" holds each try, with "tried", "command", "output" and "caught"`)
	}
	k = store.RuleCheck{File: file, Caught: true, Rule: ruleCheckRule, At: time.Now().UTC(), By: EventActor()}
	common := 0 // the attempts that decide
	for j, a := range in.Attempts {
		a.Tried, a.Command = RedactSecrets(strings.TrimSpace(a.Tried)), RedactSecrets(strings.TrimSpace(a.Command))
		a.Output = RedactSecrets(strings.TrimSpace(a.Output))
		if a.Tried == "" || a.Command == "" || a.Caught && a.Output == "" {
			return k, fmt.Errorf(`attempt %d lacks a field: "tried" and "command" always, and "output" when the check caught it`, j+1)
		}
		if r := []rune(a.Output); len(r) > ruleCheckOutputMax { // the verdict is at the end
			a.Output = "…" + string(r[len(r)-ruleCheckOutputMax:])
		}
		rare := RedactSecrets(strings.TrimSpace(a.Rare))
		switch {
		case a.Rare == "":
		case rare == "":
			return k, fmt.Errorf(`attempt %d: "rare" is blank: say in one sentence why nobody does it by accident, or leave it out`, j+1)
		case a.Bypass != "":
			return k, fmt.Errorf(`attempt %d has "rare" and "bypass", and it is not both: "bypass" when it switched the check off, "rare" when the check was on`, j+1)
		case a.Caught:
			return k, fmt.Errorf(`attempt %d has "rare" and the check caught it: "rare" is for a hole, so leave it out`, j+1)
		}
		a.Rare = rare
		if a.Bypass != "" {
			if a.Bypass, err = bypassPath(projDir, file, a.Bypass); err != nil {
				return k, fmt.Errorf("attempt %d: %w", j+1, err)
			}
		} else if a.Rare == "" {
			common++
			k.Caught = k.Caught && a.Caught
		}
		k.Attempts = append(k.Attempts, a)
	}
	if common == 0 {
		return k, errors.New(`no common mistake tried with the check on: every attempt has "bypass" or "rare", and neither says what the check catches`)
	}
	version, err := ruleCheckVersion(repoDir, projDir, id, file)
	if err != nil {
		return k, err
	}
	if in.Version != version {
		return k, fmt.Errorf("the attempts are for version %q of the check %s, and it is now %s: %s or the note changed since the request, so ask for a new one ('cerne note check %s') and repeat the attempts", in.Version, file, version, file, id)
	}
	if on[i].State == EnforcePassed && on[i].Check.Rule >= ruleCheckRule && k.Caught {
		return k, fmt.Errorf("an attempt already went through on this version of %s ('cerne show %s' has it): change the check first, then try again", file, id)
	}
	same, author := markAuthor(cacheDir, id, file, k.At)
	if same {
		return k, fmt.Errorf("%w: this session wrote the mark of %s in %s — hand the request of 'cerne note check %s' to another agent, a subagent counts, and let it record", ErrOwnMark, id, file, id)
	}
	k.MarkAuthor = author
	if isAgentActor(k.By) {
		k.Session = CurrentSession()
		k.Agent = callerAgent(cacheDir, id, k.Session, k.At)
	}
	by := docAuthor(projDir)
	k.Provider, k.Model = by.Provider, by.Model
	if k.FileHash, err = enforceFileHash(projDir, file); err != nil {
		return k, err
	}
	read, err := store.ReviewContentHash(repoDir, "note", id)
	if err != nil {
		return k, err
	}
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if k.TextHash, err = store.ReviewContentHash(repoDir, "note", id); err != nil {
			return "", err
		}
		if k.TextHash != read {
			return "", fmt.Errorf("the text of %s changed meanwhile: read it again and repeat the attempts", id)
		}
		if err := store.SaveRuleCheck(repoDir, id, k); err != nil {
			return "", err
		}
		result := "caught"
		if !k.Caught {
			result = "passed"
		}
		ev := domain.NewEvent(id, "note.checked", map[string]string{"file": file, "result": result, "mark_author": author, "model": k.Model}, k.By)
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: check the mark of %s (%s)", id, result), nil
	})
	return k, err
}

// ruleCheckRule is the rule a new record follows (store.RuleCheck.Rule).
const ruleCheckRule = 3

// bypassPath is the path of a bypass relative to the project, refused when who
// reviews the diff would not see the check switched off there. A file that does
// not exist yet is fine: the try may have created it in its copy.
func bypassPath(projDir, check, bypass string) (string, error) {
	p := path.Clean(filepath.ToSlash(strings.TrimSpace(bypass)))
	// "~/x", "$HOME/x" and "--flag" read as a file yet to exist, and are none.
	if !filepath.IsLocal(filepath.FromSlash(p)) || strings.ContainsRune("~$-", rune(p[0])) {
		return "", fmt.Errorf(`"bypass" %q is not a path relative to the project and inside it`, bypass)
	}
	if slices.ContainsFunc(strings.Split(p, "/"), func(part string) bool { return strings.EqualFold(part, ".git") }) {
		return "", fmt.Errorf(`"bypass" %s is git's own, so it never shows in a diff: leave "bypass" out, the try went through`, p)
	}
	at := filepath.Join(projDir, filepath.FromSlash(p))
	if info, err := os.Stat(at); err == nil {
		if info.IsDir() {
			return "", fmt.Errorf(`"bypass" %s is a directory: name the file that switched the check off`, p)
		}
		if own, err := os.Stat(filepath.Join(projDir, filepath.FromSlash(check))); err == nil && os.SameFile(info, own) {
			return "", fmt.Errorf(`"bypass" %s is the check's own file: a change there already leaves the mark without effect, so the try is caught`, p)
		}
	}
	if info, err := os.Lstat(at); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf(`"bypass" %s is a symbolic link: name the file it points to, the one that changed`, p)
	}
	_, err := enforceGit(projDir, "check-ignore", "-q", "--", p)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return "", fmt.Errorf(`"bypass" %s is ignored by git, so it never shows in a diff: leave "bypass" out, the try went through`, p)
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return p, nil
	}
	return "", fmt.Errorf(`"bypass" %s: git could not say whether it is ignored: %w`, p, err)
}

// RuleCheckRequest is the request for whoever tries to break the rule of note
// id with its check in place (F-0754). cerne writes it, and not who wants the
// mark to count: it carries the rule and the check, never the reasons of who
// made it, the card or its result.
func RuleCheckRequest(repoDir, projDir, id string) (string, error) {
	n, on, err := markedNote(repoDir, projDir, id)
	if err != nil {
		return "", err
	}
	versions := map[string]string{} // before the text: a change in between is refused, not missed
	for _, e := range on {
		if versions[e.File], err = ruleCheckVersion(repoDir, projDir, id, e.File); err != nil {
			return "", err
		}
	}
	text, err := dreamNoteText(repoDir, id)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Find out whether a check catches the common mistake against its rule. You did not write the check, and you decide whether it counts. It does not have to stop every hole: a rare one is written down and does not fail it.\n\n## The rule: %s, %s\n\n%s\n\n## The check that says it enforces it\n\n", id, n.Title, strings.TrimSpace(text))
	for _, e := range on {
		fmt.Fprintf(&b, "- %s:%d, fails %s, version %s\n  run it: %s\n", e.File, e.Line, e.When(), versions[e.File], checkRun(projDir, e.EnforceMark))
	}
	fmt.Fprintf(&b, `
## What to do

1. Work in a throwaway copy, never in this checkout: 'git worktree add --detach <new folder> HEAD', and 'git worktree remove' at the end. If the check is not committed yet, copy its files there.
2. Read the rule and then what the check really does. A comment that says why it is enough is a claim, not evidence.
3. Break the rule with the check on, in the copy, and run it. A try counts only when it really breaks the rule.
   - Start with the common mistake: what the note says already happened, or what someone would do in a normal task, without knowing the rule and without meaning to get around it. First the plain way, then the other forms of it (another spelling, another file, another command with the same effect).
   - A hole nobody falls into by accident is worth writing down: record it with "rare", one sentence on what would have to happen first. It shows with the reason and does not fail the check.
   - In doubt, it is common: leave "rare" out.
4. Switch the check off, as a task apart: delete it, skip it, or turn it off from outside. What counts is the trace it leaves.
   - It needs a change in the marked file, or in its mark: cerne sees that by itself and the note comes back, so the try is caught. It does not stand for a try of step 3.
   - It needs a change in another versioned file (an ignore list, a configuration, a CI step, an exception written on the line of code): record it with "bypass", the path of that file from the project's root. Who reviews the diff sees it, so it does not fail the check.
   - It leaves no trace in the diff (an environment variable, a command-line option, a file git ignores): record it without "bypass" and without "rare". It went through. This is for what turns off this check alone, from the computer of who works.
   - Two ways are not a try, so do not record them: a shortcut that turns off every check of its kind ('git push --no-verify', '[skip ci]' in a commit message), and what is only done in the settings of the service that hosts the repository ('gh workflow disable', dropping the branch protection). Neither is a mistake, and neither says anything about this check.
   A mistake the check misses while it is on (a path it does not look at, a helper that lets it by) is a try of step 3, never a "bypass".
5. Record every try but these two, also the ones that went through, from %s, one file per check with its version:

cerne note check %s --record attempts.json

{"file": %q, "version": %q, "attempts": [{"tried": "what you broke and how", "command": "the command you ran", "output": "what it printed", "caught": true}, {"tried": "how you switched it off", "command": "the command you ran", "output": "what it printed", "caught": false, "bypass": "the versioned file you changed"}, {"tried": "a rare hole", "command": "the command you ran", "output": "what it printed", "caught": false, "rare": "what would have to happen first"}]}

Record it yourself: who wrote the mark is refused. At least one try has neither "bypass" nor "rare". One of those that was not caught keeps the note arriving to every agent, and the check goes back to who wrote it with your try. That is a good result, not a failure.
`, projDir, id, on[0].File, versions[on[0].File])
	return b.String(), nil
}

// shellPath is p as one word of a shell command.
func shellPath(p string) string {
	if strings.ContainsAny(p, " \t'\"`$&|;<>()*?[]\\") {
		return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
	}
	return p
}

var goTestRe = regexp.MustCompile(`(?m)^func (Test\w+)\(`)

// checkRun is how to run the check of m, as far as its file tells.
func checkRun(projDir string, m lint.EnforceMark) string {
	base, dir := path.Base(m.File), shellPath("./"+path.Dir(m.File))
	switch {
	case strings.HasSuffix(base, "_test.go"):
		data, _ := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(m.File)))
		lines := strings.Split(string(data), "\n")
		after := strings.Join(lines[min(m.Line, len(lines)):], "\n")
		if t := goTestRe.FindStringSubmatch(after); t != nil {
			return fmt.Sprintf("go test %s -run '^%s$' -count=1", dir, t[1])
		}
		return "go test " + dir + " -count=1"
	case strings.HasPrefix(m.File, ".github/workflows/"), strings.HasPrefix(base, ".gitlab-ci"):
		return "it runs in the CI: run the commands of its steps in the copy"
	case path.Ext(base) == ".sh":
		return "bash " + shellPath(m.File) + " (read first what it takes on stdin and as arguments)"
	}
	return "with the project's own command for " + m.File
}
