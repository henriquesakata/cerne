package app

import (
	"cmp"
	"slices"

	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
)

// maxIdeaNotice caps the ids an IdeaNotice names.
const maxIdeaNotice = 5

// IdeaNotice says that active ideas are about the subject of a query (F-0809).
// An idea is raw material, not checked knowledge (F-0312), so it is announced
// beside an answer and never enters it.
type IdeaNotice struct {
	IDs     []string `json:"ids"` // the closest ones, up to maxIdeaNotice
	Total   int      `json:"total"`
	Command string   `json:"command"` // opens the first; the others open the same way
}

// RelatedIdeas is the notice for query, nil outside a knowledge project or with
// no idea alike: one with two of the query's words in its title or body, or
// with the only word the query has. A failure to read them never fails the
// answer they stand beside.
func RelatedIdeas(projDir, repoDir, query string) *IdeaNotice {
	want := index.SubjectStems(query)
	if len(want) == 0 || !project.KnowledgeProject(projDir) {
		return nil
	}
	ideas, err := ListIdeas(repoDir, IdeaFilter{})
	if err != nil {
		return nil
	}
	shared := map[string]int{}
	var ids []string
	for _, i := range ideas {
		n := 0
		for w := range index.SubjectStems(i.Title + " " + i.Body) {
			if want[w] {
				n++
			}
		}
		if n >= min(2, len(want)) {
			shared[i.ID] = n
			ids = append(ids, i.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	slices.SortStableFunc(ids, func(a, b string) int { return cmp.Compare(shared[b], shared[a]) })
	return &IdeaNotice{ids[:min(len(ids), maxIdeaNotice)], len(ids), "cerne show " + ids[0]}
}
