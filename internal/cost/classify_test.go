package cost

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
)

// jline is one synthetic transcript line of any type, content as Claude Code
// writes it (a string or a block list).
func jline(sess, agent, typ string, ts time.Time, content any) string {
	o := map[string]any{"type": typ, "timestamp": ts.Format(time.RFC3339Nano), "sessionId": sess, "isSidechain": true, "agentId": agent,
		"message": map[string]any{"role": typ, "content": content}}
	raw, _ := json.Marshal(o)
	return string(raw)
}

func ask(sess, agent string, ts time.Time, text string) string {
	return jline(sess, agent, "user", ts, text)
}

func toolResult(sess, agent string, ts time.Time, body string) string {
	return jline(sess, agent, "user", ts, []map[string]any{{"type": "tool_result", "tool_use_id": "t1", "content": body}})
}

func reply(sess, agent string, ts time.Time, text string) string {
	return jline(sess, agent, "assistant", ts, []map[string]any{{"type": "text", "text": text}})
}

const diffFence = "=== CRITÉRIOS (início) ===\n1. x\n=== CRITÉRIOS (fim) ===\n\n=== DIFF (início) ===\ndiff --git a/x b/x\n=== DIFF (fim) ==="

// classOf writes one subagent transcript (kind is its agentType) and returns
// the class readSession gives its messages.
func classOf(t *testing.T, kind string, lines ...string) string {
	t.Helper()
	return msgOf(t, kind, lines...).class
}

// msgOf writes one subagent transcript and returns its one message as readSession gives it.
func msgOf(t *testing.T, kind string, lines ...string) msg {
	t.Helper()
	root := t.TempDir()
	usage := tmsg{ts: at(9), id: "u", req: "r", agent: "x", c: cc(1, 0, 0, 1)}.line("s")
	p := writeLines(t, root, "-tmp-p/s/subagents/agent-x.jsonl", append(lines, usage)...)
	if kind != "" {
		writeLines(t, root, "-tmp-p/s/subagents/agent-x.meta.json", `{"agentType":"`+kind+`"}`)
	}
	msgs, _, err := readSession("s", []tfile{{rel: "-tmp-p/s/subagents/agent-x.jsonl", abs: p}})
	if err != nil || len(msgs) != 1 {
		t.Fatalf("readSession: %v, %d msgs", err, len(msgs))
	}
	return msgs[0]
}

// bashCall is an assistant line with one Bash tool_use.
func bashCall(agent string, ts time.Time, cmd string) string {
	return jline("s", agent, "assistant", ts, []map[string]any{{"type": "tool_use", "id": "t1", "name": "Bash", "input": map[string]any{"command": cmd}}})
}

// TestCommitMakesABuilder (F-0601 crit. 1, 2, 3): a general-purpose subagent
// that ran git commit in a Bash call is a builder, whichever form it took; one
// that only read git is not; the commit beats the critic fences and the judge
// verdict, and a role bound to the subagent still wins.
func TestCommitMakesABuilder(t *testing.T) {
	roleOfLines := func(b Bind, lines ...string) string {
		return roleOf(b, msgOf(t, "general-purpose", append([]string{ask("s", "x", at(1), "Faça X.")}, lines...)...))
	}
	for _, cmd := range []string{"git commit -m x", "cd web && git commit -m x", "git -C ../repo commit -m x", "rtk git commit -m x", `sh -c "git add . && git commit -m x"`, `sh -c "git commit -m x"`} {
		if got := roleOfLines(Bind{}, bashCall("x", at(2), cmd)); got != "builder" { // F-0601 crit. 1
			t.Errorf("%q: role = %q, want builder", cmd, got)
		}
	}
	for _, cmd := range []string{"git log --grep commit", "git show HEAD", "git status", "git commit-tree abc", `grep -rn "git commit" .`, `grep -rn "git commit -m" .`, `git log --grep "git commit msg"`, `echo "git commit done"`} {
		if got := roleOfLines(Bind{}, bashCall("x", at(2), cmd)); got != "other" { // F-0601 crit. 2
			t.Errorf("%q: role = %q, want other", cmd, got)
		}
	}
	critic := []string{ask("s", "x", at(1), "Ataque o diff:\n"+diffFence), bashCall("x", at(2), "git commit -m x"), reply("s", "x", at(3), "ok\nVEREDITO: A")}
	m := msgOf(t, "general-purpose", critic...)
	if got := roleOf(Bind{}, m); got != "builder" { // F-0601 crit. 3
		t.Errorf("committer with the critic fences: role = %q, want builder", got)
	}
	if got := roleOf(Bind{Role: "judge"}, m); got != "judge" {
		t.Errorf("bound role: %q, want judge", got)
	}
}

// TestClassifyRole (F-0396 crit. 1): judge by the verdict line ending its last
// reply or asked in its first message; critic by agentType code-reviewer or by
// the diff fence in the first message or in a tool_result; both signals, judge.
func TestClassifyRole(t *testing.T) {
	askVerdict := "Compare A e B. Termine com a linha fixa `VEREDITO: A`, `VEREDITO: B` ou `VEREDITO: EMPATE`."
	for _, c := range []struct {
		name, kind string
		lines      []string
		want       string
	}{
		{"judge, verdict asked in the first message", "general-purpose",
			[]string{ask("s", "x", at(1), askVerdict), reply("s", "x", at(2), "Penso.")}, "judge"},
		{"judge, only 'read this file', verdict ends the last reply", "general-purpose",
			[]string{ask("s", "x", at(1), "Leia /tmp/a.md e /tmp/b.md."), toolResult("s", "x", at(2), "texto"), reply("s", "x", at(3), "Porque sim.\n\nVEREDITO: B")}, "judge"},
		{"critic, diff fence inline", "general-purpose",
			[]string{ask("s", "x", at(1), "Ataque o diff:\n"+diffFence), reply("s", "x", at(2), "Achei um bug.")}, "critic"},
		{"critic, reads the package from a file (cat -n prefix)", "general-purpose",
			[]string{ask("s", "x", at(1), "Leia /tmp/pacote.md"), toolResult("s", "x", at(2), "     1→# Pacote\n     3→=== CRITERIA (start) ===\n     5→=== CRITERIA (end) ===\n     7→=== DIFF (start) ===\n     8→+x"), reply("s", "x", at(3), "Achado 1.")}, "critic"},
		{"critic, code-reviewer", "code-reviewer", []string{ask("s", "x", at(1), "Revise."), reply("s", "x", at(2), "ok")}, "critic"},
		{"both signals: judge", "general-purpose",
			[]string{ask("s", "x", at(1), "Leia o pacote."), toolResult("s", "x", at(2), diffFence), reply("s", "x", at(3), "VERDICT: TIE")}, "judge"},
		{"a diff fence without the criteria fence is no Gauntlet package", "general-purpose",
			[]string{ask("s", "x", at(1), "Veja:\n=== DIFF (início) ===\n+x\n=== DIFF (fim) ==="), reply("s", "x", at(2), "ok")}, ""},
		{"no signal", "general-purpose", []string{ask("s", "x", at(1), "Faça X."), reply("s", "x", at(2), "Feito.")}, ""},
		{"source code that mentions the fence is no diff", "general-purpose",
			[]string{ask("s", "x", at(1), "Leia artifact.go"), toolResult("s", "x", at(2), "     36\t\"=== DIFF (início) ===\", \"=== DIFF (fim) ===\","), reply("s", "x", at(3), "ok")}, ""},
		{"a brief citing the verdict shape is not asking for it", "general-purpose",
			[]string{ask("s", "x", at(1), "O juiz fecha com VEREDITO: A|B|EMPATE."), reply("s", "x", at(2), "ok")}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := classOf(t, c.kind, c.lines...); got != c.want {
				t.Fatalf("class = %q, want %q", got, c.want)
			}
		})
	}
}

// TestFenceMatchesTheArtifact pins the classifier's fence to the one the real
// gauntlet artifact writes, in both languages.
func TestFenceMatchesTheArtifact(t *testing.T) {
	for _, l := range doclang.Langs() {
		art, err := gauntlet.Assemble(gauntlet.Input{Lang: l, Spec: "## " + doclang.Sections(doclang.Spec, l)[1] + "\n\n1. x\n", Diff: "diff --git a/x b/x\n"})
		if err != nil {
			t.Fatal(err)
		}
		if got := classOf(t, "general-purpose", ask("s", "x", at(1), "Leia."), toolResult("s", "x", at(2), art)); got != "critic" {
			t.Errorf("lang %v: artifact read gives class %q, want critic", l, got)
		}
	}
}

// TestStampAttributesGauntletRolesWithoutAttribute (F-0396 crit. 9): the cost
// of a feature whose critic and judge ran as general-purpose subagents, with
// no `cost attribute`, comes out by role critic and judge — and a role bound
// to a subagent still wins over what its transcript says.
func TestStampAttributesGauntletRolesWithoutAttribute(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateImplemented)
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl", tmsg{ts: at(2), id: "m", req: "r", c: cc(1, 0, 0, 1)}.line("s"))
	use := func(agent string, n int, c Counters) string {
		return tmsg{ts: at(n), id: agent, req: "r", agent: agent, c: c}.line("s")
	}
	writeLines(t, in.Roots[0], "-tmp-p/s/subagents/agent-c.jsonl",
		ask("s", "c", at(3), "Ataque o diff:\n"+diffFence), use("c", 4, cc(2, 0, 0, 2)))
	writeLines(t, in.Roots[0], "-tmp-p/s/subagents/agent-j.jsonl",
		ask("s", "j", at(5), "Leia /tmp/a.md"), reply("s", "j", at(6), "Razão.\nVEREDITO: A"), use("j", 7, cc(4, 0, 0, 4)))
	writeLines(t, in.Roots[0], "-tmp-p/s/subagents/agent-o.jsonl",
		ask("s", "o", at(8), "Leia /tmp/a.md"), reply("s", "o", at(9), "VEREDITO: B"), use("o", 10, cc(8, 0, 0, 8)))
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	if err := AppendBind(in.CacheDir, Bind{Session: "s", Agent: "o", Entity: "F-0001", Harness: HarnessClaudeCode, Role: "builder", Retro: true, TS: at(11)}); err != nil {
		t.Fatal(err)
	}
	want := map[string]Counters{"main": cc(1, 0, 0, 1), "critic": cc(2, 0, 0, 2), "judge": cc(4, 0, 0, 4), "builder": cc(8, 0, 0, 8)}
	if r := compute(t, in, "F-0001"); !reflect.DeepEqual(r.ByRole, want) {
		t.Fatalf("ByRole = %+v, want %+v", r.ByRole, want)
	}
}

// TestDevSubagentStaysBuilder (F-0396): a dev subagent that tested the
// artifact — both fences in its tool results, a verdict line ending its last
// reply — is a builder in the stamp and left out of the backfill, which
// classifies by the same precedence.
func TestDevSubagentStaysBuilder(t *testing.T) {
	lines := []string{ask("s", "x", at(1), "Implemente o artifact."), toolResult("s", "x", at(2), diffFence), reply("s", "x", at(3), "Testei.\nVEREDITO: A")}
	if got := classOf(t, "dev", lines...); got != "" {
		t.Fatalf("class of a dev = %q, want none", got)
	}

	in := fixture(t)
	anchored(t, in, "F-0001", domain.StateImplemented, cc(1000, 0, 0, 1000), nil)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	mainMsg(t, in, "s")
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(1))
	writeLines(t, in.Roots[0], "-tmp-p/s/subagents/agent-d.jsonl", append([]string{
		ask("s", "d", at(2), "Implemente o artifact."), toolResult("s", "d", at(3), diffFence), reply("s", "d", at(5), "Testei.\nVEREDITO: A"),
	}, tmsg{ts: at(4), id: "dd", req: "r", agent: "d", c: cc(3, 0, 0, 3)}.line("s"))...)
	writeMeta(t, in.Roots[0], "s", "d", "dev")
	if r := compute(t, in, "F-0002"); r.ByRole["builder"] != cc(3, 0, 0, 3) || r.ByRole["judge"] != (Counters{}) {
		t.Errorf("ByRole = %+v, want the dev as builder", r.ByRole)
	}
	if b, err := BackfillRoles(in, time.Time{}); err != nil || len(b.Features)+len(b.Ambiguous)+len(b.NoAnchor)+b.Unattributed != 0 {
		t.Errorf("backfill = %+v, %v; want the dev left out", b, err)
	}
}

// TestRoleScanCited (F-0411): the scan keeps the F-/T-/B-/E- ids the first prompt
// cites — sorted, once each — and none from a later message or a tool result.
func TestRoleScanCited(t *testing.T) {
	var s roleScan
	s.feed([]byte(ask("s", "x", at(1), "Review F-0002 and T-0003, then F-0002 again; B-0004 and E-0005 count. F-00012 and XF-0005 no match; F-0006.md yes.\n```diff\n+ // F-0099\n```\nand F-0007 after the fence.")))
	s.feed([]byte(ask("s", "x", at(2), "also F-0009")))
	s.feed([]byte(toolResult("s", "x", at(3), "F-0010")))
	if want := []string{"B-0004", "E-0005", "F-0002", "F-0006", "F-0007", "T-0003"}; !reflect.DeepEqual(s.citedIDs(), want) {
		t.Errorf("cited = %v, want %v", s.citedIDs(), want)
	}
}

// TestBackfillIgnoresTheCommitSignal (F-0601 crit. 4): the backfill reports the
// same with a git commit in the transcript as without — it writes critic and
// judge only, and a committing critic is still a critic to it.
func TestBackfillIgnoresTheCommitSignal(t *testing.T) {
	report := func(commit bool) Backfill {
		in := fixture(t)
		anchored(t, in, "F-0001", domain.StateImplemented, cc(1000, 1000, 1000, 1000), nil)
		mainMsg(t, in, "s1")
		bindAt(t, in.CacheDir, "s1", "", "F-0001", at(1))
		lines := []string{ask("s1", "c", at(2), "Ataque:\n"+diffFence)}
		if commit {
			lines = append(lines, bashCall("c", at(3), "git commit -m x"))
		}
		writeLines(t, in.Roots[0], "-tmp-p/s1/subagents/agent-c.jsonl", append(lines, tmsg{ts: at(4), id: "c1", req: "r", agent: "c", c: cc(2, 0, 0, 2)}.line("s1"))...)
		b, err := BackfillRoles(in, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	with, without := report(true), report(false)
	if len(without.Features) != 1 || !reflect.DeepEqual(with, without) {
		t.Fatalf("with commit %+v, without %+v; want equal and one feature", with, without)
	}
}

// F-0766 crit. 1: a card of a linked base is not a card the prompt cites.
func TestRoleScanIgnoresBaseIDs(t *testing.T) {
	var s roleScan
	s.feed([]byte(ask("s", "x", at(1), "Review F-0002, the way plat:F-0003 does.")))
	if want := []string{"F-0002"}; !reflect.DeepEqual(s.citedIDs(), want) {
		t.Errorf("cited = %v, want %v", s.citedIDs(), want)
	}
}
