package hooks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// probeRows is a synthetic parity table: two live capabilities (one of them
// degraded for Copilot) and one that does not exist for Copilot.
func probeRows() []ParityRow {
	return []ParityRow{
		{Capability: "Gate", Copilot: "PreToolUse deny"},
		{Capability: "Closeout", Copilot: degraded + ": never exercised"},
		{Capability: "Sandbox", Copilot: NotApplicable},
	}
}

// probeRoot writes an effects.json with one seen and one empty entry, plus a
// plain evidence file, and returns the root.
func probeRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("fx/effects.json", `{"Gate":{"seen":"PROBE-nonce in assistant.message"},"Closeout":{"seen":""}}`)
	write("fx/capture.json", `{}`)
	return root
}

func goodProbe() ProbeRun {
	return ProbeRun{
		Surface: "cli", SurfaceVersion: "1.0.126", Date: "2026-12-15", CerneVersion: "dev", Plan: "unknown",
		Cells: map[string]ProbeCell{
			"Gate":     {State: "verified", Evidence: "fx/effects.json#Gate"},
			"Closeout": {State: "degraded", Evidence: "fx/capture.json", Note: "limit"},
		},
	}
}

func withCell(p ProbeRun, k string, c ProbeCell) ProbeRun {
	cells := map[string]ProbeCell{}
	for kk, v := range p.Cells {
		cells[kk] = v
	}
	if c == (ProbeCell{}) {
		delete(cells, k)
	} else {
		cells[k] = c
	}
	p.Cells = cells
	return p
}

// F-0631 crit. 5, 6
func TestCopilotProbesEvidence(t *testing.T) {
	root := probeRoot(t)
	if err := ValidateProbes(ProviderCopilot, []ProbeRun{goodProbe()}, probeRows(), root); err != nil {
		t.Fatalf("good probe rejected: %v", err)
	}
	bad := func(p ProbeRun) ProbeRun { return p }
	date := goodProbe()
	date.Date = "15/12/2026"
	state := withCell(goodProbe(), "Gate", ProbeCell{State: "ok", Evidence: "fx/effects.json#Gate"})
	cases := map[string]ProbeRun{
		"missing evidence file": withCell(goodProbe(), "Closeout", ProbeCell{State: "failed", Evidence: "fx/nope.json", Note: "x"}),
		"capability omitted":    withCell(goodProbe(), "Closeout", ProbeCell{}),
		"foreign key":           withCell(goodProbe(), "other:thing", ProbeCell{State: "not_run", Note: "x"}),
		"invalid state":         state,
		"non ISO date":          date,
		"verified without key":  withCell(goodProbe(), "Gate", ProbeCell{State: "verified", Evidence: "fx/effects.json"}),
		"verified empty seen":   withCell(goodProbe(), "Gate", ProbeCell{State: "verified", Evidence: "fx/effects.json#Closeout"}),
		"verified unknown key":  withCell(goodProbe(), "Gate", ProbeCell{State: "verified", Evidence: "fx/effects.json#Nope"}),
		"verified escapes root": withCell(goodProbe(), "Gate", ProbeCell{State: "verified", Evidence: "../fx/effects.json#Gate"}),
		"not_run without note":  withCell(goodProbe(), "Closeout", ProbeCell{State: "not_run"}),
		"unknown surface":       func() ProbeRun { p := goodProbe(); p.Surface = "web"; return p }(),
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			if err := ValidateProbes(ProviderCopilot, []ProbeRun{bad(p)}, probeRows(), root); !errors.Is(err, ErrProbeSchema) {
				t.Fatalf("err = %v, want ErrProbeSchema", err)
			}
		})
	}
	// source: and payload: keys are allowed beyond the capabilities.
	p := withCell(goodProbe(), "source:.claude/settings.json", ProbeCell{State: "not_run", Note: "plugin not installed"})
	p = withCell(p, "payload:preToolUse", ProbeCell{State: "degraded", Evidence: "fx/capture.json", Note: "camelCase"})
	if err := ValidateProbes(ProviderCopilot, []ProbeRun{p}, probeRows(), root); err != nil {
		t.Fatalf("source:/payload: keys rejected: %v", err)
	}
}

// F-0631 crit. 7
func TestCopilotColumnBackedByProbes(t *testing.T) {
	rows := probeRows()
	a := goodProbe()
	b := goodProbe()
	b.Surface = "app"
	if err := CheckColumnBacked([]ProbeRun{a, b}, rows); err != nil {
		t.Fatalf("backed column rejected: %v", err)
	}
	// Drop the last verified surface of the non degraded cell.
	noVerified := withCell(a, "Gate", ProbeCell{State: "not_run", Note: "n"})
	if err := CheckColumnBacked([]ProbeRun{noVerified}, rows); err == nil {
		t.Fatal("a non degraded capability with no verified surface passed")
	}
	// A failed surface must be named in its note.
	failed := withCell(b, "Gate", ProbeCell{State: "failed", Evidence: "fx/capture.json", Note: "does not run"})
	if err := CheckColumnBacked([]ProbeRun{a, failed}, rows); err == nil {
		t.Fatal("a failed surface not named in the note passed")
	}
	failed = withCell(b, "Gate", ProbeCell{State: "failed", Evidence: "fx/capture.json", Note: "app does not run"})
	if err := CheckColumnBacked([]ProbeRun{a, failed}, rows); err != nil {
		t.Fatalf("a failed surface named in the note rejected: %v", err)
	}
	// Only the latest run of a surface counts.
	old := goodProbe()
	old.Date = "2026-01-01"
	if err := CheckColumnBacked([]ProbeRun{old, noVerified}, rows); err == nil {
		t.Fatal("an older verified run backed a newer failing one")
	}
}

// F-0631 crit. 5
func TestMergeProbe(t *testing.T) {
	a := goodProbe()
	ps := MergeProbe(nil, a)
	newer := a
	newer.SurfaceVersion = "1.0.127"
	ps = MergeProbe(ps, newer)
	if len(ps) != 2 {
		t.Fatalf("a new version must append: got %d", len(ps))
	}
	again := newer
	again.CerneVersion = "other"
	ps = MergeProbe(ps, again)
	if len(ps) != 2 || ps[1].CerneVersion != "other" {
		t.Fatalf("same surface, version and date must replace: %+v", ps)
	}
	if got := LatestBySurface(ps)["cli"]; got.SurfaceVersion != "1.0.127" {
		t.Fatalf("latest = %+v", got)
	}
}

// F-0631 crit. 5, 6
func TestEmbeddedProbesParse(t *testing.T) {
	if _, err := CopilotProbes(); err != nil {
		t.Fatalf("embedded matrix: %v", err)
	}
	if _, err := ParseProbes([]byte(`{"not":"a list"}`)); !errors.Is(err, ErrProbeSchema) {
		t.Fatalf("bad JSON err = %v, want ErrProbeSchema", err)
	}
}

// F-0631 crit. 5: the embedded matrix holds to its schema against today's
// parity rows, so a capability added to the Copilot column without a cell in
// every stored run fails here, not at the next live collect.
func TestEmbeddedProbesMatchParityRows(t *testing.T) {
	ps, err := CopilotProbes()
	if err != nil {
		t.Fatalf("embedded matrix: %v", err)
	}
	if err := ValidateProbes(ProviderCopilot, ps, ParityRows(), "../.."); err != nil {
		t.Fatalf("embedded matrix: %v", err)
	}
}

// F-0631 crit. 9: each of the four surfaces has a run, and a cell that was not
// run says why.
func TestEveryCopilotSurfaceRecorded(t *testing.T) {
	ps, err := CopilotProbes()
	if err != nil {
		t.Fatalf("embedded matrix: %v", err)
	}
	latest := LatestBySurface(ps)
	for _, s := range probeSurfaces[ProviderCopilot] {
		p, ok := latest[s]
		if !ok {
			t.Errorf("no run recorded for surface %q", s)
			continue
		}
		for k, c := range p.Cells {
			if c.State == "not_run" && strings.TrimSpace(c.Note) == "" {
				t.Errorf("%s: %q is not_run without a note", s, k)
			}
		}
	}
}

// F-0631 crit. 5: a new CLI run merged into the embedded matrix adds a row and
// keeps the earlier ones.
func TestMergeProbeKeepsEmbeddedRuns(t *testing.T) {
	ps, err := CopilotProbes()
	if err != nil {
		t.Fatal(err)
	}
	next := ProbeRun{Surface: "cli", SurfaceVersion: "9.9.9", Date: "2027-01-01", CerneVersion: "dev", Plan: "x"}
	merged := MergeProbe(ps, next)
	if len(merged) != len(ps)+1 {
		t.Fatalf("merged %d runs, want %d", len(merged), len(ps)+1)
	}
	if got := LatestBySurface(merged)["cli"].SurfaceVersion; got != "9.9.9" {
		t.Fatalf("latest cli = %q", got)
	}
	if got := LatestBySurface(ps)["cli"].SurfaceVersion; got == "9.9.9" {
		t.Fatal("MergeProbe mutated its input")
	}
}

// F-0631 crit. 4: every capability the Copilot column can exercise has a
// "### <capability>" step in the manual checklist or is declared by a headless
// prompt of the probe script (its first line, "capabilities: a; b").
func TestCopilotProbeChecklistCoversEveryCell(t *testing.T) {
	raw, err := os.ReadFile("../../docs/how-to/validate-copilot-surfaces.md")
	if err != nil {
		t.Fatalf("checklist missing: %v", err)
	}
	checklist := strings.ReplaceAll(string(raw), "\r\n", "\n")
	prompts, _ := filepath.Glob("../../scripts/copilot-probe/prompts/*.txt")
	var declared []string
	for _, p := range prompts {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		first, _, _ := strings.Cut(string(b), "\n")
		rest, ok := strings.CutPrefix(first, "capabilities:")
		if !ok {
			t.Errorf("%s: first line must be \"capabilities: ...\"", p)
		}
		declared = append(declared, rest)
	}
	for _, c := range capabilities(ParityRows(), ProviderCopilot) {
		inPrompt := false
		for _, d := range declared {
			inPrompt = inPrompt || strings.Contains(d, c)
		}
		if !strings.Contains(checklist, "\n### "+c+"\n") && !inPrompt {
			t.Errorf("capability %q has no checklist step and no prompt", c)
		}
	}
}

// F-0631 crit. 7: the embedded matrix backs the Copilot column of today's
// parity rows.
func TestEmbeddedProbesBackTheCopilotColumn(t *testing.T) {
	ps, err := CopilotProbes()
	if err != nil {
		t.Fatalf("embedded matrix: %v", err)
	}
	if err := CheckColumnBacked(ps, ParityRows()); err != nil {
		t.Fatalf("Copilot column not backed by the embedded matrix: %v", err)
	}
}

// F-0654 crit. 1: a partial run may omit capabilities but not every cell.
func TestPartialProbeRun(t *testing.T) {
	root := probeRoot(t)
	part := withCell(goodProbe(), "Closeout", ProbeCell{})
	part.Partial = true
	if err := ValidateProbes(ProviderCopilot, []ProbeRun{part}, probeRows(), root); err != nil {
		t.Fatalf("partial run with one cell rejected: %v", err)
	}
	empty := part
	empty.Cells = map[string]ProbeCell{}
	if err := ValidateProbes(ProviderCopilot, []ProbeRun{empty}, probeRows(), root); !errors.Is(err, ErrProbeSchema) {
		t.Fatalf("partial run with no cell: err = %v, want ErrProbeSchema", err)
	}
	typo := part
	typo.Cells = map[string]ProbeCell{"Gaet": {State: "not_run", Note: "x"}}
	if err := ValidateProbes(ProviderCopilot, []ProbeRun{typo}, probeRows(), root); !errors.Is(err, ErrProbeSchema) {
		t.Fatalf("partial run with a mistyped key: err = %v, want ErrProbeSchema", err)
	}
	full := withCell(goodProbe(), "Closeout", ProbeCell{})
	if err := ValidateProbes(ProviderCopilot, []ProbeRun{full}, probeRows(), root); !errors.Is(err, ErrProbeSchema) {
		t.Fatalf("full run omitting a capability: err = %v, want ErrProbeSchema", err)
	}
}

// partialRun is a partial cli run of another version carrying only Gate.
func partialRun(date string, c ProbeCell) ProbeRun {
	return ProbeRun{
		Surface: "cli", SurfaceVersion: "1.0.125+win", Date: date, CerneVersion: "dev", Plan: "unknown", Partial: true,
		Cells: map[string]ProbeCell{"Gate": c},
	}
}

// F-0654 crit. 2: a cell comes from the latest run that carries it; a partial
// run does not become the surface's run.
func TestCurrentCellsPerRun(t *testing.T) {
	full := goodProbe()
	part := partialRun("2026-12-18", ProbeCell{State: "verified", Evidence: "fx/effects.json#Gate", Note: "p"})
	ps := []ProbeRun{full, part}
	if got := LatestBySurface(ps)["cli"]; got.Partial || got.SurfaceVersion != "1.0.126" {
		t.Fatalf("LatestBySurface picked %+v, want the full run", got)
	}
	cur := currentCells(ps)["cli"]
	if g := cur["Gate"]; g.Version != "1.0.125" || g.Date != "2026-12-18" || g.Cell.Note != "p" {
		t.Errorf("Gate = %+v, want the partial run's cell, version without suffix", g)
	}
	if g := cur["Closeout"]; g.Version != "1.0.126" || g.Date != "2026-12-15" {
		t.Errorf("Closeout = %+v, want the full run's cell", g)
	}
	// Only partial runs: the latest of them is the surface's run.
	if got := LatestBySurface([]ProbeRun{part})["cli"]; got.SurfaceVersion != "1.0.125+win" {
		t.Errorf("only-partial surface: got %+v", got)
	}
	// Same date: the later entry wins.
	tie := partialRun("2026-12-15", ProbeCell{State: "failed", Evidence: "fx/capture.json", Note: "cli t"})
	if g := currentCells([]ProbeRun{full, tie})["cli"]["Gate"]; g.Cell.State != "failed" {
		t.Errorf("tie: Gate = %+v, want the later entry", g)
	}
	// A newer full run saying not_run wins over an older partial verified.
	newer := withCell(goodProbe(), "Gate", ProbeCell{State: "not_run", Note: "n"})
	newer.Date = "2026-12-20"
	if g := currentCells([]ProbeRun{part, newer})["cli"]["Gate"]; g.Cell.State != "not_run" {
		t.Errorf("newer full run: Gate = %+v, want not_run", g)
	}
}

// F-0654 crit. 2: the column check accepts a capability verified only by a partial run.
func TestColumnBackedByPartialRun(t *testing.T) {
	full := withCell(goodProbe(), "Gate", ProbeCell{State: "not_run", Note: "n"})
	part := partialRun("2026-12-18", ProbeCell{State: "verified", Evidence: "fx/effects.json#Gate"})
	if err := CheckColumnBacked([]ProbeRun{full, part}, probeRows()); err != nil {
		t.Fatalf("capability verified by a partial run rejected: %v", err)
	}
	if err := CheckColumnBacked([]ProbeRun{full}, probeRows()); err == nil {
		t.Fatal("control: not_run Gate passed")
	}
}

// F-0654 crit. 2: ties. Two full runs of one date: the later entry is the
// surface's run; a partial listed before a full run of the same date loses.
func TestRunTies(t *testing.T) {
	a, b := goodProbe(), goodProbe()
	b.SurfaceVersion = "1.0.130"
	if got := LatestBySurface([]ProbeRun{a, b})["cli"]; got.SurfaceVersion != "1.0.130" {
		t.Errorf("full tie: got %s, want the later entry", got.SurfaceVersion)
	}
	part := partialRun("2026-12-15", ProbeCell{State: "failed", Evidence: "fx/capture.json", Note: "cli t"})
	if g := currentCells([]ProbeRun{part, a})["cli"]["Gate"]; g.Cell.State != "verified" || g.Version != "1.0.126" {
		t.Errorf("partial listed first, same date: Gate = %+v, want the later full run", g)
	}
}

// F-0654 crit. 2: a surface with only partial runs shows not_run for a
// capability no run carries, and the column check does not count it verified.
func TestRenderMissingCellIsNotRun(t *testing.T) {
	part := ProbeRun{Surface: "cli", SurfaceVersion: "1.0.127", Date: "2026-12-18", Partial: true, Cells: map[string]ProbeCell{"Work reminder (end of turn)": {State: "verified"}}}
	got := renderBySurface(ProviderCopilot, "Copilot", copilotIntro, []ProbeRun{part})
	if !strings.Contains(got, "| Research reminder (end of turn) | not_run |") || strings.Contains(got, "|  |") {
		t.Errorf("missing cell not rendered as not_run:\n%s", got)
	}
	if err := CheckColumnBacked([]ProbeRun{part}, []ParityRow{{Capability: "Gate", Copilot: "x"}}); err == nil {
		t.Error("a capability no run carries counted as verified")
	}
}

func codexRun(surface string, cells map[string]ProbeCell) ProbeRun {
	return ProbeRun{Surface: surface, SurfaceVersion: "0.169.0", Date: "2026-12-21", CerneVersion: "dev", Plan: "scripted (no model)", Cells: cells}
}

// F-0659 crit. 5
func TestCodexColumnBackedByProbes(t *testing.T) {
	rows := []ParityRow{
		{Capability: "Gate", Codex: "PreToolUse deny"},
		{Capability: "Compact", Codex: degraded + ": PreCompact not wired yet"},
		{Capability: "Cursor only", Codex: NotApplicable},
	}
	cell := func(st string) map[string]ProbeCell {
		return map[string]ProbeCell{"Gate": {State: st, Evidence: "x", Note: "n"}, "Compact": {State: "not_run", Note: "n"}}
	}
	if err := CheckCodexColumn([]ProbeRun{codexRun("exec", cell("verified")), codexRun("cli", cell("not_run"))}, rows); err != nil {
		t.Errorf("verified plus not_run must pass: %v", err)
	}
	for _, st := range []string{"failed", "degraded"} {
		if err := CheckCodexColumn([]ProbeRun{codexRun("exec", cell(st))}, rows); !errors.Is(err, ErrProbeSchema) {
			t.Errorf("%s on a covered row = %v, want ErrProbeSchema", st, err)
		}
	}
	// the same failure on a row parity.go already degrades is the documented limit
	rows[0].Codex = degraded + ": hook not delivered on exec"
	if err := CheckCodexColumn([]ProbeRun{codexRun("exec", cell("failed"))}, rows); err != nil {
		t.Errorf("failed on a degraded row with a reason must pass: %v", err)
	}
	rows[0].Codex = degraded
	if err := CheckCodexColumn([]ProbeRun{codexRun("exec", cell("verified"))}, rows); !errors.Is(err, ErrProbeSchema) {
		t.Errorf("a degraded marker without a reason = %v, want ErrProbeSchema", err)
	}
}

// F-0659 crit. 5: the embedded Codex matrix agrees with today's parity rows.
func TestEmbeddedCodexProbesBackTheCodexColumn(t *testing.T) {
	ps, err := CodexProbes()
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateProbes(ProviderCodex, ps, ParityRows(), "../.."); err != nil {
		t.Fatalf("embedded Codex matrix: %v", err)
	}
	if err := CheckCodexColumn(ps, ParityRows()); err != nil {
		t.Fatalf("Codex column contradicted by the matrix: %v", err)
	}
}

// F-0659 crit. 3: a Codex run needs a known surface and a seen proof; the
// Copilot surfaces are not Codex ones.
func TestCodexProbesEvidence(t *testing.T) {
	root := probeRoot(t)
	rows := []ParityRow{{Capability: "Gate", Codex: "PreToolUse deny"}}
	ok := codexRun("exec", map[string]ProbeCell{"Gate": {State: "verified", Evidence: "fx/effects.json#Gate"}})
	if err := ValidateProbes(ProviderCodex, []ProbeRun{ok}, rows, root); err != nil {
		t.Fatalf("good Codex run: %v", err)
	}
	cases := map[string]ProbeRun{
		"vscode is Copilot's":   codexRun("vscode", ok.Cells),
		"no seen proof":         codexRun("exec", map[string]ProbeCell{"Gate": {State: "verified", Evidence: "fx/effects.json#Closeout"}}),
		"no effects fragment":   codexRun("exec", map[string]ProbeCell{"Gate": {State: "verified", Evidence: "fx/effects.json"}}),
		"capability omitted":    codexRun("exec", map[string]ProbeCell{}),
		"not_run without a why": codexRun("exec", map[string]ProbeCell{"Gate": {State: "not_run"}}),
	}
	for name, p := range cases {
		if err := ValidateProbes(ProviderCodex, []ProbeRun{p}, rows, root); !errors.Is(err, ErrProbeSchema) {
			t.Errorf("%s: err = %v, want ErrProbeSchema", name, err)
		}
	}
}

// F-0660 crit. 4: the compaction row is covered only while the probe verified
// it; a failed cell on a surface refuses the covered row, and the row back at
// degraded with its reason is the documented limit.
func TestCodexCompactionRowNeedsItsProbe(t *testing.T) {
	var row ParityRow
	for _, r := range ParityRows() {
		if r.Capability == "Handoff code through compaction" {
			row = r
		}
	}
	if d, _ := row.Degraded(ProviderCodex); d {
		t.Fatalf("the compaction row is degraded for Codex: %q", row.Codex)
	}
	cell := func(st string) []ProbeRun {
		return []ProbeRun{codexRun("exec", map[string]ProbeCell{row.Capability: {State: st, Evidence: "x", Note: "n"}}), codexRun("cli", map[string]ProbeCell{row.Capability: {State: "not_run", Note: "n"}})}
	}
	if err := CheckCodexColumn(cell("verified"), []ParityRow{row}); err != nil {
		t.Errorf("verified exec plus a not_run TUI must pass: %v", err)
	}
	if err := CheckCodexColumn(cell("failed"), []ParityRow{row}); !errors.Is(err, ErrProbeSchema) {
		t.Errorf("failed exec on the covered row = %v, want ErrProbeSchema", err)
	}
	row.Codex = degraded + ": the resume did not reach the model on exec"
	if err := CheckCodexColumn(cell("failed"), []ParityRow{row}); err != nil {
		t.Errorf("degraded with a reason must pass a failed cell: %v", err)
	}
}
