package materialize

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/store"
)

func decisionMeta(d store.Decision) okfMeta {
	return okfMeta{Type: "decision", Title: d.Title, Timestamp: okfTime(d.UpdatedAt)}
}

func runbookMeta(rb store.Runbook) okfMeta {
	return okfMeta{Type: "runbook", Title: rb.Title, Timestamp: okfTime(rb.UpdatedAt)}
}

func noteMeta(n store.Note) okfMeta {
	return okfMeta{Type: "note", Title: n.Title, Timestamp: okfTime(n.UpdatedAt), Informs: n.Informs}
}

func referenceMeta(r store.Reference) okfMeta {
	return okfMeta{Type: "reference", Title: r.Title, Timestamp: okfTime(r.UpdatedAt), Resource: r.URL, External: r.External, Informs: r.Informs}
}

// entryKinds are the kinds of entity projected into .docs/current/<kind>/.
var entryKinds = []string{"features", "decisions", "notes", "references", "runbooks"}

// Renewal brings the .docs/ copies of what a command wrote up to the backend,
// as a pull would, without reading the rest of it (F-0805). Add takes the text
// while the clone holds the write; Apply puts it under .docs/ later, when the
// clone may be elsewhere. Close removes what Add staged; with nothing to stage
// no temporary folder is made.
type Renewal struct {
	stage   string
	fresh   map[string]string // rel -> manifest hash
	blocks  map[string]string // rel -> errata block
	from    map[string][]byte // rel -> the text the first write started from; none when the text is all the command's own
	own     map[string]bool   // rels whose text is all the command's own
	touched map[string]bool   // rels whose text or errata were written, not only their entity
	ids     map[string]bool   // entities written
	files   []string          // wiki pages and images written
}

// NewRenewal is an empty one.
func NewRenewal() *Renewal {
	return &Renewal{fresh: map[string]string{}, blocks: map[string]string{}, from: map[string][]byte{},
		own: map[string]bool{}, touched: map[string]bool{}, ids: map[string]bool{}}
}

// Close removes the staged files.
func (r *Renewal) Close() { _ = os.RemoveAll(r.stage) }

// Empty reports whether Apply would put or remove nothing under a .docs/ that
// holds manifest.
func (r *Renewal) Empty(manifest map[string]string) bool {
	held := func(rel string) bool { _, ok := manifest[rel]; return ok }
	return len(r.fresh) == 0 && !slices.ContainsFunc(r.files, held) &&
		!slices.ContainsFunc(slices.Collect(maps.Keys(r.ids)), func(id string) bool { return len(rowsOf(manifest, id)) > 0 })
}

// dir is the staging folder, made at the first document staged.
func (r *Renewal) dir() (string, error) {
	if r.stage != "" {
		return r.stage, nil
	}
	var err error
	r.stage, err = os.MkdirTemp("", "cerne-renew-*")
	return r.stage, err
}

// Add stages the documents of what the backend paths name: of each entity, the
// wiki pages and the images. scope is the pull's module; manifest says what
// .docs/ already has of another one. before reads a path as it was before the
// write, nil when the command was given the whole text (--file).
func (r *Renewal) Add(repoDir string, paths []string, before func(path string) ([]byte, bool, error), scope string, okf bool, manifest map[string]string) error {
	seen := map[string]bool{}
	for _, p := range paths {
		parts := strings.Split(p, "/")
		if parts[0] == "content" && len(parts) > 2 && (parts[1] == "wiki" || parts[1] == "assets") {
			rel := strings.TrimPrefix(p, "content/")
			if parts[1] == "assets" {
				rel = "current/" + rel
			}
			r.files, r.own[rel], r.touched[rel] = append(r.files, rel), true, true
			delete(r.fresh, rel)
			body, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(p)))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
			stage, err := r.dir()
			if err != nil {
				return err
			}
			if r.fresh[rel], err = writeFile(stage, rel, body); err != nil {
				return err
			}
			continue
		}
		id := entityOfPath(parts)
		if id == "" || seen[id] {
			continue
		}
		seen[id], r.ids[id] = true, true
		for _, rel := range rowsOf(r.fresh, id) { // an earlier write's
			delete(r.fresh, rel)
			delete(r.blocks, rel)
		}
		if err := r.stageEntity(repoDir, id, scope, len(rowsOf(manifest, id)) > 0, okf); err != nil {
			return err
		}
		for _, rel := range rowsOf(r.fresh, id) {
			if err := r.note(repoDir, rel, id, paths, before, manifest); err != nil {
				return err
			}
		}
	}
	return nil
}

// note records what the write did to the staged document rel of id: the text
// it started from, whether it is all the command's own, whether it changed. A
// document it did not write, which the checkout lacks of a card it has, is
// another machine's and is left to the pull.
func (r *Renewal) note(repoDir, rel, id string, paths []string, before func(string) ([]byte, bool, error), manifest map[string]string) error {
	p := contentPath(rel, id)
	wrote := slices.Contains(paths, p)
	if wrote || r.blocks[rel] != "" && slices.Contains(paths, "content/errata/"+id+".md") {
		r.touched[rel] = true
	}
	var text []byte
	var held bool
	var err error
	switch {
	case !wrote:
		text, err = os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(p)))
		if held = err == nil; errors.Is(err, fs.ErrNotExist) {
			err = nil // a generated index.md: nobody else wrote it
		}
		if held && !r.touched[rel] && strings.HasPrefix(p, "content/features/") && lacks(manifest, id, path.Base(rel)) {
			delete(r.fresh, rel)
			delete(r.blocks, rel)
			return err
		}
	case before != nil:
		text, held, err = before(p)
	}
	if err != nil {
		return err
	}
	if !held {
		r.own[rel] = true
	} else if _, first := r.from[rel]; !first {
		r.from[rel] = text
	}
	return nil
}

// lacks reports a checkout that has the spec of card id and not its document
// name. One with no spec tells nothing: a delivered card shows its result alone.
func lacks(manifest map[string]string, id, name string) bool {
	rows := rowsOf(manifest, id)
	holds := func(name string) bool {
		return slices.ContainsFunc(rows, func(rel string) bool { return path.Base(rel) == name })
	}
	return holds("spec.md") && !holds(name)
}

// Apply renews the copies under docsDir with what was added. A copy that
// differs from manifest is an edit not sent and stays, unless it is one of the
// sent texts, which the command took its own from; a document no longer
// projected leaves. A copy moves only from the text the write started from: over
// another machine's text it would take a base its reader never saw, and the next
// edit would run over that text with no conflict. manifest is updated in place.
// left are the copies that stay without what this command wrote.
func (r *Renewal) Apply(docsDir string, manifest map[string]string, sent [][]byte) (left []string, err error) {
	owned := slices.Clone(r.files)
	for id := range r.ids {
		owned = append(owned, rowsOf(manifest, id)...)
	}
	return r.applyStage(docsDir, sent, owned, manifest)
}

// contentPath is the backend path of the text the .docs/ document rel of id
// shows.
func contentPath(rel, id string) string {
	p := strings.Split(rel, "/")
	if p[1] == "features" {
		return path.Join("content", p[1], id, p[len(p)-1])
	}
	return path.Join("content", p[1], id+".md")
}

// entityOfPath is the id the backend path split in parts belongs to, "" when
// it names no entity.
func entityOfPath(parts []string) string {
	switch {
	case len(parts) == 3 && (parts[0] == "entities" || parts[0] == "content"):
		return strings.TrimSuffix(parts[2], path.Ext(parts[2]))
	case len(parts) == 4 && parts[0] == "content" && parts[1] == "features":
		return parts[2]
	}
	return ""
}

// rowsOf are the manifest entries that are documents of id.
func rowsOf(manifest map[string]string, id string) []string {
	var rows []string
	for rel := range manifest {
		p := strings.Split(rel, "/")
		if len(p) < 3 || p[0] != "current" || !slices.Contains(entryKinds, p[1]) {
			continue
		}
		if name := strings.TrimSuffix(p[2], ".md"); name == id || strings.HasPrefix(name, id+"-") {
			rows = append(rows, rel)
		}
	}
	return rows
}

// stageEntity stages what a pull projects for id, nothing when it projects
// none. kept says the manifest already has it, so the scope does not leave it
// out.
func (r *Renewal) stageEntity(repoDir, id, scope string, kept, okf bool) error {
	for _, kind := range entryKinds {
		if _, err := os.Stat(filepath.Join(repoDir, "entities", kind, id+".json")); err != nil {
			continue
		}
		if kind == "features" {
			return r.stageFeature(repoDir, id, scope, kept, okf)
		}
		title, meta, current, err := entryOf(repoDir, kind, id)
		if err != nil || !current {
			return err
		}
		stage, err := r.dir()
		if err != nil {
			return err
		}
		_, err = copyEntry(repoDir, toDir(stage), kind, id, title, r.fresh, r.blocks, okf, meta, map[string]string{})
		return err
	}
	return nil
}

func (r *Renewal) stageFeature(repoDir, id, scope string, kept, okf bool) error {
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return err
	}
	f.ID = id
	if (scope != "" && f.Module != scope && !kept) || !slices.Contains(contextGroupOrder, f.State) || !featureDocIsCurrent(f, "result.md") {
		return nil
	}
	stage, err := r.dir()
	if err != nil {
		return err
	}
	_, err = copyFeatureDocs(repoDir, toDir(stage), f, okf, r.fresh, r.blocks, map[string]string{})
	return err
}

// entryOf is the title and frontmatter of the single-file entity id of kind,
// and whether a pull projects it.
func entryOf(repoDir, kind, id string) (title string, meta okfMeta, current bool, err error) {
	switch kind {
	case "decisions":
		d, err := store.LoadDecision(repoDir, id)
		return d.Title, decisionMeta(d), err == nil && decisionIsCurrent(d), err
	case "notes":
		n, err := store.LoadNote(repoDir, id)
		return n.Title, noteMeta(n), err == nil && noteIsCurrent(n), err
	case "references":
		ref, err := store.LoadReference(repoDir, id)
		return ref.Title, referenceMeta(ref), err == nil && referenceIsCurrent(ref), err
	}
	rb, err := store.LoadRunbook(repoDir, id)
	return rb.Title, runbookMeta(rb), err == nil && runbookIsCurrent(rb), err
}

// applyStage moves the staged documents over the .docs/ copies that hold no
// unsent edit, and removes the owned ones no longer staged.
func (r *Renewal) applyStage(docsDir string, sent [][]byte, owned []string, manifest map[string]string) (left []string, err error) {
	old, err := store.LoadErrataBlocks(docsDir)
	if err != nil {
		return nil, err
	}
	recorded := maps.Clone(old)
	for _, rel := range slices.Sorted(maps.Keys(r.fresh)) {
		body, err := os.ReadFile(filepath.Join(r.stage, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		stays, err := r.stays(docsDir, rel, body, sent, old[rel], manifest[rel])
		if err != nil {
			return nil, err
		}
		if stays {
			if r.touched[rel] {
				left = append(left, rel)
			}
			continue
		}
		if _, err := writeFile(docsDir, rel, body); err != nil {
			return nil, err
		}
		manifest[rel] = r.fresh[rel]
		delete(recorded, rel)
		if b := r.blocks[rel]; b != "" {
			recorded[rel] = b
		}
	}
	for _, rel := range owned {
		if _, staged := r.fresh[rel]; staged {
			continue
		}
		if stays, err := r.stays(docsDir, rel, nil, sent, old[rel], manifest[rel]); err != nil {
			return nil, err
		} else if stays { // the card left, or has another title
			left = append(left, rel)
			continue
		}
		p := filepath.Join(docsDir, filepath.FromSlash(rel))
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		_ = os.Remove(filepath.Dir(p)) // only an emptied folder goes
		delete(manifest, rel)
		delete(recorded, rel)
	}
	if maps.Equal(old, recorded) {
		return left, nil
	}
	return left, store.SaveErrataBlocks(docsDir, recorded)
}

// stays reports whether the .docs/ copy of rel is left as it is when staged
// (nil: nothing) would replace it: it holds an edit not sent, or not the text
// the write started from. A copy equal to staged or to a text the command was
// given was sent; else the manifest hash want tells, once the errata block
// recorded for it is out.
func (r *Renewal) stays(docsDir, rel string, staged []byte, sent [][]byte, block, want string) (bool, error) {
	body, err := os.ReadFile(filepath.Join(docsDir, filepath.FromSlash(rel)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	same := func(b []byte) bool { return bytes.Equal(b, body) }
	if staged != nil && same(staged) || (staged == nil || r.touched[rel]) && slices.ContainsFunc(sent, same) {
		return false, nil
	}
	if b, err := store.StripErrataBlock(body, block); err == nil {
		body = b
	}
	sum := sha256.Sum256(body)
	if want != hex.EncodeToString(sum[:]) {
		return true, nil
	}
	if staged == nil || r.own[rel] {
		return false, nil
	}
	if b, err := store.StripErrataBlock(staged, r.blocks[rel]); err == nil {
		staged = b
	}
	text := stripFrontmatter(body)
	return !bytes.Equal(text, stripFrontmatter(r.from[rel])) && !bytes.Equal(text, stripFrontmatter(staged)), nil
}
