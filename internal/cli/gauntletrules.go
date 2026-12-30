package cli

import (
	"path"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
)

// bundleRules is the rules block of the critic's bundle for the files of its
// diff (F-0780), and the ids of the notes it lists.
func bundleRules(ctx projCtx, diff artifactDiff) (gauntlet.Rules, []string, error) {
	unique, err := uniqueNameIn(ctx.projDir, diff.tree)
	if err != nil {
		return gauntlet.Rules{}, nil, err
	}
	found, err := app.RulesForFiles(filepath.Dir(ctx.repoDir), ctx.repoDir, ctx.projDir, diff.paths, gauntlet.MaxRules, diff.tree == "", unique)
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

// uniqueNameIn says whether a bare file name is one file under dir in tree, a
// ref, or among the tracked files of the checkout when tree is "". The files are
// listed once and with no time budget: a name given up on is a rule left out.
func uniqueNameIn(dir, tree string) (func(string) bool, error) {
	var files []string
	if tree == "" {
		tracked, err := gauntlet.TrackedFiles(dir)
		if err != nil {
			return nil, err
		}
		files = tracked
	} else {
		prefix, err := gauntlet.RepoPrefix(dir)
		if err != nil {
			return nil, err
		}
		listed, err := gauntlet.TreeFiles(dir, tree, prefix)
		if err != nil {
			return nil, err
		}
		for _, f := range listed {
			files = append(files, f.Path)
		}
	}
	count := map[string]int{}
	for _, f := range files {
		count[path.Base(f)]++
	}
	return func(name string) bool { return count[name] == 1 }, nil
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
