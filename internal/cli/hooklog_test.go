package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// readHookLog returns the lines of hooklog.ndjson in the cache, raw and parsed.
func readHookLog(t *testing.T, cacheDir string) (raw string, recs []app.HookRecord) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(cacheDir, "hooklog.ndjson"))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var r app.HookRecord
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("line %q: %v", l, err)
		}
		recs = append(recs, r)
	}
	return string(b), recs
}

func partsSum(p *app.HookParts) int {
	return p.Rules + p.Work + p.Handoffs + p.Guide + p.Channel + p.Other
}

// hookLogCase runs one hook as session sess and returns what it printed.
type hookLogCase struct {
	name  string
	setup func(t *testing.T) (cacheDir string, run func(sess string) string)
}

// hookLogCases grows one case per hook (T2 to T9 of F-0668).
var hookLogCases = []hookLogCase{
	{"session-context", func(t *testing.T) (string, func(string) string) {
		projDir, cacheDir, _ := boundWork(t, "s-ok")
		withProjection(t, projDir)
		return cacheDir, func(sess string) string {
			out, err := execCerneStdin(t, sessionPayload(sess, projDir, "startup"), "hook", "session-context")
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
	}},
}

// F-0668 crit. 4: with the log unwritable, a hook answers byte for byte as
// with a good one.
func TestHookLogFailureKeepsAnswer(t *testing.T) {
	for _, c := range hookLogCases {
		t.Run(c.name, func(t *testing.T) {
			cacheDir, run := c.setup(t)
			good := run("s-ok")
			if _, recs := readHookLog(t, cacheDir); len(recs) == 0 {
				t.Fatal("the good run logged nothing")
			}
			path := filepath.Join(cacheDir, "hooklog.ndjson")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			broken := run("s-broken")
			if got := strings.ReplaceAll(broken, "s-broken", "s-ok"); got != good {
				t.Fatalf("answer changed:\n%s\n---\n%s", got, good)
			}
		})
	}
}

// F-0668 crit. 1, 3: the session-context start block is logged with the size
// of the text the agent got, split by part, and none of the text.
func TestHookSessionContextRecordsHookLine(t *testing.T) {
	projDir, cacheDir, _ := boundWork(t, "sess-h")
	withProjection(t, projDir)
	out, err := execCerneStdin(t, sessionPayload("sess-h", projDir, "startup"), "hook", "session-context")
	if err != nil {
		t.Fatal(err)
	}
	var sc sessionContext
	if err := json.Unmarshal([]byte(out), &sc); err != nil {
		t.Fatal(err)
	}
	text := sc.HookSpecificOutput.AdditionalContext
	raw, recs := readHookLog(t, cacheDir)
	if len(recs) != 1 {
		t.Fatalf("lines = %s", raw)
	}
	r := recs[0]
	if r.Hook != "session-start" || r.Event != "SessionStart" || r.Session != "sess-h" || r.Bytes != len(text) {
		t.Fatalf("rec = %+v, text %d bytes", r, len(text))
	}
	if r.Parts == nil || r.Parts.Rules == 0 || r.Parts.Work == 0 || partsSum(r.Parts) != r.Bytes {
		t.Fatalf("parts = %+v, bytes %d", r.Parts, r.Bytes)
	}
	if strings.Contains(raw, "W-0001") || strings.Contains(raw, "Investigar") {
		t.Fatalf("the log carries text: %s", raw)
	}
}
