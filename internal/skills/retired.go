package skills

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/hooks"
)

// retiredName is the skill merged into cerne-authoring (F-0758). Its folder is
// deleted from a project only when every check of retiredReason holds:
// deleting cannot be undone, so any doubt keeps it.
const retiredName = "cerne-self-learning"

// StatusKept marks a retired folder left in place; Result.Note says why and
// how to remove it. Never StatusSkipped: the agent does have the guide.
const StatusKept Status = "kept"

// retiredSums are the sha256 of every SKILL.md cerne published as
// cerne-self-learning, in any agent's folder. TestRetiredHashesCoverKnown
// ties them to refresh's known contents (which imports this package).
var retiredSums = []string{
	"314f50b7f930dc549b6bd4b8870acb7782c7c0fbf5b6fc2e0016b7a27eef8a65",
	"433c56c9ae61a4fd045114076725d4df59a7a0991c46272bbe839a27ace1ca8b",
	"4b7fc732ab4d32be8e95d2b28e12e270803fb3617f4d153f359ba5a85a3eb725",
	"e649431fe7827eafa794ed12991ac99abc9336bc25ab7eafea6094fbc986efd0",
	"ef8c402506816992990ebb38f9516ed1a0c39ab134f4815a9c58a593b0be318f",
}

// RetiredSums returns the published hashes of the retired skill.
func RetiredSums() []string { return slices.Clone(retiredSums) }

// RetiredFolder is one cerne-self-learning folder found in a project. Reason
// is why it stays, "" when it may be removed; Command removes it by hand.
type RetiredFolder struct {
	Agent   hooks.Provider
	Path    string // project-relative, slash-separated
	Reason  string
	Command string
}

// Retired reads the retired skill's folders of Claude Code, Cursor and
// Copilot. It is the one place that decides whether one may go.
func Retired(projDir string) []RetiredFolder {
	var out []RetiredFolder
	for _, p := range []hooks.Provider{hooks.ProviderClaude, hooks.ProviderCursor, hooks.ProviderCopilot} {
		root := ".claude/skills"
		if p != hooks.ProviderClaude {
			root = targets[p].skillsDir
		}
		rel := root + "/" + retiredName
		// Only a plain "not there" drops it: any other error is reported.
		if _, err := os.Lstat(filepath.Join(projDir, filepath.FromSlash(rel))); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		out = append(out, readRetired(projDir, p, rel))
	}
	return out
}

func readRetired(projDir string, p hooks.Provider, rel string) RetiredFolder {
	f := RetiredFolder{Agent: p, Path: rel, Command: "rm -r " + rel}
	tracked, gitErr := trackedByGit(projDir, rel)
	if tracked {
		f.Command = "git rm -r " + rel
	}
	switch link, reason := symlinkOnPath(projDir, rel+"/SKILL.md"), contentReason(filepath.Join(projDir, filepath.FromSlash(rel))); {
	case link != "":
		f.Reason = link + " is a symlink"
	case reason != "":
		f.Reason = reason
	case tracked:
		f.Reason = "it is tracked by git"
	case readOnly(filepath.Join(projDir, filepath.FromSlash(rel))):
		f.Reason, f.Command = "the folder is read-only", "chmod u+w "+rel+" && "+f.Command
	case gitErr != nil:
		f.Reason = "cannot tell whether git tracks it (" + gitErr.Error() + ")"
	case nestedRepo(projDir, rel):
		f.Reason = "it is inside another git repository"
	case !guideCurrent(GuideDir(projDir, p)):
		f.Reason = "the " + guideName + " this agent reads is not this cerne's version"
	}
	return f
}

// contentReason is why the folder's content is not a published, untouched
// copy, "" when it is one.
func contentReason(dir string) string {
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return "it is not a folder cerne can read"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "cannot read it (" + err.Error() + ")"
	}
	if len(entries) != 1 || entries[0].Name() != "SKILL.md" {
		return "it holds more than SKILL.md, or not that file"
	}
	file := filepath.Join(dir, "SKILL.md")
	if fi, err := os.Lstat(file); err != nil || !fi.Mode().IsRegular() {
		return "SKILL.md is not a regular file"
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return "cannot read SKILL.md (" + err.Error() + ")"
	}
	sum := sha256.Sum256(raw)
	if !slices.Contains(retiredSums, hex.EncodeToString(sum[:])) {
		return "SKILL.md is not a version cerne published"
	}
	return ""
}

// readOnly reports a folder whose files its owner may not delete. Calling it
// removable would ask for a cerne update that can never finish.
func readOnly(dir string) bool {
	fi, err := os.Stat(dir)
	return err == nil && fi.Mode().Perm()&0o200 == 0
}

// trackedByGit reports whether git tracks rel. The path is resolved first:
// from a relative or symlinked projDir the walk up would miss the repository
// and read a tracked folder as untracked.
func trackedByGit(projDir, rel string) (bool, error) {
	abs, err := filepath.Abs(projDir)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return false, err
	}
	tracked, err := gitback.Tracked(abs, []string{rel})
	if !errors.Is(err, gitback.ErrNotRepo) {
		return len(tracked) > 0, err
	}
	// A broken .git (no HEAD, a worktree of a moved repository) also reads as
	// "not a repository", and it may track the folder.
	for dir := abs; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, fs.ErrNotExist) {
			return false, errors.New("cannot open the git repository at " + dir)
		}
		if dir == filepath.Dir(dir) {
			return false, nil
		}
	}
}

// nestedRepo reports a .git below projDir on the way to rel: that repository's
// index, not the one trackedByGit read, says what is versioned there.
func nestedRepo(projDir, rel string) bool {
	cur := projDir
	for _, c := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, c)
		if _, err := os.Lstat(filepath.Join(cur, ".git")); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}

// guideCurrent reports whether root holds cerne-authoring exactly as this
// binary has it. Unlike skillCurrent, a file it cannot read is not current.
func guideCurrent(root string) bool {
	s := authoringSkill()
	same := func(rel, content string) bool {
		b, err := os.ReadFile(filepath.Join(root, s.Name, filepath.FromSlash(rel)))
		return err == nil && bytes.Equal(b, []byte(content))
	}
	for _, r := range s.References {
		if !same(r.RelPath, r.Content) {
			return false
		}
	}
	return same("SKILL.md", s.Content)
}

// pruneRetired removes the retired folders of the agents a delivery just
// wrote the guide for, and reports the ones it keeps.
func pruneRetired(projDir string, agents ...hooks.Provider) []Result {
	var out []Result
	for _, f := range Retired(projDir) {
		if slices.Contains(agents, f.Agent) {
			out = append(out, removeRetiredFolder(projDir, f))
		}
	}
	return out
}

// removeRetiredFolder reads the folder again and deletes it if it still may go.
func removeRetiredFolder(projDir string, f RetiredFolder) Result {
	f = readRetired(projDir, f.Agent, f.Path)
	res := Result{Skill: retiredName, Path: f.Path, Status: StatusKept}
	if f.Agent != hooks.ProviderClaude { // "" is how Claude Code's results read
		res.Agent = f.Agent
	}
	if f.Reason == "" {
		if err := deleteSkillOnly(filepath.Join(projDir, filepath.FromSlash(f.Path))); err != nil {
			f.Reason = "could not delete it (" + err.Error() + ")"
		} else {
			res.Status, res.Note = StatusRemoved, "merged into "+guideName
			return res
		}
	}
	res.Note = f.Reason + " — merged into " + guideName + "; to remove it by hand: " + f.Command
	return res
}

// deleteSkillOnly deletes SKILL.md and then the folder only if that emptied
// it: never a recursive delete, so a file that just appeared survives.
func deleteSkillOnly(dir string) error {
	if err := os.Remove(filepath.Join(dir, "SKILL.md")); err != nil {
		return err
	}
	return os.Remove(dir)
}
