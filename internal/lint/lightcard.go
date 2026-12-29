package lint

import (
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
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

// OwesNoRecord reports that card id's result, as given, owes no Gauntlet record
// and carries none: the card is light and its spec's bar is exempt (F-0779).
// Whoever reads the record reads it as exempt. An empty result is no result.
func OwesNoRecord(repoDir, id string, result []byte) bool {
	return len(result) > 0 && len(gauntletSections(StripHTMLComments(result))) == 0 && lightExempt(repoDir, id, specOf(repoDir, id))
}

// lightExempt is the rule behind it: a light card whose bar has no round to run.
func lightExempt(repoDir, id string, spec []byte) bool {
	return doccheck.BarExempt(spec) && LightCard(repoDir, id)
}

// missingSections is doccheck.MissingSections of the document at rel, less what
// a light card's result does not owe (F-0779): it owes the Result and the
// Acceptance, and the Gauntlet when the card's bar has a name.
func missingSections(repoDir, rel string, data []byte, kind doclang.Kind, l doclang.Lang) []string {
	missing := doccheck.MissingSections(data, kind, l)
	id := path.Base(path.Dir(rel))
	if kind != doclang.Result || !LightCard(repoDir, id) {
		return missing
	}
	owed := []string{doclang.Section(kind, "Result", l), doclang.Section(kind, "Acceptance", l)}
	if doccheck.BarNamed(specOf(repoDir, id)) {
		owed = append(owed, doclang.Section(kind, "Gauntlet", l))
	}
	return slices.DeleteFunc(missing, func(s string) bool { return !slices.Contains(owed, s) })
}
