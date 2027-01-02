package app

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
)

// The test marks kept between calls (F-0822), in the project cache: one file
// per checkout, by path, size and time, and one for the git objects of the
// commits read. Both are recomputable.
const (
	marksDir     = "marks"
	marksExt     = ".marks"
	objectsFile  = "marks-objects.json"
	objectMaxAge = 7 * 24 * time.Hour
)

var (
	readBlobs     = gauntlet.ReadBlobs
	marksNow      = time.Now
	readOnlyCalls atomic.Int32 // calls in progress that may write nothing
)

// ReadOnlyCache stops, until release, every write of what is kept between
// calls: a --read-only MCP server reads it and writes nothing (F-0530 crit. 8).
// The calls are counted because guide runs beside a project call; a writable
// call that overlaps a read-only one only skips a cache write.
func ReadOnlyCache(on bool) (release func()) {
	if !on {
		return func() {}
	}
	readOnlyCalls.Add(1)
	return func() { readOnlyCalls.Add(-1) }
}

// writeCache is the one write of what is kept between calls. Best effort.
func writeCache(dir, name string, data []byte) {
	if readOnlyCalls.Load() == 0 && os.MkdirAll(dir, 0o755) == nil {
		_ = project.WriteFileAtomic(dir, name, data)
	}
}

// ScanProjectTests reads the test marks of the project at projDir under its
// .cernerc test_roots / test_patterns (F-0473), opening only the files that
// changed since they were last read (F-0822).
func ScanProjectTests(projDir string, cfg project.Config) lint.TestIndex {
	return scanCheckout(projDir, cfg, func(r *lint.Reuse) lint.TestIndex {
		return r.ScanTestMarks(projDir, cfg.TestRoots, cfg.TestPatterns)
	})
}

// scanCheckout runs scan over the marks kept for the checkout at projDir and
// keeps what it used. Without a cache, scan gets a nil Reuse and reads all.
func scanCheckout(projDir string, cfg project.Config, scan func(*lint.Reuse) lint.TestIndex) lint.TestIndex {
	cache, stamp, ok := lintReuseAt(cfg)
	if !ok {
		return scan(nil)
	}
	checkout, err := filepath.Abs(projDir) // "." names every worktree
	if err != nil {
		return scan(nil)
	}
	dir := filepath.Join(cache, marksDir)
	name := fmt.Sprintf("%.16x%s", sha256.Sum256([]byte(checkout)), marksExt)
	file, _ := os.ReadFile(filepath.Join(dir, name))
	_, stored, _ := bytes.Cut(file, []byte("\n")) // the first line is the checkout
	r := lint.LoadReuse(stored, stamp)
	idx := scan(r)
	if data, err := r.Encode(); err == nil && !bytes.Equal(data, stored) {
		writeCache(dir, name, slices.Concat([]byte(checkout+"\n"), data))
		dropGoneCheckouts(dir)
	}
	return idx
}

// dropGoneCheckouts removes the marks of the checkouts that no longer exist.
func dropGoneCheckouts(dir string) {
	if readOnlyCalls.Load() > 0 {
		return
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"+marksExt))
	for _, path := range files {
		if _, err := os.Stat(checkoutOf(path)); errors.Is(err, fs.ErrNotExist) {
			_ = os.Remove(path)
		}
	}
}

// checkoutOf is the checkout a marks file names, reading only its first line.
func checkoutOf(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "."
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadString('\n')
	if err != nil {
		return "."
	}
	return strings.TrimSuffix(line, "\n")
}

// storedObjects is the marks of the git objects read, without a file name: the
// same object has another in another tree.
type storedObjects struct {
	Stamp   string
	Objects map[string]objectEntry
}

type objectEntry struct {
	Used  time.Time
	Marks []lint.TestMark
}

// objectMarks is the marks of the test files names, whose contents are the git
// objects beside them, asking git only for the objects not stored. What is
// read depends on the name's extension too (F-0833), so both are the key.
func objectMarks(projDir string, cfg project.Config, names, objects []string) (lint.TestIndex, error) {
	cache, stamp, ok := lintReuseAt(cfg)
	kept := storedObjects{}
	if ok {
		data, _ := os.ReadFile(filepath.Join(cache, objectsFile))
		if json.Unmarshal(data, &kept) != nil || kept.Stamp != stamp {
			kept = storedObjects{}
		}
	}
	if kept.Objects == nil {
		kept = storedObjects{Stamp: stamp, Objects: map[string]objectEntry{}}
	}
	keys := make([]string, len(objects))
	for i, o := range objects {
		keys[i] = o + path.Ext(names[i])
	}
	changed, err := kept.read(projDir, keys)
	if err != nil {
		return lint.TestIndex{}, err
	}
	var idx lint.TestIndex
	for i, name := range names { // named from the root they were found under, as the disk scan does
		idx.Files++
		for _, m := range kept.Objects[keys[i]].Marks {
			m.File = name
			idx.Marks = append(idx.Marks, m)
		}
	}
	if ok && changed {
		if data, err := json.Marshal(kept); err == nil {
			writeCache(cache, objectsFile, data)
		}
	}
	return idx, nil
}

// read adds the keys (object and extension) not stored yet, marks the others
// used and drops what went objectMaxAge unused; changed says whether any of
// that happened.
func (s storedObjects) read(projDir string, keys []string) (changed bool, err error) {
	now := marksNow()
	var missing []string
	for _, o := range keys {
		e, ok := s.Objects[o]
		switch {
		case !ok:
			missing = append(missing, o)
		case now.Sub(e.Used) > time.Hour: // not on every call: that is a write each time
			e.Used, changed = now, true
			s.Objects[o] = e
		}
	}
	slices.Sort(missing)
	missing = slices.Compact(missing)
	if len(missing) > 0 {
		objects := make([]string, len(missing))
		for i, k := range missing {
			objects[i], _, _ = strings.Cut(k, ".") // an object id has no dot
		}
		blobs, err := readBlobs(projDir, objects)
		if err != nil {
			return false, err
		}
		for i, o := range missing {
			s.Objects[o] = objectEntry{now, lint.ParseTestMarks(o, string(blobs[i]))}
		}
		changed = true
	}
	for o, e := range s.Objects {
		if now.Sub(e.Used) > objectMaxAge {
			delete(s.Objects, o)
			changed = true
		}
	}
	return changed, nil
}

// deliveryTests is the test marks of the delivery: the checkout's, or those of
// ref's commit, which read nothing of the checkout (F-0592).
func deliveryTests(projDir string, cfg project.Config, ref string) (lint.TestIndex, error) {
	if ref == "" {
		return ScanProjectTests(projDir, cfg), nil
	}
	return scanRefTests(projDir, cfg, ref)
}
