package cli

import (
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
)

// bundleRules is the rules block of the critic's bundle for the files of its
// diff (F-0780), and the ids of the notes it lists.
func bundleRules(ctx projCtx, diff artifactDiff) (gauntlet.Rules, []string, error) {
	found, err := app.RulesForFiles(filepath.Dir(ctx.repoDir), ctx.repoDir, ctx.projDir, diff.paths, gauntlet.MaxRules, diff.tree == "")
	if err != nil {
		return gauntlet.Rules{}, nil, err
	}
	rules := gauntlet.Rules{More: found.More, Covered: found.Covered}
	var ids []string
	for _, n := range found.Listed {
		rules.Lines = append(rules.Lines, ruleLine(n))
		ids = append(ids, n.ID)
	}
	return rules, ids, nil
}

// ruleLine is one note of the block on one line: id, title, the mark of one no
// person reviewed (F-0622) and its gist.
func ruleLine(n app.PathNote) string {
	line := "- " + n.ID + " — " + flatTitle(n.Title)
	if n.Unreviewed {
		line += app.UnreviewedMark
	}
	if g := flatTitle(n.Gist); g != "" {
		line += " — " + capRunes(g, domain.GistMax)
	}
	return line
}
