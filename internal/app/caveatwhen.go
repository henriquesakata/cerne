package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// CaveatsForCommand lists the active caveats declaring a bash: trigger that
// matches command (F-0699), by id. Like NotesForCommand it reads the local
// index plus the clone for the hits only, honors ctx, and treats a missing or
// busy index, or an expired ctx, as "no caveats". A hit whose entity is no
// longer active (the index trails the clone) is left out.
func CaveatsForCommand(ctx context.Context, cacheDir, repoDir, command string) ([]store.Caveat, error) {
	if strings.TrimSpace(command) == "" {
		return nil, nil
	}
	return caveatsMatching(ctx, cacheDir, repoDir, func(trig string) bool { return domain.CommandTriggerWords(trig, command) > 0 })
}

// CaveatsForPath lists the active caveats declaring an edit: trigger that
// matches one of rels (slash-separated, relative to the repository root), by id.
func CaveatsForPath(ctx context.Context, cacheDir, repoDir string, rels ...string) ([]store.Caveat, error) {
	var paths []string
	for _, rel := range rels {
		if rel = strings.Trim(filepath.ToSlash(rel), "/"); rel != "" {
			paths = append(paths, rel)
		}
	}
	if len(paths) == 0 {
		return nil, nil
	}
	return caveatsMatching(ctx, cacheDir, repoDir, func(trig string) bool {
		return slices.ContainsFunc(paths, func(rel string) bool { return domain.PathTriggerScore(trig, rel) > 0 })
	})
}

func caveatsMatching(ctx context.Context, cacheDir, repoDir string, match func(string) bool) ([]store.Caveat, error) {
	trigs, err := index.CaveatTriggers(ctx, filepath.Join(cacheDir, "index.db"))
	if err != nil {
		if errors.Is(err, index.ErrBusy) || ctx.Err() != nil {
			return nil, nil
		}
		return nil, err
	}
	var ids []string
	for _, tr := range trigs {
		if match(tr.Trig) && !slices.Contains(ids, tr.ID) {
			ids = append(ids, tr.ID)
		}
	}
	slices.Sort(ids)
	var out []store.Caveat
	for _, id := range ids {
		if c, err := store.LoadCaveat(repoDir, id); err == nil && c.State == domain.CaveatActive {
			out = append(out, c)
		}
	}
	if ctx.Err() != nil {
		return nil, nil
	}
	return out, nil
}
