package cost

import (
	"slices"
	"testing"
)

// interruptLine is a user line the harness writes when the person interrupts.
func interruptLine(min int, text string) string {
	return userLine("s", at(min), []any{map[string]any{"type": "text", "text": text}}, nil)
}

// TestReadSessionMarksInterruptionsAndCompactions (F-0687 crit. 1, 2): a
// typed message is a human prompt; the harness's own message, an interruption
// (either text) and a compact summary are not; the summary becomes a tick of
// its own and the interruption a prompt flagged as such, without any text.
func TestReadSessionMarksInterruptionsAndCompactions(t *testing.T) { // F-0687 crit. 1, 2
	root := t.TempDir()
	p := writeLines(t, root, "-tmp-p/s.jsonl",
		userLine("s", at(1), "typed by the person", nil),
		userLine("s", at(2), "a task notification", map[string]any{"isMeta": true}),
		userLine("s", at(3), "another session says", map[string]any{"promptSource": "system"}),
		interruptLine(4, interruptedByUser),
		interruptLine(5, interruptedForToolUse),
		userLine("s", at(6), "SUMMARY-TEXT", map[string]any{"isCompactSummary": true}),
		userLine("s", at(7), "typed again", nil),
	)
	_, ticks, err := readSession("s", []tfile{{rel: "-tmp-p/s.jsonl", abs: p}})
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		typ              tickType
		human, interrupt bool
	}
	var got, want []row
	for _, k := range ticks {
		got = append(got, row{k.typ, k.human, k.interrupt})
	}
	want = []row{
		{tickPrompt, true, false},
		{tickPrompt, false, false},
		{tickPrompt, false, false},
		{tickPrompt, false, true},
		{tickPrompt, false, true},
		{tickCompact, false, false},
		{tickPrompt, true, false},
	}
	if len(got) != len(want) {
		t.Fatalf("ticks = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tick %d = %v, want %v", i, got[i], want[i])
		}
	}
}

// TestCompactionTickLeavesTheTimingAlone (F-0687 crit. 2): a compact summary
// is not a timed line — the pause around it measures as if it were absent.
func TestCompactionTickLeavesTheTimingAlone(t *testing.T) { // F-0687 crit. 2
	lines := []string{
		userLine("s", at(0), "go", nil),
		asst(at(1), "m1"),
		userLine("s", at(10), "again", nil), // 9 mn of wait
		asst(at(11), "m2"),
	}
	with := append(slices.Clone(lines[:2]), userLine("s", at(5), "SUMMARY", map[string]any{"isCompactSummary": true}), lines[2], lines[3])
	a := timingOf(t, timingFixture(t, lines...), "F-0001")
	b := timingOf(t, timingFixture(t, with...), "F-0001")
	if a.HumanWaitSeconds != 9*mn || b.HumanWaitSeconds != a.HumanWaitSeconds || b.ActiveSeconds != a.ActiveSeconds {
		t.Fatalf("wait %d active %d with a compaction, want %d and %d", b.HumanWaitSeconds, b.ActiveSeconds, a.HumanWaitSeconds, a.ActiveSeconds)
	}
}
