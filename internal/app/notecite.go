package app

import (
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/mdlink"
)

// noteCiteTimeout bounds the git grep of a command that takes a note out
// (F-0725 crit. 6).
const noteCiteTimeout = 5 * time.Second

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
	out := NoteCitations{IDs: canon}
	var err error
	out.Code, err = noteCiteLines(projDir, canon, noteCiteTimeout)
	out.CodeUnread = err != nil
	docs, err := liveCiting(repoDir, canon)
	out.DocsUnread = err != nil
	by := map[string][]string{}
	for _, id := range canon {
		for _, doc := range docs[id] {
			if !slices.Contains(canon, doc) { // it leaves too
				by[doc] = append(by[doc], id)
			}
		}
	}
	for doc, cited := range by {
		out.Docs = append(out.Docs, NoteCite{doc, cited})
	}
	slices.SortFunc(out.Docs, func(a, b NoteCite) int { return strings.Compare(a.Where, b.Where) })
	return out
}
