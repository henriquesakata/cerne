package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// The file reminder of a shell command (F-0823): the notes that declare a file
// the command writes, by the same table, list and log as the edit tool's.

// fileNotesMax is how many file notes one command shows.
const fileNotesMax = 3

// statPath answers domain.WrittenPaths about the disk.
func statPath(p string) (isDir, exists bool) {
	info, err := os.Stat(p)
	return err == nil && info.IsDir(), err == nil
}

// checkoutRel is the path of the file abs inside the checkout that holds it,
// when that checkout is of the same project as projDir (its .cernerc says so).
func checkoutRel(projDir, abs string) (string, bool) {
	cfg, root, err := project.LoadConfig(filepath.Dir(abs))
	if err != nil {
		return "", false
	}
	if realPath(root) != realPath(projDir) {
		own, _, err := project.LoadConfig(projDir)
		if err != nil || own.ProjectID != cfg.ProjectID {
			return "", false
		}
	}
	rel, err := filepath.Rel(realPath(root), realPath(abs))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// writtenInProject are the files of the project command writes, run from cwd.
func writtenInProject(projDir, cwd, command string) []string {
	home, _ := os.UserHomeDir()
	var rels []string
	for _, abs := range domain.WrittenPaths(command, cwd, home, statPath) {
		if rel, ok := checkoutRel(projDir, abs); ok && !slices.Contains(rels, rel) {
			rels = append(rels, rel)
		}
	}
	return rels
}

// filePick is what one written file has to say: the notes to show, and how many
// more of it the agent has not had.
type filePick struct {
	rel   string
	shown []app.PathNote
	rest  int
}

// shellFileNotesBlock is the file reminder of a command: the caveats of the
// files it writes, then a block per file with up to fileNotesMax notes in all.
// given is what this answer already carries. One deadline covers every file,
// and past it no note is shown nor marked.
func shellFileNotesBlock(cacheDir, repoDir, projDir string, in hookInput, command, suffix string, given map[string]bool) (string, []string) {
	rels := writtenInProject(projDir, in.CWD, command)
	if len(rels) == 0 {
		return "", nil
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "index.db")); err != nil {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), notesBudget)
	defer cancel()
	sess, agent := in.SessionID, in.AgentID
	caveats := fileCaveatsBlock(ctx, cacheDir, repoDir, sess, agent, rels, suffix, given)
	if !project.NotesOnEdit(projDir) {
		return caveats, nil
	}
	picks, declared := pickFileNotes(ctx, cacheDir, repoDir, projDir, sess, agent, rels, given)
	if ctx.Err() != nil {
		return caveats, nil
	}
	// No usable session id: dedup is impossible, and the same notes on every
	// write are worse than silence.
	if app.MarkFileNotesSeen(cacheDir, sess, agent, append(shownIDs(picks), declared...)) != nil {
		return caveats, nil
	}
	block, ids := renderFilePicks(cacheDir, projDir, sess, agent, suffix, picks)
	return joinBlocks(caveats, block), ids
}

// fileCaveatsBlock is the caveats of rels the agent has not had (F-0699).
func fileCaveatsBlock(ctx context.Context, cacheDir, repoDir, sess, agent string, rels []string, suffix string, given map[string]bool) string {
	seen := app.SeenFileNotes(cacheDir, sess, agent)
	for id := range given {
		seen[id] = true
	}
	return caveatsBlock(ctx, cacheDir, seen, func(ids []string) error {
		return app.MarkFileNotesSeen(cacheDir, sess, agent, ids)
	}, suffix, func(ctx context.Context) ([]store.Caveat, error) {
		return app.CaveatsForPath(ctx, cacheDir, repoDir, rels...)
	})
}

// pickFileNotes chooses, file by file, the notes to show: declared by the file,
// left by the table and not had by this agent. declared are the ones this
// answer already carries that a written file declares: the agent has them now.
func pickFileNotes(ctx context.Context, cacheDir, repoDir, projDir, sess, agent string, rels []string, given map[string]bool) (picks []filePick, declared []string) {
	found, err := app.NotesDeclaring(ctx, cacheDir, repoDir, rels)
	if err != nil || ctx.Err() != nil {
		return nil, nil
	}
	id := func(n app.PathNote) string { return n.ID }
	var all []string
	for _, notes := range found {
		all = append(all, itemsOf(notes, id)...)
	}
	if len(all) == 0 {
		return nil, nil
	}
	covered := app.CoveredNotes(cacheDir, repoDir, projDir, all, true)
	had := app.SeenFileNotes(cacheDir, sess, agent)
	left := fileNotesMax
	for i, rel := range rels {
		if left == 0 {
			break
		}
		if len(found[i]) == 0 {
			continue
		}
		held, _ := heldNotes(cacheDir, repoDir, sess, agent, rel, app.ByEdit, itemsOf(found[i], id), covered,
			func(string) string { return "path:" + rel })
		var fresh []app.PathNote
		for _, n := range found[i] {
			switch {
			case given[n.ID]:
				declared = append(declared, n.ID)
				had[n.ID] = true
			case !had[n.ID] && !held[n.ID] && !covered[n.ID]:
				fresh = append(fresh, n)
			}
		}
		if len(fresh) == 0 {
			continue
		}
		shown := firstThree(repoDir, fresh, id, helpedOn(rel))
		shown = shown[:min(left, len(shown))]
		left -= len(shown)
		for _, n := range shown {
			had[n.ID] = true
		}
		picks = append(picks, filePick{rel, shown, len(fresh) - len(shown)})
	}
	return picks, declared
}

// helpedOn takes the contexts of an answer about the file rel, or a folder it
// is in.
func helpedOn(rel string) func(context string) bool {
	return func(c string) bool {
		p, ok := strings.CutPrefix(c, "path:")
		return ok && domain.PathTriggerScore("edit:"+p, rel) > 0
	}
}

func shownIDs(picks []filePick) []string {
	var ids []string
	for _, p := range picks {
		for _, n := range p.shown {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

// renderFilePicks records the deliveries and writes a block per file.
func renderFilePicks(cacheDir, projDir, sess, agent, suffix string, picks []filePick) (string, []string) {
	if len(picks) == 0 {
		return "", nil
	}
	mark := project.UnreviewedMark(projDir)
	var blocks []string
	for _, p := range picks {
		var b strings.Builder
		fmt.Fprintf(&b, "cerne notes on %s%s:", p.rel, suffix)
		var ids []string
		for _, n := range p.shown {
			ids = append(ids, n.ID)
			b.WriteString(noteLine(n.ID, n.Title, n.Gist, n.Unreviewed && mark))
		}
		if p.rest > 0 {
			fmt.Fprintf(&b, "\n(+%d: cerne note list --when %s)", p.rest, shellArg("edit:"+p.rel))
		}
		app.RecordHookDeliveries(cacheDir, time.Now(), app.DeliveryEdit, p.rel, sess, agent, ids, nil)
		blocks = append(blocks, b.String())
	}
	return joinBlocks(blocks...), shownIDs(picks)
}
