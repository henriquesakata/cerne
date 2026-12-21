package cost

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

const (
	codexSentinel = "F0669-SENTINEL-NAO-VAZAR"
	cxNormal      = "019b0000-0000-7000-8000-0000000000a1"
	cxGuardian    = "019b0000-0000-7000-8000-0000000000a2"
	cxRepeated    = "019b0000-0000-7000-8000-0000000000b1"
	cxNoWork      = "019b0000-0000-7000-8000-0000000000c1"
	cxMissing     = "019b0000-0000-7000-8000-0000000000d1"
	cxMalformed   = "019b0000-0000-7000-8000-0000000000e1"
)

// codexRollout is the fixture rollout of session id, under its version dir.
func codexRollout(t *testing.T, version, id string) tfile {
	t.Helper()
	root := filepath.Join("testdata", "codex", version, "sessions")
	var found tfile
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, "-"+id+".jsonl") {
			found = tfile{rel: "codex/" + filepath.ToSlash(strings.TrimPrefix(p, root+string(filepath.Separator))), abs: p}
		}
		return nil
	})
	if found.abs == "" {
		t.Fatalf("no fixture for %s", id)
	}
	return found
}

func readCodexFixture(t *testing.T, version, id string) ([]msg, []tick, codexCheck) {
	t.Helper()
	msgs, ticks, check, err := readCodexSession(id, []tfile{codexRollout(t, version, id)})
	if err != nil {
		t.Fatal(err)
	}
	return msgs, ticks, check
}

const cxAlpha = "0.169.0-alpha.11.1"

func TestCodexUsageCounters(t *testing.T) { // F-0669 crit. 3
	msgs, ticks, check := readCodexFixture(t, cxAlpha, cxNormal)
	if len(msgs) != 3 || len(ticks) != 2 || check.version != cxAlpha || check.mismatch || check.skipped != 0 {
		t.Fatalf("msgs %d ticks %d check %+v", len(msgs), len(ticks), check)
	}
	// input = input - cached; reasoning is already inside output; cache_write is 0.
	want := []struct {
		c      Counters
		effort string
	}{{cc(60, 0, 40, 10), "high"}, {cc(50, 0, 150, 20), "high"}, {cc(50, 0, 250, 30), "low"}}
	for i, w := range want {
		m := msgs[i]
		if m.c != w.c || m.model != "model-x" || m.effort != w.effort || m.session != cxNormal || m.sidechain || m.ts.IsZero() ||
			m.key != "codex:resp-a"+string(rune('1'+i)) || !strings.HasPrefix(m.file, "codex/2026/12/21/rollout-") {
			t.Fatalf("msg %d = %+v", i, m)
		}
	}
	// A subagent's rollout is a sidechain of the parent session.
	g, gt, _ := readCodexFixture(t, cxAlpha, cxGuardian)
	if len(g) != 1 || !g[0].sidechain || g[0].agent != cxGuardian || g[0].model != "model-g" || len(gt) != 0 {
		t.Fatalf("guardian = %+v ticks %d", g, len(gt))
	}
	// No turn_context for the turn: the model is unknown, never guessed.
	m, _, _ := readCodexFixture(t, "0.169.0", cxMissing)
	if last := m[len(m)-1]; last.model != "unknown" || last.effort != "" || last.c != cc(20, 0, 10, 3) {
		t.Fatalf("no turn_context = %+v", last)
	}
}

func TestCodexUsageDedup(t *testing.T) { // F-0669 crit. 2
	msgs, _, check := readCodexFixture(t, "0.169.0", cxRepeated)
	// The record twice, the repeated token_count and the compacted line
	// embedding it add nothing: the sum is the last cumulative total.
	if len(msgs) != 2 || check.mismatch || check.skipped != 0 {
		t.Fatalf("msgs %d check %+v", len(msgs), check)
	}
	var sum Counters
	for _, m := range msgs {
		sum = sum.add(m.c)
	}
	if want := cc(60+50, 0, 40+150, 10+20); sum != want {
		t.Fatalf("sum = %+v, want %+v", sum, want)
	}
}

func TestCodexUsageTolerant(t *testing.T) { // F-0669 crit. 2
	// Cut line: named, not counted, and the total no longer adds up.
	msgs, _, check := readCodexFixture(t, "0.169.0", cxMalformed)
	if len(msgs) != 2 || check.skipped != 1 || check.mismatch {
		t.Fatalf("malformed: msgs %d check %+v", len(msgs), check)
	}
	// No cached counter, no response id, cached above input: three records out.
	msgs, _, check = readCodexFixture(t, "0.169.0", cxMissing)
	if len(msgs) != 2 || check.skipped != 3 || !check.mismatch {
		t.Fatalf("missing: msgs %d check %+v", len(msgs), check)
	}
}

func TestCodexFixturesCover(t *testing.T) { // F-0669 crit. 6
	for _, id := range []string{cxNormal, cxGuardian, cxRepeated, cxNoWork, cxMissing, cxMalformed} {
		var found bool
		for _, v := range codexFixtureVersions {
			filepath.WalkDir(filepath.Join("testdata", "codex", v), func(p string, d os.DirEntry, err error) error {
				if b, rerr := os.ReadFile(p); err == nil && strings.HasSuffix(p, "-"+id+".jsonl") && rerr == nil && strings.Contains(string(b), codexSentinel) {
					found = true
				}
				return nil
			})
		}
		if !found {
			t.Fatalf("%s: no fixture carrying the sentinel", id)
		}
	}
	entries, err := os.ReadDir(filepath.Join("testdata", "codex"))
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, e := range entries {
		dirs = append(dirs, e.Name())
	}
	if !reflect.DeepEqual(dirs, codexFixtureVersions) {
		t.Fatalf("testdata/codex = %v, codexFixtureVersions = %v", dirs, codexFixtureVersions)
	}
}

// codexHome copies the fixtures of every version under one fake CODEX_HOME.
func codexHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, v := range codexFixtureVersions {
		src := filepath.Join("testdata", "codex", v, "sessions")
		filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				t.Fatal(rerr)
			}
			rel, _ := filepath.Rel(src, p)
			dst := filepath.Join(root, "sessions", rel)
			if mkerr := os.MkdirAll(filepath.Dir(dst), 0o755); mkerr != nil {
				t.Fatal(mkerr)
			}
			if werr := os.WriteFile(dst, b, 0o644); werr != nil {
				t.Fatal(werr)
			}
			return nil
		})
	}
	return root
}

func TestCodexSessionFiles(t *testing.T) { // F-0669 crit. 1
	root := codexHome(t)
	// A file that is not a rollout, even named after a session, is not read.
	stray := filepath.Join(root, "sessions", "2026", "12", "21", "notes-"+cxNoWork+".jsonl")
	if err := os.WriteFile(stray, []byte(codexSentinel), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := codexSessionFiles([]string{root}, []string{cxNormal, "../" + cxNormal, "absent", "", cxRepeated})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || len(files[cxRepeated]) != 1 {
		t.Fatalf("files = %+v", files)
	}
	// The parent's rollout, then its subagent's, found by the first line.
	got := files[cxNormal]
	if len(got) != 2 || !strings.HasSuffix(got[0].abs, cxNormal+".jsonl") || !strings.HasSuffix(got[1].abs, cxGuardian+".jsonl") ||
		got[0].rel != "codex/2026/12/21/"+filepath.Base(got[0].abs) {
		t.Fatalf("normal = %+v", got)
	}
	// $CODEX_HOME, else ~/.codex; a missing home is empty, never an error.
	t.Setenv("CODEX_HOME", root)
	if r := CodexRoots(); len(r) != 1 || r[0] != root {
		t.Fatalf("CodexRoots = %v", r)
	}
	t.Setenv("CODEX_HOME", "")
	if runtime.GOOS != "windows" {
		t.Setenv("HOME", "/nonexistent-home")
		if r := CodexRoots(); len(r) != 1 || r[0] != filepath.Join("/nonexistent-home", ".codex") {
			t.Fatalf("default CodexRoots = %v", r)
		}
	}
	if f, err := codexSessionFiles([]string{filepath.Join(root, "absent")}, []string{cxNormal}); err != nil || len(f) != 0 {
		t.Fatalf("missing root = %v, %v", f, err)
	}
}

func TestCodexUsageSkipsOnlyUsageRecords(t *testing.T) { // F-0669 crit. 2
	u := `{"input_tokens":10,"cached_input_tokens":0,"output_tokens":1}`
	p := filepath.Join(t.TempDir(), "rollout-2026-12-21T10-00-00-s.jsonl")
	lines := []string{
		// a conversation line the pre-filter lets through: not a usage record
		`{"type":"response_item","payload":{"turn_id":7,"text":"turn_context"}}`,
		// a usage record whose timestamp does not parse
		`{"timestamp":"not a time","type":"token_usage_record","payload":{"turn_id":"t1","response_id":"r1","usage":` + u + `,"thread_token_usage":` + u + `}}`,
		`{"timestamp":"2026-12-21T10:00:01Z","type":"token_usage_record","payload":{"turn_id":"t1","response_id":"r2","usage":` + u + `,"thread_token_usage":` + u + `}}`,
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs, _, check, err := readCodexSession("s", []tfile{{rel: "codex/r", abs: p}})
	if err != nil || len(msgs) != 1 || msgs[0].ts.IsZero() || check.skipped != 1 {
		t.Fatalf("msgs %d skipped %d err %v", len(msgs), check.skipped, err)
	}
}
