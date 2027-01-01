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
// only what is new: one file per session (F-0826), as opening a file is what a
// warm call mostly waits for. It is derived and deletable, and it never makes a
// command fail: anything it cannot vouch for is read again.
//
// ponytail: a rewrite in place that keeps both fingerprinted blocks and only
// adds bytes is not seen (hash the whole prefix if one ever happens), and the
// files of pruned sessions stay on disk (a sweep when they weigh).
const (
	// scanDir is its own directory of the project cache: cost/ is listed for
	// snapshots, and the released cerne of the hooks reads it (N-0134).
	scanDir = "scan"
	// scanFormat is bumped by hand when what a scan holds or means changes.
	scanFormat = "2"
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

// sessionScans is one session's cache file: the encoded scanEntry of each of
// its transcripts, by rel. Each is encoded by itself, so a long session's are
// decoded side by side and only the one that grew is encoded again.
type sessionScans map[string]encodedScan

// scanEntry is what is kept of one transcript: the scan of its complete lines,
// up to Offset, and what tells whether the file still begins with them.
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
		sess int
		f    tfile
		out  *loadedScan
		kept encodedScan // what the cache is to keep of it
		read bool        // whether that is new
	}
	out := make(map[string][]loadedScan, len(sessions))
	var jobs []job
	for i, sess := range sessions {
		out[sess] = make([]loadedScan, len(files[sess]))
		for k, f := range files[sess] {
			jobs = append(jobs, job{sess: i, f: f, out: &out[sess][k]})
		}
	}
	kept := make([]sessionScans, len(sessions))
	if cacheDir != "" {
		parallel(len(sessions), func(i int) { kept[i] = readScans(scanPath(cacheDir, sessions[i])) })
	}
	parallel(len(jobs), func(i int) {
		j := &jobs[i]
		j.kept = kept[j.sess][j.f.rel]
		j.out.kind = agentType(j.f.abs)
		var fresh encodedScan
		j.out.scan, fresh, j.out.err = loadScan(j.kept, sessions[j.sess], j.f, cacheDir != "")
		if fresh != nil {
			j.kept, j.read = fresh, true
		}
	})
	grown := map[int]sessionScans{}
	for _, j := range jobs {
		if j.read {
			grown[j.sess] = sessionScans{}
		}
	}
	for _, j := range jobs {
		if s := grown[j.sess]; s != nil && j.kept != nil {
			s[j.f.rel] = j.kept
		}
	}
	for i, s := range grown {
		if kept[i] == nil {
			dropOldScans(cacheDir, sessions[i], s)
		}
		writeScans(scanPath(cacheDir, sessions[i]), s)
	}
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

// countMsgs is how many messages the folds hold.
func countMsgs(folds map[string]foldedSession) (n int) {
	for _, f := range folds {
		n += len(f.msgs)
	}
	return n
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

// loadScan is the scan of sess's file f: the one in kept, when the file still
// begins with what it read, plus the lines after it. An untouched file is not
// even opened. fresh is the entry to keep from now on, nil when it is kept as it
// was or keep is false.
func loadScan(kept encodedScan, sess string, f tfile, keep bool) (scan fileScan, fresh encodedScan, err error) {
	e, hit := kept.decode()
	if hit && e.Offset == e.Size { // opening the file is what a warm call would mostly wait for
		if st, err := os.Stat(f.abs); err == nil && st.Size() == e.Size && st.ModTime().UnixNano() == e.ModTime {
			return e.Scan, nil, nil
		}
	}
	file, err := os.Open(f.abs)
	if err != nil {
		return fileScan{}, nil, err
	}
	defer file.Close()
	st, err := file.Stat() // before reading: nothing past this size is read or recorded
	if err != nil {
		return fileScan{}, nil, err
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
		return fileScan{}, nil, err
	}
	e.Scan.Role.settle()
	if stale && keep {
		e.Tag, e.Size, e.ModTime = scanTag(), size, mtime
		if e.Print, err = fingerprint(file, e.Offset); err == nil {
			fresh = e.encode()
		}
	}
	if partial != nil {
		e.Scan.add(partial, sess, f.rel)
		e.Scan.Role.settle()
	}
	return e.Scan, fresh, nil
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

// scanPath names sess's cache file.
func scanPath(cacheDir, sess string) string {
	sum := sha256.Sum256([]byte(sess))
	return filepath.Join(cacheDir, scanDir, hex.EncodeToString(sum[:16]))
}

// dropOldScans removes the files that hold the transcripts of s one by one, as
// the cache did before F-0826.
func dropOldScans(cacheDir, sess string, s sessionScans) {
	for rel := range s {
		_ = os.Remove(scanPath(cacheDir, sess+"\x00"+rel))
	}
}

// encodedScan is a scanEntry as the cache file holds it.
type encodedScan []byte

// decode is the entry, when this build wrote it.
func (b encodedScan) decode() (e scanEntry, ok bool) {
	if gob.NewDecoder(bytes.NewReader(b)).Decode(&e) != nil || e.Tag != scanTag() {
		return scanEntry{}, false
	}
	return e, true
}

// encode is nil when e cannot be kept.
func (e scanEntry) encode() encodedScan {
	var buf bytes.Buffer
	if gob.NewEncoder(&buf).Encode(e) != nil {
		return nil
	}
	return buf.Bytes()
}

// readScans reads a session's cache file; nil when it is missing or damaged.
func readScans(path string) sessionScans {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) < 4 || binary.LittleEndian.Uint32(raw) != crc32.Checksum(raw[4:], castagnoli) {
		return nil
	}
	var s sessionScans
	if gob.NewDecoder(bytes.NewReader(raw[4:])).Decode(&s) != nil {
		return nil
	}
	return s
}

// writeScans writes s atomically. A failure is ignored: the next call reads the
// transcripts again.
func writeScans(path string, s sessionScans) {
	buf := bytes.NewBuffer(make([]byte, 4))
	if gob.NewEncoder(buf).Encode(s) != nil {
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
