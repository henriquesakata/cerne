package server

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// followedBy lists the research that declare a Follows link to id; never nil,
// so the JSON is [] and not null.
func followedBy(all []store.Research, id string) []store.ResearchLink {
	out := []store.ResearchLink{}
	for _, r := range all {
		for _, l := range r.Follows {
			if l.ID == id {
				out = append(out, store.ResearchLink{ID: r.ID, Relation: l.Relation})
			}
		}
	}
	return out
}

// researchListItem is one row of GET /api/research: the research without its
// body, its source count and the research that follow it.
type researchListItem struct {
	store.Research
	Sources    int                  `json:"sources"`
	FollowedBy []store.ResearchLink `json:"followed_by"`
}

// handleResearchList serves GET /api/research (F-0549): every research, newest
// first (the order of `cerne research list`), without the body.
func handleResearchList(w http.ResponseWriter, repoDir string) {
	all, err := store.LoadAllResearch(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	refs, err := store.LoadAllReferences(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	nsrc := map[string]int{}
	for _, ref := range refs {
		for _, id := range ref.Informs {
			nsrc[id]++
		}
	}
	items := make([]researchListItem, 0, len(all))
	for _, r := range all {
		items = append(items, researchListItem{r, nsrc[r.ID], followedBy(all, r.ID)})
	}
	slices.SortStableFunc(items, func(a, b researchListItem) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	writeJSON(w, http.StatusOK, struct {
		Research []researchListItem `json:"research"`
	}{items})
}

// handleResearchDetail serves GET /api/research/{id}: the research, its body
// and errata, the references that inform it and the research that follow it.
func handleResearchDetail(w http.ResponseWriter, repoDir, projDir, id string) {
	r, err := store.LoadResearch(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("research not found"))
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	doc, err := readContentDoc(repoDir, "research", id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	errata, err := store.LoadErrata(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	sources, err := app.ReferencesInforming(repoDir, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	if sources == nil {
		sources = []store.Reference{}
	}
	all, err := store.LoadAllResearch(repoDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writes, err := app.EntityWrites(repoDir, id) // F-0670: never null
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Research   store.Research              `json:"research"`
		Doc        string                      `json:"doc"`
		Errata     string                      `json:"errata"` // additive corrections (F-0751); "" when none
		Sources    []store.Reference           `json:"sources"`
		FollowedBy []store.ResearchLink        `json:"followed_by"`
		Writes     []app.DocWrite              `json:"writes"`
		BaseRefs   map[string]app.CitedBaseDoc `json:"base_refs,omitempty"` // F-0766
	}{r, doc, errata, sources, followedBy(all, id), writes, app.CitedBaseDocs(projDir, doc, errata)})
}
