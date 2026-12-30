package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/mdlink"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// noteCiteTimeout bounds the git grep of a command that takes a note out
// (F-0725 crit. 6).
var noteCiteTimeout = 5 * time.Second // a test shortens it

// NoteCite is one place that cites notes: a "path:line" of the project, or the
// id of a live document of the backend.
type NoteCite struct {
	Where string
	IDs   []string
}

// NoteCitations is who still cites the notes that leave. An unread side says
// nothing about who cites them.
type NoteCitations struct {
	IDs                    []string // the notes that leave, in canonical form
	Project, Backend       string   // the folders read: the project's and the backend clone's
	Subfolder              bool     // the project is a folder of its repository
	Code, Docs             []NoteCite
	CodeUnread, DocsUnread bool
}

// WhoCites reads who still cites ids, in the versioned files of the project and
// in the live documents of the backend (F-0725). It writes no document.
func WhoCites(repoDir, projDir string, ids []string) NoteCitations {
	canon := make([]string, len(ids))
	for i, id := range ids {
		canon[i] = mdlink.CanonicalID(id)
	}
	out := NoteCitations{IDs: canon, Project: projDir, Backend: repoDir}
	ctx, cancel := context.WithTimeout(context.Background(), noteCiteTimeout) // one deadline for git
	defer cancel()
	rev := exec.CommandContext(ctx, "git", "-C", projDir, "rev-parse", "--show-prefix")
	rev.WaitDelay = time.Second // a child of git holding the pipe
	done := telemetry.Git()
	prefix, _ := rev.Output() // no repository: unread below
	done()
	out.Subfolder = strings.TrimSpace(string(prefix)) != ""
	var err error
	out.Code, err = noteCiteLines(ctx, projDir, canon)
	out.CodeUnread = err != nil
	by := map[string][]string{}
	cite := func(doc string, ids ...string) {
		for _, id := range ids {
			if !slices.Contains(canon, doc) && !slices.Contains(by[doc], id) { // a note that leaves does not count
				by[doc] = append(by[doc], id)
			}
		}
	}
	docs, err := liveCiting(repoDir, canon)
	out.DocsUnread = err != nil
	for _, id := range canon {
		for _, doc := range docs[id] {
			cite(doc, id)
		}
	}
	if err := citeUnindexed(repoDir, canon, cite); err != nil {
		out.DocsUnread = true
	}
	for doc, cited := range by {
		slices.Sort(cited)
		out.Docs = append(out.Docs, NoteCite{doc, cited})
	}
	slices.SortFunc(out.Docs, func(a, b NoteCite) int { return strings.Compare(a.Where, b.Where) })
	return out
}

// AddSuccessor adds the note that takes the place, written after the reading,
// when its own text cites one that leaves.
func (c *NoteCitations) AddSuccessor(who string, text ...string) {
	if cited := citedIDs([]byte(strings.Join(text, "\n")), c.IDs); len(cited) > 0 {
		c.Docs = append(c.Docs, NoteCite{who, cited})
	}
}

// citeUnindexed reads what the search index does not hold and still cites: the
// gist of each active note, which reaches agents, and every errata, which lint
// reads whatever the state of its entity.
func citeUnindexed(repoDir string, ids []string, cite func(doc string, ids ...string)) error {
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return err
	}
	for _, n := range notes {
		if n.State == domain.NoteActive {
			cite(n.ID, citedIDs([]byte(n.Gist), ids)...)
		}
	}
	errata, err := filepath.Glob(filepath.Join(repoDir, "content", "errata", "*.md"))
	if err != nil {
		return err
	}
	for _, path := range errata {
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		cite(strings.TrimSuffix(filepath.Base(path), ".md"), citedIDs(text, ids)...)
	}
	return nil
}
