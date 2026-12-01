package importer

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/store"
)

// ImportedSources returns the set of imported_from sources already present in
// the backend's content tree, so a re-run of import can skip them. Documents
// without the frontmatter key (hand-authored) contribute nothing; a missing
// content/ directory yields an empty set.
func ImportedSources(repoDir string) (map[string]bool, error) {
	sources := map[string]bool{}
	err := walkImported(repoDir, func(doc []byte) {
		if src := doccheck.FrontmatterValue(doc, "imported_from"); src != "" {
			sources[src] = true
		}
	})
	return sources, err
}

// importedItemKey identifies an agent-imported item by its origin, kind and
// title; an empty kind and title is the source-only key.
func importedItemKey(source, kind, title string) string {
	return source + "\x00" + kind + "\x00" + normalizeTitle(title)
}

// importedItems returns the (imported_from, normalized title) keys of every
// imported entity, the idempotency unit of the agent path: one source may yield
// several entities, and only some of them may have been applied (F-0500). A
// doc whose entity cannot be loaded for any reason (imported by the case-folder
// convention, orphaned, malformed id, corrupt JSON) contributes the source-only
// key, so every item of that source counts as imported: conservative, never
// duplicates, and the importer never aborts because of it.
func importedItems(repoDir string) (map[string]bool, error) {
	items := map[string]bool{}
	err := walkImported(repoDir, func(doc []byte) {
		src := doccheck.FrontmatterValue(doc, "imported_from")
		if src == "" {
			return
		}
		id := doccheck.FrontmatterValue(doc, "cerne_id")
		if id == "" {
			items[importedItemKey(src, "", "")] = true
			return
		}
		m, kind, err := store.LoadMeta(repoDir, id)
		if err != nil {
			items[importedItemKey(src, "", "")] = true
			return
		}
		items[importedItemKey(src, kind, m.Title)] = true
	})
	return items, err
}

// walkImported calls fn with every markdown document under the backend's
// content tree; a missing content/ directory visits nothing.
func walkImported(repoDir string, fn func(doc []byte)) error {
	root := filepath.Join(repoDir, "content")
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		fn(data)
		return nil
	})
}

// Unimported splits cands into those whose Source is not yet in imported
// (kept, original order preserved) and counts the rest as skipped. It lets a
// re-run of import bring in only the documents added since the last run.
func Unimported(cands []Candidate, imported map[string]bool) (kept []Candidate, skipped int) {
	for _, c := range cands {
		if imported[c.Source] || anyImported(c.Alt, imported) {
			skipped++
			continue
		}
		kept = append(kept, c)
	}
	return kept, skipped
}

func anyImported(srcs []string, imported map[string]bool) bool {
	for _, s := range srcs {
		if imported[s] {
			return true
		}
	}
	return false
}

// importedFiles maps an imported_from topic to the source files its documents
// recorded in imported_files (a Superpowers topic imported from several files).
func importedFiles(repoDir string) (map[string][]string, error) {
	out := map[string][]string{}
	err := walkImported(repoDir, func(doc []byte) {
		src := doccheck.FrontmatterValue(doc, "imported_from")
		list := doccheck.FrontmatterValue(doc, "imported_files")
		if src != "" && list != "" {
			out[src] = strings.Split(list, ",")
		}
	})
	return out, err
}

// NewFiles is an already imported Superpowers topic with files that appeared
// after the import and are therefore not in the backend.
type NewFiles struct {
	Title string
	Files []string
}

// NewFilesOfImported lists, for every candidate whose topic is already imported
// and whose import recorded its files, the files it has now that the import did
// not read. The import does not update a topic: this only tells the human.
func NewFilesOfImported(repoDir string, cands []Candidate, imported map[string]bool) ([]NewFiles, error) {
	recorded, err := importedFiles(repoDir)
	if err != nil {
		return nil, err
	}
	var out []NewFiles
	for _, c := range cands {
		files, ok := recorded[c.Source]
		if !ok || !imported[c.Source] {
			continue // new topic, or imported before files were recorded
		}
		had := map[string]bool{}
		for _, f := range files {
			had[f] = true
		}
		var fresh []string
		for _, f := range c.Alt {
			if !had[f] {
				fresh = append(fresh, f)
			}
		}
		if len(fresh) > 0 {
			out = append(out, NewFiles{Title: c.Title, Files: fresh})
		}
	}
	return out, nil
}
