// Package models is the user-level model catalog (F-0311): the single source of
// truth for which models exist, how they read, which effort levels each accepts
// and how each is offered. Two layers resolve it — a baseline embedded in the
// binary (works offline and on first boot) and a global file in the user's
// profile (hand-editable, fed by the refresh). Pure: no network, no project.
package models

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// FileName is the global layer's file inside the user-level config dir.
const FileName = "models.json"

// Visibility values: current entries lead the menu, legacy ones live in a
// submenu (still selectable), delisted ones are never offered but still resolve
// a label for history (a result stamped years ago must keep reading).
const (
	Current  = "current"
	Legacy   = "legacy"
	Delisted = "delisted"
)

var (
	// ErrEmpty: the global file exists but holds nothing.
	ErrEmpty = errors.New("model catalog file is empty")
	// ErrMalformed: the global file is not a valid catalog.
	ErrMalformed = errors.New("model catalog file is malformed")
)

// Entry is one model. Efforts is the closed set the model accepts — the menu
// offers exactly these, never a combination the provider would refuse.
type Entry struct {
	ID            string   `json:"id"`
	Label         string   `json:"label,omitempty"`
	Provider      string   `json:"provider,omitempty"`
	Efforts       []string `json:"efforts,omitempty"`
	DefaultEffort string   `json:"default_effort,omitempty"`
	Visibility    string   `json:"visibility,omitempty"`
	Weights       *Weights `json:"weights,omitempty"`
	// Unlisted is the refresh's mark that the provider's last listing lacked
	// this model: it resolves to delisted while set, and a listing that brings
	// the model back clears it — so the baseline/hand visibility underneath is
	// never overwritten by availability (C1). Never served: merge folds it.
	Unlisted bool `json:"unlisted,omitempty"`
}

// Catalog is a whole layer or the resolved catalog. UpdatedAt is written by
// the refresh (the 24h window reads it). PreferredProvider is the chat's
// provider choice, global like the catalog itself. Criterion 6 (no listing →
// the baseline is the authority) needs no flag: delisting only ever happens
// inside a successful listing.
type Catalog struct {
	UpdatedAt         time.Time `json:"updated_at,omitzero"`
	PreferredProvider string    `json:"preferred_provider,omitempty"`
	DefaultModel      string    `json:"default_model,omitempty"`
	Entries           []Entry   `json:"entries"`
}

//go:embed baseline.json
var baselineJSON []byte

// Baseline returns a fresh copy of the embedded catalog (callers may mutate it).
func Baseline() Catalog {
	var c Catalog
	if err := json.Unmarshal(baselineJSON, &c); err != nil {
		panic("models: embedded baseline is invalid: " + err.Error())
	}
	return c
}

// Find returns the entry for id.
func (c Catalog) Find(id string) (Entry, bool) {
	for _, e := range c.Entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// Load resolves the catalog from the global file in dir over the baseline. A
// non-nil warn means the global layer was unusable (absent, empty, malformed)
// and the baseline alone is served — the caller logs it, nothing breaks.
func Load(dir string) (cat Catalog, warn error) {
	base := Baseline()
	layer, err := readLayer(dir)
	if err != nil {
		return base, err
	}
	return merge(base, layer), nil
}

// readLayer reads the typed global layer (no baseline merge). An absent file
// yields an error wrapping fs.ErrNotExist.
func readLayer(dir string) (Catalog, error) {
	path := filepath.Join(dir, FileName)
	data, err := os.ReadFile(path)
	if err != nil {
		return Catalog{}, err
	}
	return parseLayer(path, data)
}

// parseLayer validates a global file's bytes into a typed layer.
func parseLayer(path string, data []byte) (Catalog, error) {
	if strings.TrimSpace(string(data)) == "" {
		return Catalog{}, fmt.Errorf("%w: %s", ErrEmpty, path)
	}
	var c Catalog
	if err := json.Unmarshal(data, &c); err != nil {
		return Catalog{}, fmt.Errorf("%w: %s: %v", ErrMalformed, path, err)
	}
	for _, e := range c.Entries {
		switch {
		case e.ID == "":
			return Catalog{}, fmt.Errorf("%w: %s: entry without id", ErrMalformed, path)
		case e.Weights != nil && !e.Weights.priced():
			return Catalog{}, fmt.Errorf("%w: %s: %s has weights with a rate missing", ErrMalformed, path, e.ID)
		case e.Visibility != "" && e.Visibility != Current && e.Visibility != Legacy && e.Visibility != Delisted:
			return Catalog{}, fmt.Errorf("%w: %s: %s has visibility %q", ErrMalformed, path, e.ID, e.Visibility)
		}
	}
	return c, nil
}

// layerMu serializes every read-modify-write of the global file inside this
// process (provider PUT, refresh), so neither loses the other's write.
// ponytail: in-process only — two cerne processes writing in the same instant
// can still lose one write; an advisory file lock on models.json is the
// upgrade if that ever shows up. Writes are atomic, so a reader never sees half
// a file either way.
var layerMu sync.Mutex

// layerFile is the global file as its author wrote it. The file is
// hand-edited, so a program write touches only the keys it owns: unknown
// fields, an explicit "efforts": [] and untouched entries all survive.
type layerFile struct {
	typed   Catalog
	doc     map[string]json.RawMessage
	entries []json.RawMessage
}

// readLayerFile loads the global file for a read-modify-write: absent is an
// empty file; empty or malformed is an error, so it is never overwritten.
func readLayerFile(dir string) (layerFile, error) {
	f := layerFile{doc: map[string]json.RawMessage{}}
	path := filepath.Join(dir, FileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if f.typed, err = parseLayer(path, data); err != nil {
		return f, err
	}
	if err := json.Unmarshal(data, &f.doc); err != nil {
		return f, fmt.Errorf("%w: %s: %v", ErrMalformed, path, err)
	}
	if raw := f.doc["entries"]; raw != nil {
		if err := json.Unmarshal(raw, &f.entries); err != nil {
			return f, fmt.Errorf("%w: %s: %v", ErrMalformed, path, err)
		}
	}
	return f, nil
}

// set writes one top-level key.
func (f *layerFile) set(key string, v any) {
	f.doc[key], _ = json.Marshal(v)
}

// patch edits the entry for id through fn, creating {"id": id} when the file
// has none. An entry left holding only its id is dropped: it no longer says
// anything the baseline does not.
func (f *layerFile) patch(id string, fn func(m map[string]json.RawMessage)) {
	idJSON, _ := json.Marshal(id)
	for i, raw := range f.entries {
		var m map[string]json.RawMessage
		var got string
		if json.Unmarshal(raw, &m) != nil || json.Unmarshal(m["id"], &got) != nil || got != id {
			continue
		}
		fn(m)
		if len(m) == 1 {
			f.entries = slices.Delete(f.entries, i, i+1)
			return
		}
		f.entries[i], _ = json.Marshal(m)
		return
	}
	m := map[string]json.RawMessage{"id": idJSON}
	fn(m)
	if len(m) > 1 {
		raw, _ := json.Marshal(m)
		f.entries = append(f.entries, raw)
	}
}

// save writes the file atomically (temp file + rename), so a reader in
// another process never sees half a file.
func (f layerFile) save(dir string) error {
	if f.entries == nil {
		f.entries = []json.RawMessage{}
	}
	f.set("entries", f.entries)
	data, err := json.MarshalIndent(f.doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, FileName+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, FileName))
}

// SetPreferredProvider records the chat's provider choice in the global layer
// at dir — global like the catalog, so it survives a restart and reaches every
// project. A malformed file is left alone (error), never overwritten.
func SetPreferredProvider(dir, provider string) error {
	layerMu.Lock()
	defer layerMu.Unlock()
	f, err := readLayerFile(dir)
	if err != nil {
		return err
	}
	f.set("preferred_provider", provider)
	return f.save(dir)
}

// merge resolves layer over base: an id present in both takes the layer's
// non-empty fields (a hand edit carries only what it changes); ids only in the
// layer are appended. Document fields come from the layer when set.
func merge(base, layer Catalog) Catalog {
	out := base
	out.Entries = append([]Entry(nil), base.Entries...)
	at := make(map[string]int, len(out.Entries))
	for i, e := range out.Entries {
		at[e.ID] = i
	}
	for _, e := range layer.Entries {
		i, ok := at[e.ID]
		if !ok {
			at[e.ID] = len(out.Entries)
			out.Entries = append(out.Entries, e)
			continue
		}
		cur := &out.Entries[i]
		if e.Label != "" {
			cur.Label = e.Label
		}
		if e.Provider != "" {
			cur.Provider = e.Provider
		}
		if e.Efforts != nil {
			cur.Efforts = e.Efforts
		}
		if e.Weights != nil {
			cur.Weights = e.Weights
		}
		if e.DefaultEffort != "" {
			cur.DefaultEffort = e.DefaultEffort
		}
		if e.Visibility != "" {
			cur.Visibility = e.Visibility
		}
		cur.Unlisted = e.Unlisted
	}
	for i := range out.Entries {
		if out.Entries[i].Unlisted {
			out.Entries[i].Visibility = Delisted
			out.Entries[i].Unlisted = false
		}
		if out.Entries[i].Visibility == "" {
			out.Entries[i].Visibility = Current
		}
		if out.Entries[i].Label == "" {
			out.Entries[i].Label = out.Entries[i].ID
		}
	}
	out.UpdatedAt = layer.UpdatedAt
	out.PreferredProvider = layer.PreferredProvider
	if layer.DefaultModel != "" {
		out.DefaultModel = layer.DefaultModel
	}
	return out
}
