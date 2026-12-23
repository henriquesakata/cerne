package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/lint"
)

func dose(findings []lint.Finding, person int, changed map[string]time.Time) string {
	var b bytes.Buffer
	printNextDoses(&b, findings, person, changed)
	return b.String()
}

// F-0726 crit. 2: at most 3 of the agent's findings, blocking first, then the
// most recently changed, each with the command that clears it.
func TestNextDosesShowsThreeBlockingThenRecent(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 1, d, 0, 0, 0, 0, time.UTC) }
	findings := []lint.Finding{
		{Rule: lint.RuleStatusInBody, File: "advisory.md", Detail: "d"}, // advisory, newest
		{Rule: lint.RuleBrokenLink, File: "old.md", Detail: "d"},
		{Rule: lint.RuleBrokenLink, File: "new.md", Detail: "d", Fix: "cerne errata add F-0001"},
		{Rule: lint.RuleMissingGateDoc, Entity: "F-0007", Detail: "no result"},
		{Rule: lint.RuleStaleWork, Entity: "W-0001", Detail: "run 'cerne work done W-0001' or not"},
	}
	out := dose(findings, 0, map[string]time.Time{"advisory.md": day(9), "old.md": day(1), "new.md": day(2)})
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("want 3 findings and the rest line:\n%s", out)
	}
	// new.md (blocking, dated) before old.md; the undated blocking ones keep
	// report order after them; the advisory one waits.
	for i, want := range []string{"BROKEN-LINK new.md", "BROKEN-LINK old.md", "MISSING-GATE-DOC F-0007"} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("line %d = %q, want %q", i, lines[i], want)
		}
	}
	for i, want := range []string{"→ cerne errata add F-0001", "→ cerne lint", "→ cerne lint --feature F-0007"} {
		if !strings.HasSuffix(lines[i], want) {
			t.Errorf("line %d = %q, want suffix %q", i, lines[i], want)
		}
	}
	work := dose(findings[4:], 0, nil)
	if !strings.HasSuffix(strings.TrimRight(work, "\n"), "→ cerne work done W-0001") {
		t.Errorf("the command the finding names is its command:\n%s", work)
	}
}

// F-0726 crit. 3: the rest is one line, with both totals and the command.
func TestNextDosesRestLine(t *testing.T) {
	for _, c := range []struct {
		agent, person int
		want          string // "" = no rest line
	}{
		{0, 0, ""},
		{1, 0, ""},
		{3, 0, ""},
		{40, 0, "40 yours, 0 for the person to decide"},
		{0, 5, "0 yours, 5 for the person to decide"},
		{2, 5, "2 yours, 5 for the person to decide"},
	} {
		out := dose(manyFindings(lint.RuleBrokenLink, c.agent), c.person, nil)
		rest := ""
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, "for the person") {
				rest = l
			}
		}
		if c.want == "" {
			if rest != "" || strings.Count(out, "BROKEN-LINK") != c.agent {
				t.Errorf("%d/%d: want the findings only:\n%s", c.agent, c.person, out)
			}
			continue
		}
		if !strings.Contains(rest, c.want) || !strings.Contains(rest, "all: cerne lint") || !strings.Contains(rest, "cerne ui") {
			t.Errorf("%d/%d: rest line = %q, want %q", c.agent, c.person, rest, c.want)
		}
		if got := strings.Count(out, "BROKEN-LINK"); got != min(c.agent, 3) {
			t.Errorf("%d/%d: %d findings shown", c.agent, c.person, got)
		}
	}
}

// F-0726 crit. 4: the block never passes 1,200 characters.
func TestNextDosesFitsTheBudget(t *testing.T) {
	long := strings.Repeat("ação muito longa ", 60)
	var findings []lint.Finding
	for i := range 40 {
		findings = append(findings, lint.Finding{Rule: lint.RuleCriterionWithoutTest,
			Entity: fmt.Sprintf("F-%04d", i), File: fmt.Sprintf("content/features/F-%04d/%s.md", i, strings.Repeat("x", 80)),
			Detail: long + "'cerne " + strings.Repeat("y", 300) + "'", Fix: "cerne " + strings.Repeat("z", 400)})
	}
	out := "DEBTS (cerne lint):\n" + dose(findings, 9999, nil)
	if n := utf8.RuneCountInString(out); n > 1200 {
		t.Fatalf("block has %d characters:\n%s", n, out)
	}
	if !strings.Contains(out, "→ cerne lint --feature F-0000") {
		t.Errorf("a command too long to print whole gives way to the lint filter:\n%s", out)
	}
}

// F-0726 crit. 2, 3, 8, 9: through the command. The person's findings are only
// counted, --all and --json still carry everything, and a downgraded finding
// stays out of the queue (N-0244).
func TestNextDosesThroughTheCommand(t *testing.T) {
	projDir, _, _ := setupProject(t)
	for i := range 5 {
		mustExec(t, projDir, "feature", "new", fmt.Sprintf("Cartao numero %c", 'a'+i), "--context", "why")
	}
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v", err)
	}
	block := out[strings.Index(out, "DEBTS"):]
	if got := strings.Count(block, " → "); got != 3 {
		t.Errorf("findings shown = %d, want 3:\n%s", got, block)
	}
	all, err := execCerne(t, "next", "--all", "--dir", projDir)
	if err != nil || !strings.Contains(all, "UNTAGGED-LIVE (") || strings.Contains(all, "for the person") {
		t.Fatalf("--all lists every finding as before (%v):\n%s", err, all)
	}
	js, err := execCerne(t, "next", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("next --json: %v", err)
	}
	var q struct {
		Debts []map[string]any `json:"debts"`
	}
	if err := json.Unmarshal([]byte(js), &q); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(q.Debts) < 5 {
		t.Fatalf("--json debts = %d, want all", len(q.Debts))
	}
	for _, d := range q.Debts {
		if _, ok := d["owner"]; ok {
			t.Fatalf("--json changed shape: %v", d)
		}
	}
}

// F-0726 crit. 9: a downgraded finding is neither shown nor counted.
func TestOwnedCountsSkipDowngraded(t *testing.T) {
	findings := []lint.Finding{
		{Rule: lint.RuleStaleNote}, {Rule: lint.RuleStaleNote, Downgraded: true},
		{Rule: lint.RuleStalePending}, {Rule: lint.RuleBrokenLink},
	}
	if got := countPerson(findings); got != 2 {
		t.Fatalf("person = %d, want 2 (stale-pending counts, downgraded does not)", got)
	}
}
