package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// enforcesSubdir holds, per checkout, the files that carry a cerne:enforces
// mark (F-0754). Per checkout and not per project: the mark of one branch says
// nothing about another.
const enforcesSubdir = "enforces"

// enforceGitBudget bounds each git call of a reading.
const enforceGitBudget = 5 * time.Second

// enforceCache is the last full reading of a checkout.
type enforceCache struct {
	Commit string   `json:"commit"`
	Files  []string `json:"files"`
	// Seen is the last file that carried a mark of each id, and Gone the ids
	// whose mark went away since, until the lint says so.
	Seen map[string]string `json:"seen,omitempty"`
	Gone map[string]string `json:"gone,omitempty"`
}

func enforceCacheFile(projDir string) string {
	if real, err := filepath.EvalSymlinks(projDir); err == nil {
		projDir = real
	}
	if abs, err := filepath.Abs(projDir); err == nil {
		projDir = abs
	}
	sum := sha256.Sum256([]byte(projDir))
	return hex.EncodeToString(sum[:8]) + ".json"
}

func loadEnforceCache(cacheDir, projDir string) (c enforceCache) {
	if data, err := os.ReadFile(filepath.Join(cacheDir, enforcesSubdir, enforceCacheFile(projDir))); err == nil {
		_ = json.Unmarshal(data, &c) // a broken cache is an empty one
	}
	return c
}

func saveEnforceCache(cacheDir, projDir string, c enforceCache) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	dir := filepath.Join(cacheDir, enforcesSubdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return project.WriteFileAtomic(dir, enforceCacheFile(projDir), data)
}

// enforceGit runs git in projDir, on that repository whatever the environment
// of a hook says.
func enforceGit(projDir string, args ...string) ([]byte, error) {
	defer telemetry.Git()()
	ctx, cancel := context.WithTimeout(context.Background(), enforceGitBudget)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append(gitback.CheckoutArgs("-C", projDir, "-c", "grep.fullName=false", "-c", "submodule.recurse=false"), args...)...)
	cmd.Env = gitback.ScrubbedEnv()
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// enforceGrep lists the files under projDir that hold the word of the mark. A
// tree reads a commit instead of the disk, and extra are more flags.
func enforceGrep(projDir, tree string, extra ...string) ([]string, error) {
	args := append([]string{"grep", "-lIzF"}, extra...)
	args = append(args, "-e", lint.EnforceMarkWord)
	if tree != "" {
		args = append(args, tree)
	}
	out, err := enforceGit(projDir, append(args, "--", ".")...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 { // no file has it
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f = strings.TrimPrefix(f, tree+":"); f != "" && lint.EnforceFile(f) {
			files = append(files, f)
		}
	}
	return files, nil
}

// readEnforceMarks parses the marks files hold on disk now.
func readEnforceMarks(projDir string, files []string) []lint.EnforceMark {
	var marks []lint.EnforceMark
	for _, f := range files {
		if data, err := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(f))); err == nil {
			marks = append(marks, lint.ParseEnforceMarks(f, string(data))...)
		}
	}
	return marks
}

// enforceMarksAt parses the marks file had in commit; none when it was not there.
func enforceMarksAt(projDir, commit, file string) []lint.EnforceMark {
	data, err := enforceGit(projDir, "show", commit+":./"+file)
	if err != nil {
		return nil
	}
	return lint.ParseEnforceMarks(file, string(data))
}

// EnforceMarks reads the marks of the versioned files of projDir as they are
// now, and writes nothing: a read-only server answers with it too. An error
// means the code could not be read, and then nothing is enforced.
func EnforceMarks(projDir string) ([]lint.EnforceMark, error) {
	marks, _, err := scanEnforceMarks(projDir)
	return marks, err
}

func scanEnforceMarks(projDir string) ([]lint.EnforceMark, []string, error) {
	files, err := enforceGrep(projDir, "")
	if err != nil {
		return nil, nil, fmt.Errorf("read the %s marks: %w", lint.EnforceMarkWord, err)
	}
	return readEnforceMarks(projDir, files), files, nil
}

// enforceHead is the commit of projDir, "" for a repository with none.
func enforceHead(projDir string) string {
	if head, err := gitback.HeadSHA(projDir); err == nil {
		return head // no process to start: a hook asks this
	}
	head, _ := enforceGit(projDir, "rev-parse", "--verify", "-q", "HEAD") // projDir below the root of its repository
	return strings.TrimSpace(string(head))
}

// cachedEnforceMarks is EnforceMarks for who asks often. It reads every file
// only when the commit changed since the last full reading; otherwise only the
// files that had a mark, so one that went away is seen at once and a new one
// waits for the next commit. Without save it writes nothing.
func cachedEnforceMarks(cacheDir, projDir string, save bool) ([]lint.EnforceMark, error) {
	if c := loadEnforceCache(cacheDir, projDir); c.Commit != "" && c.Commit == enforceHead(projDir) {
		return readEnforceMarks(projDir, c.Files), nil
	}
	if !save {
		return EnforceMarks(projDir)
	}
	return refreshEnforceMarks(cacheDir, projDir)
}

// refreshEnforceMarks is EnforceMarks that keeps the reading, and which marks
// went away since the last one.
func refreshEnforceMarks(cacheDir, projDir string) ([]lint.EnforceMark, error) {
	c := loadEnforceCache(cacheDir, projDir)
	marks, files, err := scanEnforceMarks(projDir)
	if err != nil {
		return nil, err
	}
	now := map[string]string{}
	for _, m := range marks {
		now[m.ID] = m.File
	}
	gone := map[string]string{}
	for id, file := range c.Gone {
		if now[id] == "" {
			gone[id] = file
		}
	}
	base := "" // where this branch left the last reading; read only for a mark that is not here
	for id, file := range c.Seen {
		if now[id] != "" {
			continue
		}
		if base == "" {
			base = c.Commit
			if out, err := enforceGit(projDir, "merge-base", c.Commit, "HEAD"); err == nil {
				base = strings.TrimSpace(string(out))
			}
		}
		if base == c.Commit || slices.ContainsFunc(enforceMarksAt(projDir, base, file), func(m lint.EnforceMark) bool { return m.ID == id }) {
			gone[id] = file
		}
	}
	_ = saveEnforceCache(cacheDir, projDir, enforceCache{Commit: enforceHead(projDir), Files: files, Seen: now, Gone: gone}) // unsaved: the next call reads it all again
	return marks, nil
}

// EnforceFindings is the lint of the marks: one that cites a note or decision
// that is not in force, and a note that lost its check. The second is said
// once, so the caller prints what it gets.
func EnforceFindings(cacheDir, repoDir, projDir string) ([]lint.Finding, error) {
	marks, err := refreshEnforceMarks(cacheDir, projDir)
	if err != nil {
		return nil, nil // not a repository: there is no code to read
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, err
	}
	decisions, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return nil, err
	}
	c := loadEnforceCache(cacheDir, projDir)
	out := lint.EnforceFindings(marks, c.Gone, notes, decisions)
	if len(c.Gone) > 0 {
		c.Gone = nil
		_ = saveEnforceCache(cacheDir, projDir, c)
	}
	return out, nil
}

// How a mark stands (F-0754): only EnforceChecked, on a mark that fails before
// the push, takes the note out of what is pushed to the agent.
const (
	EnforceUnchecked = "unchecked" // no other agent tried to break the rule yet
	EnforceChecked   = "checked"   // another agent tried, and every common mistake was caught
	EnforcePassed    = "passed"    // a common mistake went through
	EnforceChanged   = "changed"   // the file or the note changed since the try
)

// Enforcement is one mark of a note or decision with how it stands. State and
// Check are empty for a decision, whose delivery no mark changes.
type Enforcement struct {
	lint.EnforceMark
	State string           `json:"state,omitempty"`
	Check *store.RuleCheck `json:"check,omitempty"`
}

// When says when the check fails.
func (e Enforcement) When() string {
	if e.CI {
		return "CI only"
	}
	return "before the push"
}

// Enforcements picks the marks of id out of marks and says how each stands.
func Enforcements(repoDir, projDir, id string, marks []lint.EnforceMark) []Enforcement {
	var out []Enforcement
	var checks store.RuleChecks
	var text string
	for _, m := range marks {
		if m.ID != id {
			continue
		}
		e := Enforcement{EnforceMark: m}
		if strings.HasPrefix(id, "N-") {
			if out == nil { // an unread record is no record: the note keeps arriving
				checks, _ = store.LoadRuleChecks(repoDir, id)
				text, _ = store.ReviewContentHash(repoDir, "note", id)
			}
			e.State, e.Check = EnforceUnchecked, checks.Of(m.File)
			if k := e.Check; k != nil {
				hash, err := enforceFileHash(projDir, m.File)
				switch {
				case err != nil || hash != k.FileHash || text != k.TextHash:
					e.State = EnforceChanged
				case k.Caught:
					e.State = EnforceChecked
				default:
					e.State = EnforcePassed
				}
			}
		}
		out = append(out, e)
	}
	return out
}

// CoveredNotes are the notes a check enforces: at least one mark of theirs fails
// before the push and stands checked by another agent (F-0754). Nothing pushes
// them to the agent; a link and a search still bring them. Whatever cannot be
// read covers nothing. A hook asks only about the notes it is about to push
// (among, nil for every note), so the code is read only when one of them has a
// check that held. Without save it writes nothing.
func CoveredNotes(cacheDir, repoDir, projDir string, among []string, save bool) map[string]bool {
	ids := slices.DeleteFunc(store.RuleCheckedNotes(repoDir), func(id string) bool {
		if among != nil && !slices.Contains(among, id) {
			return true
		}
		checks, err := store.LoadRuleChecks(repoDir, id)
		if err != nil || !slices.ContainsFunc(checks.Checks, func(c store.RuleCheck) bool { return c.Caught }) {
			return true
		}
		n, err := store.LoadNote(repoDir, id)
		return err != nil || n.State != domain.NoteActive
	})
	if len(ids) == 0 {
		return nil
	}
	marks, err := cachedEnforceMarks(cacheDir, projDir, save)
	if err != nil {
		return nil
	}
	covered := map[string]bool{}
	for _, id := range ids {
		if slices.ContainsFunc(Enforcements(repoDir, projDir, id, marks), func(e Enforcement) bool { return !e.CI && e.State == EnforceChecked }) {
			covered[id] = true
		}
	}
	return covered
}

// enforceFileHash is the hash of the file of a check, the same on a checkout
// that turns line ends into CRLF.
func enforceFileHash(projDir, file string) (string, error) {
	data, err := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(file)))
	if err != nil {
		return "", err
	}
	return enforceHash(data), nil
}

func enforceHash(data []byte) string {
	sum := sha256.Sum256([]byte(strings.ReplaceAll(string(data), "\r\n", "\n")))
	return hex.EncodeToString(sum[:])
}

// EnforceChange is a mark a delivery created, changed or removed.
type EnforceChange struct {
	lint.EnforceMark
	What string `json:"what"` // created, changed or removed
}

// EnforceChanges compares the marks of the checkout with those of commit base.
// A mark whose file changed counts as changed: its check has to be tried again.
func EnforceChanges(projDir, base string) ([]EnforceChange, error) {
	now, err := EnforceMarks(projDir)
	if err != nil {
		return nil, err
	}
	files, err := enforceGrep(projDir, base)
	if err != nil {
		return nil, err
	}
	var before []lint.EnforceMark
	hashes := map[string]string{}
	for _, f := range files {
		data, err := enforceGit(projDir, "show", base+":./"+f)
		if err != nil {
			return nil, err
		}
		hashes[f] = enforceHash(data)
		before = append(before, lint.ParseEnforceMarks(f, string(data))...)
	}
	same := func(m lint.EnforceMark) func(lint.EnforceMark) bool {
		return func(o lint.EnforceMark) bool { return o.ID == m.ID && o.File == m.File }
	}
	var out []EnforceChange
	for _, m := range now {
		if !slices.ContainsFunc(before, same(m)) {
			out = append(out, EnforceChange{m, "created"})
		} else if hash, err := enforceFileHash(projDir, m.File); err != nil || hash != hashes[m.File] {
			out = append(out, EnforceChange{m, "changed"})
		}
	}
	for _, m := range before {
		if !slices.ContainsFunc(now, same(m)) {
			out = append(out, EnforceChange{m, "removed"})
		}
	}
	return out, nil
}
