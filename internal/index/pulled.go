package index

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/telemetry"
)

// RebuiltAt is when the index at dbPath was last built whole; ok false when it
// does not say.
func RebuiltAt(dbPath string) (time.Time, bool) {
	db, err := openDB(dbPath)
	if err != nil {
		return time.Time{}, false
	}
	defer db.Close()
	var v string
	if db.QueryRow(`SELECT value FROM meta WHERE key = 'rebuilt_at'`).Scan(&v) != nil {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339, v)
	return at, err == nil
}

// SameEntities reports whether the index at dbPath holds exactly the entities
// of the clone at repoDir, works included, told by their file names: no entity
// is read (F-0805).
func SameEntities(repoDir, dbPath string) bool {
	defer telemetry.IndexWork(false)()
	want, err := entityFiles(repoDir)
	if err != nil {
		return false
	}
	db, err := openDB(dbPath)
	if err != nil {
		return false
	}
	defer db.Close()
	rows, err := db.Query(`SELECT entity_id FROM docs UNION SELECT work_id FROM works_fts`)
	if err != nil {
		return false
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) != nil {
			return false
		}
		got = append(got, id)
	}
	slices.Sort(got)
	return rows.Err() == nil && slices.Equal(got, want)
}

// entityFiles are the ids collectRows and collectWorkRows would read, sorted:
// the entity files of each indexed kind and the lessons pages.
func entityFiles(repoDir string) ([]string, error) {
	var ids []string
	add := func(dir, ext, prefix string) error {
		entries, err := os.ReadDir(filepath.Join(repoDir, filepath.FromSlash(dir)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, e := range entries {
			if name, ok := strings.CutSuffix(e.Name(), ext); ok && !e.IsDir() {
				ids = append(ids, prefix+name)
			}
		}
		return nil
	}
	for _, kind := range []string{"features", "decisions", "references", "runbooks", "notes", "historicals", "research", "caveats", "works"} {
		if err := add("entities/"+kind, ".json", ""); err != nil {
			return nil, err
		}
	}
	if err := add("content/wiki/lessons", ".md", LessonsPrefix); err != nil {
		return nil, err
	}
	slices.Sort(ids)
	return ids, nil
}
