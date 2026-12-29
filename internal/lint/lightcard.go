package lint

import (
	"os"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// LightCard reports whether card id is of level light (F-0779): the level line
// of the spec the person approved, or of the current spec when no approved
// copy exists. An epic never is — the short cycle is a card's. An unreadable
// spec is no level, so every check stays.
func LightCard(repoDir, id string) bool {
	if domain.IsEpicID(id) {
		return false
	}
	spec, err := os.ReadFile(store.ApprovedSpecPath(repoDir, id))
	if err != nil {
		spec, err = os.ReadFile(filepath.Join(repoDir, "content", "features", id, "spec.md"))
	}
	if err != nil {
		return false
	}
	level, _ := doccheck.SpecLevel(spec)
	return level == "leve"
}
