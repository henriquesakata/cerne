package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// PathNote is an active note that cites a file (F-0366). Score is 3 when the
// note cites the whole repo-relative path, 2 for a suffix with at least one
// directory, 1 for the bare file name (only when that name is unique); a note
// declaring the file in an edit: trigger (F-0457) scores 5 for the exact path
// and 4 for a <dir>/** glob. Gist is the note's gist (F-0459), "" when it has
// none or its entity cannot be read.
type PathNote struct {
	ID, Title  string
	Gist       string
	Score      int
	Unreviewed bool // an agent wrote it and no person kept it (F-0622)
	inTitle    bool // the cited path is in the title (round 2: prominence)
	mentions   int  // citations of it in the body
	updated    time.Time
}

// Declared reports a note that declares the path in an edit: trigger: its score
// is above every citation's.
func (n PathNote) Declared() bool { return n.Score > 3 }

// NotesForPath lists the active notes citing rel (slash-separated, relative to
// the repository root), most specific first; within a tier, the note citing it
// in its title first, then by number of mentions, then newest first. It reads
// only the local index and the clone, honors ctx, and treats a missing index, a
// busy index or an expired ctx as "no notes" (the work-gate hook must never
// fail an edit over them). uniqueName says whether a bare file name is tracked
// exactly once in the repository; it is asked lazily, only when a note cites
// the bare name and nothing more specific, and nil means never. A file at the
// repository root has no directory to cite, so it is name-only.
func NotesForPath(ctx context.Context, cacheDir, repoDir, rel string, uniqueName func(string) bool) ([]PathNote, error) {
	out, err := notesForPath(ctx, cacheDir, repoDir, rel, uniqueName)
	if err != nil && (errors.Is(err, index.ErrBusy) || ctx.Err() != nil) {
		return nil, nil
	}
	return out, err
}

// notesForPath is NotesForPath that says when the index could not be read
// (index.ErrBusy) instead of answering with no note.
func notesForPath(ctx context.Context, cacheDir, repoDir, rel string, uniqueName func(string) bool) ([]PathNote, error) {
	rel = strings.Trim(filepath.ToSlash(rel), "/")
	if rel == "" {
		return nil, nil
	}
	out, err := citingNotes(ctx, cacheDir, repoDir, rel, uniqueName)
	if err != nil {
		return nil, err
	}
	if out, err = addTriggeredNotes(ctx, cacheDir, repoDir, rel, out); err != nil {
		return nil, err
	}
	sortPathNotes(out)
	return out, nil
}

// citingNotes is the active notes whose title or body cite rel.
func citingNotes(ctx context.Context, cacheDir, repoDir, rel string, uniqueName func(string) bool) ([]PathNote, error) {
	cands := map[string]int{} // phrase -> score
	parts := strings.Split(rel, "/")
	base := parts[len(parts)-1]
	if len(parts) > 1 {
		cands[rel] = 3
		for i := 1; i < len(parts)-1; i++ {
			cands[strings.Join(parts[i:], "/")] = 2
		}
	}
	cands[base] = 1 // name-only: needs uniqueName, asked lazily below
	phrases := make([]string, 0, len(cands))
	for p := range cands {
		phrases = append(phrases, p)
	}
	hits, err := index.PhraseNotes(ctx, filepath.Join(cacheDir, "index.db"), phrases)
	if err != nil {
		return nil, err
	}
	uniq := -1 // memo: -1 unasked, 0 no, 1 yes
	unique := func() bool {
		if uniq < 0 {
			uniq = 0
			if uniqueName != nil && uniqueName(base) {
				uniq = 1
			}
		}
		return uniq == 1
	}
	var out []PathNote
	for _, h := range hits {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		best := 0
		for p, sc := range cands {
			if sc > best && (citesPath(h.Body, p) || citesPath(h.Title, p)) {
				best = sc
			}
		}
		if best == 0 || best == 1 && !unique() {
			continue
		}
		// Prominence of the cited path within the winning tier.
		inTitle, mentions := false, 0
		for p, sc := range cands {
			if sc == best {
				inTitle = inTitle || citesPath(h.Title, p)
				mentions = max(mentions, countCites(h.Body, p))
			}
		}
		pn := PathNote{ID: h.ID, Title: h.Title, Score: best, inTitle: inTitle, mentions: mentions}
		if n, err := store.LoadNote(repoDir, h.ID); err == nil {
			pn.updated, pn.Gist, pn.Unreviewed = n.UpdatedAt, n.Gist, NoteUnreviewed(repoDir, n)
		}
		out = append(out, pn)
	}
	return out, nil
}

// NotesDeclaring lists, for each of rels, the active notes that declare it in
// an edit: trigger, most specific first (F-0823): a note that only cites the
// path is not among them. The index is read once, and one that is missing,
// busy or past ctx is no note, as in NotesForPath.
func NotesDeclaring(ctx context.Context, cacheDir, repoDir string, rels []string) ([][]PathNote, error) {
	out := make([][]PathNote, len(rels))
	trigs, err := index.NoteTriggers(ctx, filepath.Join(cacheDir, "index.db"))
	if err != nil {
		if errors.Is(err, index.ErrBusy) || ctx.Err() != nil {
			return out, nil
		}
		return nil, err
	}
	for i, rel := range rels {
		if ctx.Err() != nil {
			break
		}
		out[i] = addTriggered(trigs, repoDir, rel, nil)
		sortPathNotes(out[i])
	}
	return out, nil
}

// addTriggeredNotes adds to out the notes that declare rel in an edit: trigger.
func addTriggeredNotes(ctx context.Context, cacheDir, repoDir, rel string, out []PathNote) ([]PathNote, error) {
	trigs, err := index.NoteTriggers(ctx, filepath.Join(cacheDir, "index.db"))
	if err != nil {
		return nil, err
	}
	return addTriggered(trigs, repoDir, rel, out), nil
}

// addTriggered is addTriggeredNotes with the triggers already read.
func addTriggered(trigs []index.TriggerHit, repoDir, rel string, out []PathNote) []PathNote {
	// Declared edit: triggers (F-0457) rank above any citation: 5 for an exact
	// path, 4 for <dir>/**. A note both declaring and citing keeps the best.
	for _, tr := range trigs {
		sc := domain.PathTriggerScore(tr.Trig, rel)
		if sc == 0 {
			continue
		}
		sc += 3
		if i := slices.IndexFunc(out, func(p PathNote) bool { return p.ID == tr.ID }); i >= 0 {
			out[i].Score = max(out[i].Score, sc)
			continue
		}
		pn := PathNote{ID: tr.ID, Title: tr.Title, Score: sc}
		if n, err := store.LoadNote(repoDir, tr.ID); err == nil {
			pn.updated, pn.Gist, pn.Unreviewed = n.UpdatedAt, n.Gist, NoteUnreviewed(repoDir, n)
		}
		out = append(out, pn)
	}
	return out
}

// sortPathNotes puts the most specific first (NotesForPath).
func sortPathNotes(out []PathNote) {
	slices.SortFunc(out, func(a, b PathNote) int {
		if a.Score != b.Score {
			return b.Score - a.Score
		}
		if a.inTitle != b.inTitle {
			if a.inTitle {
				return -1
			}
			return 1
		}
		if a.mentions != b.mentions {
			return b.mentions - a.mentions
		}
		if c := b.updated.Compare(a.updated); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
}

// citesPath reports whether text contains p as a whole path token: the FTS
// phrase also matches tokens that co-occur by chance, and a bare name must not
// match inside a longer one ("prerelease.sh").
func citesPath(text, p string) bool { return countCites(text, p) > 0 }

// countCites is the number of whole-token citations of p in text.
func countCites(text, p string) int {
	n := 0
	for from := 0; ; {
		i := strings.Index(text[from:], p)
		if i < 0 {
			return n
		}
		i += from
		end := i + len(p)
		if leftBoundary(text, i) && (end == len(text) || !pathChar(text[end]) || text[end] == '.' && (end+1 == len(text) || !pathChar(text[end+1]))) {
			n++
		}
		from = i + len(p)
	}
}

// leftBoundary: the match at i starts a path token. A '/' before it means the
// text cites a longer path ("other/src/app.go"), except "./".
func leftBoundary(text string, i int) bool {
	if i == 0 {
		return true
	}
	if c := text[i-1]; c == '/' {
		return i >= 2 && text[i-2] == '.' && (i == 2 || !pathChar(text[i-3]))
	} else {
		return !pathChar(c)
	}
}

func pathChar(b byte) bool {
	return b == '_' || b == '-' || b == '.' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}
