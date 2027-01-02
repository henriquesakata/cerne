package app

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// notesSeenSubdir holds, per session, the note ids the work-gate already showed
// (<sess>, one per line; F-0366).
const notesSeenSubdir = "notes-seen"

// fileSeenSubdir is the file reminder's own list (F-0823), one per session and
// agent (<sess> or <sess>.<agent>): a subagent that writes a file gets its notes
// even when another agent, or another reminder, had them.
const fileSeenSubdir = "file-notes-seen"

// SeenFileNotes returns the ids the file reminder showed agent ("" for the main
// thread, or a host that names none) in session sess (F-0823).
func SeenFileNotes(cacheDir, sess, agent string) map[string]bool {
	name, err := bindingName(sess, agent)
	if err != nil {
		return map[string]bool{}
	}
	return readSeen(filepath.Join(cacheDir, fileSeenSubdir, name))
}

// MarkFileNotesSeen appends ids to the file reminder's list of (sess, agent).
func MarkFileNotesSeen(cacheDir, sess, agent string, ids []string) error {
	name, err := bindingName(sess, agent)
	if err != nil {
		return err
	}
	return appendSeen(filepath.Join(cacheDir, fileSeenSubdir), name, ids)
}

// SeenNotes returns the note ids already shown in session sess. An unsafe
// session id or an unreadable file reads as nothing seen.
func SeenNotes(cacheDir, sess string) map[string]bool {
	return seenIn(cacheDir, notesSeenSubdir, sess)
}

func seenIn(cacheDir, subdir, sess string) map[string]bool {
	if safeSessionID(sess) != nil {
		return map[string]bool{}
	}
	return readSeen(filepath.Join(cacheDir, subdir, sess))
}

// readSeen is the ids of the list at file, one per line.
func readSeen(file string) map[string]bool {
	seen := map[string]bool{}
	f, err := os.Open(file)
	if err != nil {
		return seen
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if id := strings.TrimSpace(sc.Text()); id != "" {
			seen[id] = true
		}
	}
	return seen
}

// MarkNotesSeen appends ids to session sess's shown list.
func MarkNotesSeen(cacheDir, sess string, ids []string) error {
	return markSeenIn(cacheDir, notesSeenSubdir, sess, ids)
}

func markSeenIn(cacheDir, subdir, sess string, ids []string) error {
	if err := safeSessionID(sess); err != nil {
		return err
	}
	return appendSeen(filepath.Join(cacheDir, subdir), sess, ids)
}

// appendSeen appends ids to the list dir/name and prunes the folder.
func appendSeen(dir, name string, ids []string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(strings.Join(ids, "\n") + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	pruneSeen(dir)
	return werr
}

// uniqueBudget bounds the one git call that decides whether a bare file name
// is unique; past it the name-only citations are dropped, path ones still show.
var uniqueBudget = 50 * time.Millisecond // var: tests with a fake git need slack to exec it

// UniqueNames returns whether a bare file name is tracked exactly once in the
// repository at repoRoot, counted with a pathspec for that one name (no full
// listing). Any git failure or timeout answers false.
func UniqueNames(ctx context.Context, repoRoot string) func(string) bool {
	return func(name string) bool {
		ctx, cancel := context.WithTimeout(ctx, uniqueBudget)
		defer cancel()
		defer telemetry.Git()()
		out, err := exec.CommandContext(ctx, "git", gitback.CheckoutArgs("-C", repoRoot, "ls-files", "-z", "--",
			":(glob)**/"+globEscaper.Replace(name))...).Output()
		if err != nil {
			return false
		}
		n := 0
		for _, p := range bytes.Split(out, []byte{0}) {
			if len(p) > 0 && path.Base(string(p)) == name {
				n++
			}
		}
		return n == 1
	}
}

var globEscaper = strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`)

// pruneSeen removes the shown-lists of sessions untouched for a week.
func pruneSeen(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	for _, e := range ents {
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// promptSeenSubdir is the prompt reminder's own list (B-0020): ids injected at
// prompt time never count as shown to the on-edit block, which is the more
// specific warning.
const promptSeenSubdir = "prompt-notes-seen"

// SeenPromptNotes returns the ids the prompt reminder showed in session sess.
func SeenPromptNotes(cacheDir, sess string) map[string]bool {
	return seenIn(cacheDir, promptSeenSubdir, sess)
}

// MarkPromptNotesSeen appends ids to session sess's prompt-reminder list.
func MarkPromptNotesSeen(cacheDir, sess string, ids []string) error {
	return markSeenIn(cacheDir, promptSeenSubdir, sess, ids)
}

// bindSeenSubdir is the binding points' own list (F-0700): lines
// "<task> <note>" a command binding point already printed in the session.
// A subagent shares the session id but is a new context, so its start never
// reads or writes it; the main agent's compaction clears it.
const bindSeenSubdir = "bind-notes-seen"

// BindShownNotes returns the sorted note ids the command binding points of
// session sess already listed for task.
func BindShownNotes(cacheDir, sess, task string) []string {
	var ids []string
	for l := range seenIn(cacheDir, bindSeenSubdir, sess) {
		if t, id, ok := strings.Cut(l, " "); ok && t == task {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// MarkBindNotesShown records that session sess saw ids listed for task.
func MarkBindNotesShown(cacheDir, sess, task string, ids []string) error {
	lines := make([]string, len(ids))
	for i, id := range ids {
		lines[i] = task + " " + id
	}
	return markSeenIn(cacheDir, bindSeenSubdir, sess, lines)
}

// ResetShownNotes forgets what the reminders showed whoever compacted: the
// context that had those notes is a summary now (F-0700, B-0199). The main
// agent ("") loses its file list and the session's three; a subagent only its
// own file list, since the session's are of an agent that did not compact.
func ResetShownNotes(cacheDir, sess, agent string) {
	name, err := bindingName(sess, agent) // validates both before any delete
	if err != nil {
		return
	}
	dirs := []string{fileSeenSubdir}
	if agent == "" {
		dirs = append(dirs, notesSeenSubdir, promptSeenSubdir, bindSeenSubdir)
	}
	for _, d := range dirs {
		_ = os.Remove(filepath.Join(cacheDir, d, name))
	}
}
