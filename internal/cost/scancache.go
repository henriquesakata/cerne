package cost

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/henriquesakata/cerne/internal/version"
)

// The scan cache (B-0184) keeps each transcript's fileScan, so a call reads
// only what is new. It is derived and deletable, and it never makes a command
// fail: anything it cannot vouch for is read again.
//
// ponytail: a rewrite in place that keeps both fingerprinted blocks and only
// adds bytes is not seen (hash the whole prefix if one ever happens), and the
// entries of pruned transcripts stay on disk (a sweep when they weigh).
const (
	// scanDir is its own directory of the project cache: cost/ is listed for
	// snapshots, and the released cerne of the hooks reads it (N-0134).
	scanDir = "scan"
	// scanFormat is bumped by hand when what a scan holds or means changes.
	scanFormat = "1"
	printBlock = 64 << 10
)

// scanTag names the parser that wrote an entry. A build without a release
// version adds the binary itself, so a rebuilt parser never reads the old
// build's scans.
var scanTag = sync.OnceValue(func() string {
	tag := scanFormat + " " + version.Version
	if version.Version != "dev" && !strings.Contains(version.Version, "dirty") {
		return tag
	}
	if exe, err := os.Executable(); err == nil {
		if st, err := os.Stat(exe); err == nil {
			tag += fmt.Sprintf(" %d %d", st.Size(), st.ModTime().UnixNano())
		}
	}
	return tag
})

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// scanEntry is one transcript's cache file: the scan of its complete lines, up
// to Offset, and what tells whether the file still begins with them.
type scanEntry struct {
	Tag     string
	Size    int64
	ModTime int64
	Offset  int64
	Print   [sha256.Size]byte
	Scan    fileScan
}

// loadedScan is one transcript file as the fold takes it. kind is read on
// every call: the .meta.json can appear after the transcript.
type loadedScan struct {
	kind string
	scan fileScan
	err  error
}

// loadSessions scans the files of sessions, GOMAXPROCS at a time, each
// session's in its files' order. cacheDir "" keeps nothing.
func loadSessions(cacheDir string, sessions []string, files map[string][]tfile) map[string][]loadedScan {
	type job struct {
		sess string
		f    tfile
		out  *loadedScan
	}
	out := make(map[string][]loadedScan, len(sessions))
	var jobs []job
	for _, sess := range sessions {
		out[sess] = make([]loadedScan, len(files[sess]))
		for i, f := range files[sess] {
			jobs = append(jobs, job{sess, f, &out[sess][i]})
		}
	}
	parallel(len(jobs), func(i int) {
		j := jobs[i]
		j.out.kind = agentType(j.f.abs)
		j.out.scan, j.out.err = loadScan(cacheDir, j.sess, j.f)
	})
	return out
}

// foldedSession is one session's messages and ticks.
type foldedSession struct {
	msgs  []msg
	ticks []tick
	err   error
}

// foldSessions is readSession over each session with the scans kept in
// cacheDir. A session's fold depends on no other, so they run side by side.
func foldSessions(cacheDir string, sessions []string, files map[string][]tfile) map[string]foldedSession {
	scans := loadSessions(cacheDir, sessions, files)
	folds := make([]foldedSession, len(sessions))
	parallel(len(sessions), func(i int) {
		f := &folds[i]
		f.msgs, f.ticks, f.err = foldSession(sessions[i], files[sessions[i]], scans[sessions[i]])
	})
	out := make(map[string]foldedSession, len(sessions))
	for i, sess := range sessions {
		out[sess] = folds[i]
	}
	return out
}

// parallel calls fn(0..n-1) across GOMAXPROCS goroutines and waits.
func parallel(n int, fn func(int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), n) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				fn(i)
			}
		})
	}
	wg.Wait()
}

// loadScan is the scan of sess's file f: the cached one, when the file still
// begins with what it read, plus the lines after it. An untouched file is not
// even opened.
func loadScan(cacheDir, sess string, f tfile) (fileScan, error) {
	var path string
	var e scanEntry
	hit := false
	if cacheDir != "" {
		path = scanPath(cacheDir, sess, f.rel)
		e, hit = readScanEntry(path)
	}
	if hit && e.Offset == e.Size { // opening the file is what a warm call would mostly wait for
		if st, err := os.Stat(f.abs); err == nil && st.Size() == e.Size && st.ModTime().UnixNano() == e.ModTime {
			return e.Scan, nil
		}
	}
	file, err := os.Open(f.abs)
	if err != nil {
		return fileScan{}, err
	}
	defer file.Close()
	st, err := file.Stat() // before reading: nothing past this size is read or recorded
	if err != nil {
		return fileScan{}, err
	}
	size, mtime := st.Size(), st.ModTime().UnixNano()
	if !hit || !e.prefixOf(file, size, mtime) {
		e = scanEntry{Size: -1}
	}
	stale := e.Size != size || e.ModTime != mtime
	var partial []byte // an unterminated last line: counted, never recorded
	err = linesOf(io.NewSectionReader(file, e.Offset, size-e.Offset), func(line []byte) {
		if line[len(line)-1] != '\n' {
			partial = line
			return
		}
		e.Offset += int64(len(line))
		e.Scan.add(line, sess, f.rel)
	})
	if err != nil {
		return fileScan{}, err
	}
	e.Scan.Role.settle()
	if stale && path != "" {
		e.Tag, e.Size, e.ModTime = scanTag(), size, mtime
		if e.Print, err = fingerprint(file, e.Offset); err == nil {
			writeScanEntry(path, e)
		}
	}
	if partial != nil {
		e.Scan.add(partial, sess, f.rel)
		e.Scan.Role.settle()
	}
	return e.Scan, nil
}

// prefixOf says whether file, now size bytes long, still begins with what e
// read: untouched, or grown with the fingerprinted blocks intact.
func (e scanEntry) prefixOf(file io.ReaderAt, size, mtime int64) bool {
	if size <= e.Size {
		return size == e.Size && mtime == e.ModTime
	}
	print, err := fingerprint(file, e.Offset)
	return err == nil && print == e.Print
}

// fingerprint hashes the first and the last 64 KB of file's first n bytes.
func fingerprint(file io.ReaderAt, n int64) ([sha256.Size]byte, error) {
	block := min(n, printBlock)
	h := sha256.New()
	for _, off := range []int64{0, n - block} {
		if _, err := io.Copy(h, io.NewSectionReader(file, off, block)); err != nil {
			return [sha256.Size]byte{}, err
		}
	}
	return [sha256.Size]byte(h.Sum(nil)), nil
}

// scanPath names the entry of sess's file rel.
func scanPath(cacheDir, sess, rel string) string {
	sum := sha256.Sum256([]byte(sess + "\x00" + rel))
	return filepath.Join(cacheDir, scanDir, hex.EncodeToString(sum[:16]))
}

// readScanEntry reads an entry this build wrote; a missing, damaged or foreign
// one is no entry.
func readScanEntry(path string) (scanEntry, bool) {
	var e scanEntry
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) < 4 || binary.LittleEndian.Uint32(raw) != crc32.Checksum(raw[4:], castagnoli) {
		return e, false
	}
	if gob.NewDecoder(bytes.NewReader(raw[4:])).Decode(&e) != nil || e.Tag != scanTag() {
		return scanEntry{}, false
	}
	return e, true
}

// writeScanEntry writes e atomically. A failure is ignored: the next call
// reads the transcript again.
func writeScanEntry(path string, e scanEntry) {
	buf := bytes.NewBuffer(make([]byte, 4))
	if gob.NewEncoder(buf).Encode(e) != nil {
		return
	}
	raw := buf.Bytes()
	binary.LittleEndian.PutUint32(raw, crc32.Checksum(raw[4:], castagnoli))
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "*.tmp") // 0600
	if err != nil {
		return
	}
	_, werr := tmp.Write(raw)
	if cerr := tmp.Close(); werr != nil || cerr != nil || os.Rename(tmp.Name(), path) != nil {
		os.Remove(tmp.Name())
	}
}
