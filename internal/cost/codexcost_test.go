package cost

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
)

// cxAt is an instant of the fixtures' clock: 10:00:nn on 2026-12-21.
func cxAt(n int) time.Time { return time.Date(2026, 12, 21, 10, 0, n, 0, time.UTC) }

func cxBind(t *testing.T, cache, sess, agent, entity string, ts time.Time) {
	t.Helper()
	if err := AppendBind(cache, Bind{Session: sess, Agent: agent, Entity: entity, Harness: HarnessCodex, TS: ts}); err != nil {
		t.Fatal(err)
	}
}

// codexInputs is a fixture project reading the fixture rollouts as its Codex home.
func codexInputs(t *testing.T) Inputs {
	t.Helper()
	in := fixture(t)
	in.CodexRoots = []string{codexHome(t)}
	for _, id := range []string{"F-0001", "F-0002"} {
		saveFeature(t, in.RepoDir, id, domain.StateInDevelopment)
	}
	return in
}

func TestComputeReadsCodexSessions(t *testing.T) { // F-0669 crit. 3
	in := codexInputs(t)
	cxBind(t, in.CacheDir, cxNormal, "", "F-0001", cxAt(0))
	r := compute(t, in, "F-0001")
	// a1+a2+a3 on the main thread, g1 on the guardian's sidechain; reasoning is
	// inside the output and the cache write is 0.
	if want := cc(60+50+50+40, 0, 40+150+250+10, 10+20+30+5); r.Counters != want || r.Sidechain != cc(40, 0, 10, 5) {
		t.Fatalf("counters = %+v sidechain %+v, want %+v", r.Counters, r.Sidechain, want)
	}
	if r.Messages != 4 || r.Sessions != 1 || r.SessionsWithoutTranscript != 0 || r.Timing != nil && r.Timing.ActiveSeconds != 0 {
		t.Fatalf("messages %d sessions %d without %d timing %+v", r.Messages, r.Sessions, r.SessionsWithoutTranscript, r.Timing)
	}
	if r.ByModel["model-x"] != cc(160, 0, 440, 60) || r.ByModel["model-g"] != cc(40, 0, 10, 5) || r.ByEffort["low"] != cc(50+40, 0, 250+10, 30+5) {
		t.Fatalf("by model %+v by effort %+v", r.ByModel, r.ByEffort)
	}
	c := r.Codex
	if c == nil || c.Sessions != 1 || len(c.Files) != 2 || len(c.UnverifiedVersions) != 0 || len(c.Mismatch) != 0 || len(c.Skipped) != 0 {
		t.Fatalf("codex = %+v", c)
	}
	if got := r.Harnesses(); !reflect.DeepEqual(got, []string{HarnessCodex}) {
		t.Fatalf("harnesses = %v", got)
	}
	// A session with no rollout is counted, never a silent zero; a version with
	// no fixture and a total that does not add up are named.
	cxBind(t, in.CacheDir, "019b0000-0000-7000-8000-0000000000ff", "", "F-0001", cxAt(0))
	cxBind(t, in.CacheDir, cxMissing, "", "F-0001", cxAt(0))
	r = compute(t, in, "F-0001")
	if r.SessionsWithoutTranscript != 1 || r.Codex.Sessions != 3 || !reflect.DeepEqual(r.Codex.Mismatch, []string{cxMissing}) ||
		len(r.Codex.Skipped) != 1 || !strings.HasSuffix(r.Codex.Skipped[0], cxMissing+".jsonl: 3") {
		t.Fatalf("codex = %+v without %d", r.Codex, r.SessionsWithoutTranscript)
	}
}

func TestComputeCodexAttribution(t *testing.T) { // F-0669 crit. 5
	in := codexInputs(t)
	// r1 (at 2) precedes the first bind: unattributed. A rebind to F-0002 at 4
	// takes what comes after it (r3), never r2, which F-0001 already had.
	cxBind(t, in.CacheDir, cxNormal, "", "F-0001", cxAt(3))
	cxBind(t, in.CacheDir, cxNormal, "", "F-0002", cxAt(4))
	// A session never bound is never opened.
	if err := AppendBind(in.CacheDir, Bind{Session: "o", Entity: "F-0002", Harness: "other", TS: cxAt(1)}); err != nil {
		t.Fatal(err)
	}
	p := compute(t, in, "")
	if p.Entities["F-0001"] != cc(50+40, 0, 150+10, 20+5) || p.Entities["F-0002"] != cc(50, 0, 250, 30) {
		t.Fatalf("entities = %+v", p.Entities)
	}
	if p.Unattributed != cc(60, 0, 40, 10) || !reflect.DeepEqual(p.OtherHarness, []string{"o"}) {
		t.Fatalf("unattributed %+v other %v", p.Unattributed, p.OtherHarness)
	}
	for _, f := range p.Codex.Files {
		if strings.Contains(f, cxNoWork) || strings.Contains(f, cxRepeated) {
			t.Fatalf("an unbound rollout was read: %v", p.Codex.Files)
		}
	}
	if f1 := compute(t, in, "F-0001"); f1.Unattributed != p.Unattributed || f1.Counters != p.Entities["F-0001"] {
		t.Fatalf("F-0001 = %+v", f1)
	}
}

func TestComputeCodexIdempotent(t *testing.T) { // F-0669 crit. 5
	in := codexInputs(t)
	cxBind(t, in.CacheDir, cxRepeated, "", "F-0001", cxAt(0))
	one := compute(t, in, "F-0001")
	if two := compute(t, in, "F-0001"); !reflect.DeepEqual(one, two) {
		t.Fatalf("second read differs:\n%+v\n%+v", one, two)
	}
	// The same rollout copied under another date counts once.
	src := codexRollout(t, "0.169.0", cxRepeated).abs
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(in.CodexRoots[0], "sessions", "2026", "12", "22")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.Base(src)), b, 0o644); err != nil {
		t.Fatal(err)
	}
	three := compute(t, in, "F-0001")
	if three.Counters != one.Counters || three.Messages != one.Messages || len(three.Codex.Files) != 2 {
		t.Fatalf("copy: counters %+v messages %d files %v", three.Counters, three.Messages, three.Codex.Files)
	}
	doc := mustStamp(t, resultDoc("F-0001"), one)
	if again := mustStamp(t, doc, one); again != doc {
		t.Fatalf("a second stamp changed the result:\n%s\n---\n%s", doc, again)
	}
}

func TestCodexNoTranscriptText(t *testing.T) { // F-0669 crit. 1
	in := codexInputs(t)
	for _, id := range []string{cxNormal, cxRepeated, cxMissing, cxMalformed} {
		cxBind(t, in.CacheDir, id, "", "F-0001", cxAt(0))
	}
	r := compute(t, in, "F-0001")
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw) + mustStamp(t, resultDoc("F-0001"), r)
	filepath.WalkDir(in.CacheDir, func(p string, d os.DirEntry, err error) error {
		if b, rerr := os.ReadFile(p); err == nil && rerr == nil {
			out += string(b)
		}
		return nil
	})
	if strings.Contains(out, "F0669") || strings.Contains(out, "SENTINEL") {
		t.Fatalf("conversation text reached the report, the stamp or the cache")
	}
}

func TestStampCodexProvenance(t *testing.T) { // F-0669 crit. 4
	r := stampReport("F-0001", cc(1, 2, 3, 4), 2)
	r.Codex = &CodexUsage{Sessions: 1, Files: []string{"2026/12/21/rollout-x.jsonl"}, UnverifiedVersions: []string{"9.9.9"},
		Mismatch: []string{"sess-1"}, Skipped: []string{"2026/12/21/rollout-x.jsonl: 2"}}
	doc := mustStamp(t, resultDoc("F-0001"), r)
	for _, want := range []string{
		"Tokens lidos dos rollouts do Codex (`cerne cost F-0001 --stamp`)",
		"Sessões do Codex (tokens observados; o Codex não informa valor monetário e o cerne não infere nenhum): 1; rollouts: 2026/12/21/rollout-x.jsonl.\n",
		"Versões do Codex sem fixture, lidas do mesmo jeito: 9.9.9.\n",
		"Totais do Codex que divergem das respostas lidas: sess-1.\n",
		"Linhas do Codex ignoradas, malformadas ou incompletas (rollout: quantidade): 2026/12/21/rollout-x.jsonl: 2.\n",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("block lacks %q:\n%s", want, doc)
		}
	}
	for _, banned := range []string{"$", "USD"} { // the inherited token-table label "preço cheio" is a weight, not money

		if strings.Contains(doc, banned) {
			t.Errorf("block contains %q:\n%s", banned, doc)
		}
	}
	// A Claude-only block does not change.
	if plain := mustStamp(t, resultDoc("F-0001"), stampReport("F-0001", cc(1, 2, 3, 4), 2)); strings.Contains(plain, "Codex") {
		t.Errorf("Claude-only block names Codex:\n%s", plain)
	}
}
