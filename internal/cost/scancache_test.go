package cost

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
)

// filler is a line cost ignores, long enough to push its neighbours out of the
// 64 KB blocks the cache fingerprints.
var filler = `{"type":"attachment","x":"` + strings.Repeat("a", 70<<10) + `"}`

// rewrite replaces old with repl in p and gives p the mtime.
func rewrite(t *testing.T, p, old, repl string, mtime time.Time) {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(old)) {
		t.Fatalf("%s holds no %q", p, old)
	}
	if err := os.WriteFile(p, bytes.Replace(raw, []byte(old), []byte(repl), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func appendTo(t *testing.T, p, text string) {
	t.Helper()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func mtimeOf(t *testing.T, p string) time.Time {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.ModTime()
}

func oneSession(t *testing.T) Inputs {
	t.Helper()
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(0))
	return in
}

// B-0184: a second call reads nothing it has already read, and after an append
// only the appended part. Seen from outside: a byte changed where neither the
// size, the mtime nor the fingerprinted blocks show it is still counted as it
// was (the cache's stated ceiling).
func TestScanCacheReadsOnlyWhatIsNew(t *testing.T) {
	in := oneSession(t)
	p := writeLines(t, in.Roots[0], "-tmp-p/s.jsonl", filler,
		tmsg{ts: at(1), id: "m1", req: "r1", c: cc(1, 0, 0, 111)}.line("s"), filler)
	if r := compute(t, in, "F-0001"); r.Counters.Output != 111 {
		t.Fatalf("cold output = %d, want 111", r.Counters.Output)
	}
	rewrite(t, p, `"output_tokens":111`, `"output_tokens":999`, mtimeOf(t, p))
	if r := compute(t, in, "F-0001"); r.Counters.Output != 111 {
		t.Fatalf("unchanged file was decoded again: output = %d, want 111", r.Counters.Output)
	}
	appendTo(t, p, tmsg{ts: at(2), id: "m2", req: "r2", c: cc(1, 0, 0, 5)}.line("s")+"\n")
	if r := compute(t, in, "F-0001"); r.Counters.Output != 116 {
		t.Fatalf("output = %d, want 111 kept plus the 5 appended", r.Counters.Output)
	}
}

// uncached is Compute over the same ledger with no scan kept from before.
func uncached(t *testing.T, in Inputs, id string) Report {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(in.CacheDir, ledgerFile))
	if err != nil {
		t.Fatal(err)
	}
	in.CacheDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(in.CacheDir, ledgerFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return compute(t, in, id)
}

// sameAsUncached compares the card and the project view, and the fold of the
// cached scans with readSession.
func sameAsUncached(t *testing.T, stage string, in Inputs) {
	t.Helper()
	for _, id := range []string{"F-0001", "F-0002", ""} {
		if got, want := compute(t, in, id), uncached(t, in, id); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s, %q:\ncached   %+v\nuncached %+v", stage, id, got, want)
		}
	}
	sessions := []string{"s1", "s2"}
	files, err := sessionFiles(in.Roots, sessions)
	if err != nil {
		t.Fatal(err)
	}
	scans := loadSessions(in.CacheDir, sessions, files)
	for _, sess := range sessions {
		msgs, ticks, err := foldSession(sess, files[sess], scans[sess])
		wantMsgs, wantTicks, wantErr := readSession(sess, files[sess])
		if err != nil || wantErr != nil {
			t.Fatal(err, wantErr)
		}
		if !reflect.DeepEqual(msgs, wantMsgs) || !reflect.DeepEqual(ticks, wantTicks) {
			t.Fatalf("%s, %s:\ncached   %+v %+v\nuncached %+v %+v", stage, sess, msgs, ticks, wantMsgs, wantTicks)
		}
	}
}

// B-0184: cold, warm and grown results are those of the uncached read, with
// what crosses an append or a file: a message repeated across sessions, one
// streamed over several lines cut across the append point, a tool_result and a
// verdict line arriving later, and an unterminated last line completed later.
func TestScanCacheMatchesUncached(t *testing.T) {
	in := fixture(t)
	in.ProjectDir = "/p"
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	bindAt(t, in.CacheDir, "s1", "", "F-0001", at(0))
	bindAt(t, in.CacheDir, "s2", "", "F-0002", at(30))
	read := func(id string) ttool {
		return ttool{id: id, name: "Read", input: map[string]any{"file_path": "/p/a.go"}}
	}
	test := ttool{id: "t1", name: "Bash", input: map[string]any{"command": "go test ./x"}}
	m1 := tmsg{ts: at(2), id: "m1", req: "r1", c: cc(1, 2, 3, 4), tools: []ttool{test, read("r1")}}
	chunk := tmsg{ts: at(3), id: "m2", req: "r2", c: cc(5, 0, 0, 1), tools: []ttool{read("r2")}}
	main := writeLines(t, in.Roots[0], "-tmp-p/s1.jsonl",
		userLine("s1", at(1), "go", nil), m1.line("s1"), chunk.line("s1"))
	sub := writeLines(t, in.Roots[0], "-tmp-p/s1/subagents/agent-x.jsonl",
		ask("s1", "x", at(4), "Review F-0002."), tmsg{ts: at(5), id: "a1", req: "a1", agent: "x", c: cc(7, 0, 0, 7)}.line("s1"))
	writeSession(t, in.Roots[0], "s2", tmsg{ts: at(31), id: "n1", req: "n1", c: cc(9, 0, 0, 9)})
	sameAsUncached(t, "cold", in)
	sameAsUncached(t, "warm", in)

	chunk.ts, chunk.c, chunk.tools = at(6), cc(5, 0, 0, 300), []ttool{read("r2"), read("r3")}
	appendTo(t, main, chunk.line("s1")+"\n"+toolResultLineFor("s1", 7, "t1")+"\n")
	appendTo(t, sub, reply("s1", "x", at(8), "ok\nVEREDITO: A")+"\n")
	writeSession(t, in.Roots[0], "s2", tmsg{ts: at(31), id: "n1", req: "n1", c: cc(9, 0, 0, 9)}, m1) // m1 repeated
	sameAsUncached(t, "grown", in)

	last := tmsg{ts: at(9), id: "m3", req: "r3", c: cc(11, 0, 0, 11)}.line("s1")
	appendTo(t, main, last[:40])
	sameAsUncached(t, "half a line", in)
	appendTo(t, main, last[40:])
	sameAsUncached(t, "unterminated line", in)
	sameAsUncached(t, "unterminated line, warm", in)
	appendTo(t, main, "\n"+tmsg{ts: at(10), id: "m4", req: "r4", c: cc(13, 0, 0, 13)}.line("s1")+"\n")
	sameAsUncached(t, "completed", in)
	if got := compute(t, in, "F-0001").Counters.Output; got != 4+300+7+11+13 {
		t.Fatalf("output = %d", got)
	}
}

// toolResultLineFor is a user line of sess answering call id.
func toolResultLineFor(sess string, min int, id string) string {
	return userLine(sess, at(min), []map[string]any{{"type": "tool_result", "tool_use_id": id, "content": "done", "is_error": true}}, nil)
}

// cachedOutput is a session of two messages (outputs 111 and 5), computed once
// so its scan is on disk.
func cachedOutput(t *testing.T) (Inputs, string) {
	t.Helper()
	in := oneSession(t)
	p := writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		tmsg{ts: at(1), id: "m1", req: "r1", c: cc(1, 0, 0, 111)}.line("s"),
		tmsg{ts: at(2), id: "m2", req: "r2", c: cc(1, 0, 0, 5)}.line("s"))
	wantOutput(t, in, 116)
	return in, p
}

func wantOutput(t *testing.T, in Inputs, want int64) {
	t.Helper()
	if got := compute(t, in, "F-0001").Counters.Output; got != want {
		t.Fatalf("output = %d, want %d", got, want)
	}
}

// poison puts a wrong number in the cached scan, to see whether it is used.
func poison(t *testing.T, in Inputs, tag string) string {
	t.Helper()
	path := scanPath(in.CacheDir, "s")
	kept := readScans(path)
	e, ok := kept["-tmp-p/s.jsonl"].decode()
	if !ok {
		t.Fatal("no scan was cached")
	}
	e.Tag, e.Scan.Events[0].C.Output = tag, 1000
	kept["-tmp-p/s.jsonl"] = e.encode()
	writeScans(path, kept)
	return path
}

// F-0826 crit. 7: a session keeps its scans in one file, whatever its number of
// transcripts, and one of them growing leaves the others' as they were. What a
// release before this one kept, a file per transcript, goes away.
func TestScanCacheKeepsOneFilePerSession(t *testing.T) {
	in := oneSession(t)
	writeSession(t, in.Roots[0], "s", tmsg{ts: at(1), id: "m1", req: "r1", c: cc(1, 0, 0, 1)})
	sub := func(name string, out int64) string {
		return writeLines(t, in.Roots[0], "-tmp-p/s/subagents/agent-"+name+".jsonl", filler,
			tmsg{ts: at(2), id: name, req: name, agent: name, c: cc(1, 0, 0, out)}.line("s"), filler)
	}
	x, y := sub("x", 111), sub("y", 20)
	dir := filepath.Join(in.CacheDir, scanDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("s\x00-tmp-p/s/subagents/agent-x.jsonl"))
	if err := os.WriteFile(filepath.Join(dir, hex.EncodeToString(sum[:16])), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantOutput(t, in, 132)
	// seen from outside as in TestScanCacheReadsOnlyWhatIsNew: x is not read again
	rewrite(t, x, `"output_tokens":111`, `"output_tokens":999`, mtimeOf(t, x))
	appendTo(t, y, tmsg{ts: at(3), id: "y2", req: "y2", agent: "y", c: cc(1, 0, 0, 300)}.line("s")+"\n")
	wantOutput(t, in, 432)
	wantOutput(t, in, 432)
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("%d cache files, %v, want the session's only", len(files), err)
	}
}

// B-0184: a damaged cache file is read again, silently.
func TestScanCacheDamagedEntry(t *testing.T) {
	in, _ := cachedOutput(t)
	path := poison(t, in, scanTag())
	wantOutput(t, in, 1005) // the entry is what gets read
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	flipped := bytes.Clone(raw)
	flipped[len(flipped)-1] ^= 1
	for _, bad := range [][]byte{flipped, raw[:len(raw)/2], []byte("x"), nil} {
		if err := os.WriteFile(path, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		wantOutput(t, in, 116)
	}
}

// B-0184: an entry another build wrote is read again.
func TestScanCacheOtherVersion(t *testing.T) {
	in, _ := cachedOutput(t)
	poison(t, in, "0 v0.0.0")
	wantOutput(t, in, 116)
}

// B-0184: a transcript rewritten in place, same size.
func TestScanCacheRewrittenSameSize(t *testing.T) {
	in, p := cachedOutput(t)
	rewrite(t, p, `"output_tokens":111`, `"output_tokens":222`, mtimeOf(t, p).Add(time.Hour))
	wantOutput(t, in, 227)
}

// B-0184: a transcript rewritten larger, with another prefix.
func TestScanCacheRewrittenLarger(t *testing.T) {
	in, p := cachedOutput(t)
	rewrite(t, p, `"output_tokens":111`, `"output_tokens":2222`, time.Now().Add(time.Hour))
	wantOutput(t, in, 2227)
}

// B-0184: a truncated transcript.
func TestScanCacheTruncated(t *testing.T) {
	in, _ := cachedOutput(t)
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl", tmsg{ts: at(1), id: "m1", req: "r1", c: cc(1, 0, 0, 111)}.line("s"))
	wantOutput(t, in, 111)
}

// B-0184: a deleted transcript counts as today, cached scan or not.
func TestScanCacheDeleted(t *testing.T) {
	in, p := cachedOutput(t)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	r := compute(t, in, "F-0001")
	if r.Counters.Output != 0 || r.SessionsWithoutTranscript != 1 {
		t.Fatalf("output = %d, without transcript = %d", r.Counters.Output, r.SessionsWithoutTranscript)
	}
}

// B-0184: a cache that cannot be written changes nothing but the speed.
func TestScanCacheUnwritable(t *testing.T) {
	in := oneSession(t)
	writeSession(t, in.Roots[0], "s", tmsg{ts: at(1), id: "m1", req: "r1", c: cc(1, 0, 0, 111)})
	// a file where the directory goes: unwritable for root too
	if err := os.WriteFile(filepath.Join(in.CacheDir, scanDir), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wantOutput(t, in, 111)
	wantOutput(t, in, 111)
}

// B-0184: the event log is read beside the transcripts, and one that cannot be
// read still comes before what the ledger alone tells.
func TestUnreadableEventsComeBeforeUnsupportedHarness(t *testing.T) {
	in := oneSession(t)
	if err := AppendBind(in.CacheDir, Bind{Session: "z", Entity: "F-0001", Harness: "other", TS: at(1)}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(in.RepoDir, "events")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2026-01.ndjson"), []byte("{torn\n{torn\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Compute(in, "F-0001"); err == nil || errors.Is(err, ErrUnsupportedHarness) {
		t.Fatalf("err = %v, want the event log's", err)
	}
}
