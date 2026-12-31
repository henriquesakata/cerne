package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	judgeTask  = "THIS SESSION'S TASK: F-0001 — Feature A"
	judgeOther = "Outro trabalho em andamento"
)

// blindFixture is a session bound to F-0001, directly or through a work, with
// another work in progress and a caveat on the clone.
func blindFixture(t *testing.T, throughWork bool) (projDir, repoDir string) {
	t.Helper()
	boardOff(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	t.Setenv("COPILOT_CLI", "")
	t.Setenv("CLAUDECODE", "")
	projDir, _, repoDir = setupProject(t)
	newFeature(t, projDir, "Feature A", 1)
	caveatNew(t, projDir, "Aviso que fica", "--gist", "Vale para todos.", "--until", inDays(7))
	startBoundWork(t, projDir, repoDir, "sess-b", judgeOther)
	if throughWork {
		startBoundWork(t, projDir, repoDir, "sess-a", "Julgar a feature A", "--ref", "F-0001")
		return projDir, repoDir
	}
	// Only a card in development holds a session's binding.
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	f.State = domain.StateInDevelopment
	// Pushed, or the pack's sync would discard it.
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "start F-0001", store.SaveFeature(repoDir, f)
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess-a", "F-0001"); err != nil {
		t.Fatal(err)
	}
	return projDir, repoDir
}

func openPack(t *testing.T, projDir, repoDir string) {
	t.Helper()
	if err := app.RecordJudgePack(repoDir, projDir, "F-0001", "A", 1, ""); err != nil {
		t.Fatal(err)
	}
}

// scriptText is the text the script before F-0805 built from its two reads,
// with the trailing newlines its $() dropped.
func scriptText(t *testing.T, projDir, payload string, rules ...string) (string, bool) {
	t.Helper()
	list, err := execCerne(t, "work", "list", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	channel, err := execCerneStdin(t, payload, "hook", "channel", "--point", "subagent")
	if err != nil {
		t.Fatal(err)
	}
	head := hooks.SubagentRules()
	if len(rules) > 0 {
		head = rules[0]
	}
	text := head + "\n" + strings.TrimRight(list, "\n")
	c := strings.TrimRight(channel, "\n")
	if c != "" {
		text += "\n\n" + c
	}
	return text, c != ""
}

// claudeBlock is what the installed SubagentStart script did: the text it
// built from the two commands, then the envelope with the payload.
func claudeBlock(t *testing.T, projDir, rules string) (in, out string) {
	t.Helper()
	payload := sessionPayload("sess-a", projDir, "")
	in, _ = scriptText(t, projDir, payload, rules)
	t.Setenv("CERNE_HOOK_PAYLOAD", payload)
	raw, err := execCerneStdin(t, in, "hook", "envelope", "--event", "SubagentStart")
	if err != nil {
		t.Fatal(err)
	}
	var env sessionContext
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	return in, env.HookSpecificOutput.AdditionalContext
}

func copilotBlock(t *testing.T, projDir string) string {
	t.Helper()
	t.Setenv("COPILOT_CLI", "1")
	p := copilotJSON(t, map[string]any{"sessionId": "sess-a", "cwd": projDir, "agentId": "sub-1", "parentAgentId": "sess-a"})
	raw, err := execCerneStdin(t, p, "hook", "subagent-context", "--format", "copilot")
	if err != nil {
		t.Fatal(err)
	}
	var env subagentContext
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	return env.AdditionalContext
}

// harnessBlocks is the subagent block of each harness.
var harnessBlocks = map[string]func(*testing.T, string) string{
	"claude": func(t *testing.T, p string) string {
		_, out := claudeBlock(t, p, hooks.SubagentRules())
		return out
	},
	"codex": func(t *testing.T, p string) string {
		return codexSubagentContext(t, codexSubagentPayload(t, "sess-a", p))
	},
	"copilot": copilotBlock,
}

func assertBlind(t *testing.T, ctx string) {
	t.Helper()
	for _, bad := range []string{"THIS SESSION'S", "F-0001", "Feature A", judgeOther, "ACTIVE WORK", "- BEFORE acting"} {
		if strings.Contains(ctx, bad) {
			t.Errorf("a blind judge would read %q:\n%s", bad, ctx)
		}
	}
	for _, want := range []string{
		"cerne is the documentation source of truth", "- Picking up a NON-feature task",
		"NEVER run `cerne feature approve`", "## Caveats", "CV-0001",
	} {
		if !strings.Contains(ctx, want) {
			t.Errorf("the block lost %q:\n%s", want, ctx)
		}
	}
}

func assertWhole(t *testing.T, ctx string) {
	t.Helper()
	for _, want := range []string{judgeTask, "- BEFORE acting", "cerne work list"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("the block lost %q:\n%s", want, ctx)
		}
	}
}

// B-0176: with a judge pack open on the session's card, the subagent gets the
// rules and the caveats, not the task nor the work list.
func TestSubagentBlockHidesTaskFromBlindJudge(t *testing.T) {
	for name, block := range harnessBlocks {
		for _, throughWork := range []bool{false, true} {
			via := map[bool]string{false: "card", true: "work"}[throughWork]
			t.Run(name+"/"+via, func(t *testing.T) {
				projDir, repoDir := blindFixture(t, throughWork)
				openPack(t, projDir, repoDir)
				assertBlind(t, block(t, projDir))
			})
		}
	}
}

// B-0176: a closed pack, or one 24 h old, brings task and list back.
func TestSubagentBlockReturnsWhenPackIsDone(t *testing.T) {
	for name, block := range harnessBlocks {
		t.Run(name, func(t *testing.T) {
			projDir, repoDir := blindFixture(t, true)
			openPack(t, projDir, repoDir)
			at := func(age time.Duration) {
				then := time.Now().Add(age)
				now = func() time.Time { return then }
			}
			t.Cleanup(func() { now = time.Now })
			at(23 * time.Hour)
			assertBlind(t, block(t, projDir))
			at(24 * time.Hour)
			assertWhole(t, block(t, projDir))

			now = time.Now
			packs, err := app.OpenJudgePacks(repoDir, "F-0001")
			if err != nil || len(packs) != 1 {
				t.Fatalf("packs = %v, %v", packs, err)
			}
			if err := app.CloseJudgePack(repoDir, projDir, "F-0001", packs[0].ID, 1, "A", "win"); err != nil {
				t.Fatal(err)
			}
			assertWhole(t, block(t, projDir))
		})
	}
}

// B-0176: with no pack the envelope passes the script's text byte for byte,
// and a clone whose events cannot be read gives the whole block (N-0021).
func TestSubagentBlockWholeWithoutReadablePack(t *testing.T) {
	projDir, repoDir := blindFixture(t, true)
	in, out := claudeBlock(t, projDir, hooks.SubagentRules())
	if out != in {
		t.Errorf("no pack changed the block:\n%q\n%q", in, out)
	}
	assertWhole(t, out)

	openPack(t, projDir, repoDir)
	if err := os.WriteFile(filepath.Join(repoDir, "events", "zz-torn.ndjson"), []byte("{torn\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, block := range harnessBlocks {
		t.Run(name, func(t *testing.T) { assertWhole(t, block(t, projDir)) })
	}
}

// B-0176: a script installed by an older cerne carries other rules; the list is
// cut by its header and the rest stays as it was.
func TestEnvelopeCutsListFromOlderScriptText(t *testing.T) {
	projDir, repoDir := blindFixture(t, true)
	openPack(t, projDir, repoDir)
	const head = "old rules line one\n- an old bullet\n\n"
	_, out := claudeBlock(t, projDir, head+"ACTIVE WORK RIGHT NOW (cerne work list):")
	want := head + "## Caveats"
	if !strings.HasPrefix(out, want) || strings.Contains(out, judgeOther) || strings.Contains(out, "ACTIVE WORK") {
		t.Errorf("got:\n%q\nwant prefix %q", out, want)
	}
}

// B-0176: a work title may hold a blank line; nothing of the list is left
// after it, with or without caveats to follow.
func TestSubagentBlockHidesListPastBlankLineInTitle(t *testing.T) {
	for _, name := range []string{"claude", "copilot"} {
		for _, caveats := range []bool{true, false} {
			t.Run(name+map[bool]string{true: "/caveats", false: "/no caveats"}[caveats], func(t *testing.T) {
				projDir, repoDir := blindFixture(t, true)
				startBoundWork(t, projDir, repoDir, "sess-c", "Multi line title\n\nsecond paragraph SECRET-TAIL")
				startBoundWork(t, projDir, repoDir, "sess-d", "Judge of the delivery", "--ref", "F-0001")
				if !caveats {
					if out, err := execCerne(t, "caveat", "done", "CV-0001", "--note", "fim", "--dir", projDir); err != nil {
						t.Fatalf("%v\n%s", err, out)
					}
				}
				openPack(t, projDir, repoDir)
				ctx := harnessBlocks[name](t, projDir)
				for _, bad := range []string{"SECRET-TAIL", "Judge of the delivery", "F-0001"} {
					if strings.Contains(ctx, bad) {
						t.Errorf("a blind judge would read %q:\n%s", bad, ctx)
					}
				}
				if got := strings.Contains(ctx, "## Caveats"); got != caveats {
					t.Errorf("caveats in the block = %v, want %v:\n%s", got, caveats, ctx)
				}
			})
		}
	}
}

// B-0176: every card a bound work refs counts, not only the first, and each
// keeps its own packs: a pair label of one card closes nothing of another.
func TestSubagentBlockHidesForAnyCardOfTheWork(t *testing.T) {
	for _, c := range []struct {
		name  string
		draws func(t *testing.T, projDir, repoDir string)
	}{
		{"open on the second ref", func(t *testing.T, projDir, repoDir string) {
			drawPack(t, projDir, repoDir, "F-0002", "")
		}},
		{"same pair label closed on the first ref", func(t *testing.T, projDir, repoDir string) {
			drawPack(t, projDir, repoDir, "F-0002", "tela")
			drawPack(t, projDir, repoDir, "F-0001", "tela")
			packs, err := app.OpenJudgePacks(repoDir, "F-0001")
			if err != nil || len(packs) != 1 {
				t.Fatalf("packs = %v, %v", packs, err)
			}
			if err := app.CloseJudgePack(repoDir, projDir, "F-0001", packs[0].ID, 1, "A", "win"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			projDir, repoDir := blindFixture(t, true)
			newFeature(t, projDir, "Feature B", 2)
			startBoundWork(t, projDir, repoDir, "sess-q", "Fila de dois cards", "--ref", "F-0001,F-0002")
			c.draws(t, projDir, repoDir)
			ctx := codexSubagentContext(t, codexSubagentPayload(t, "sess-q", projDir))
			if strings.Contains(ctx, "THIS SESSION'S") || strings.Contains(ctx, "- BEFORE acting") {
				t.Errorf("a blind judge would read the task:\n%s", ctx)
			}
		})
	}
}

func drawPack(t *testing.T, projDir, repoDir, id, pair string) {
	t.Helper()
	if err := app.RecordJudgePack(repoDir, projDir, id, "A", 1, pair); err != nil {
		t.Fatal(err)
	}
}
