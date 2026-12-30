package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

// devCard is a card in development with .docs/ pulled, worked on by the agent
// session sess, which is bound to it.
type devCard struct {
	projDir, origin, repoDir, id, sess string
}

const twoCriteria = "## Objetivo e critérios de aceitação\n\n1. um\n2. dois"

func newDevCard(t *testing.T) devCard {
	t.Helper()
	projDir, origin, repoDir := setupProject(t)
	id := startFeature(t, projDir, repoDir)
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, twoCriteria))
	commitBackend(t, repoDir)
	c := devCard{projDir: projDir, origin: origin, repoDir: repoDir, id: id}
	c.session(t, "sess-card")
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	if err := app.BindSession(filepath.Dir(repoDir), c.sess, id); err != nil {
		t.Fatalf("BindSession: %v", err)
	}
	return c
}

// session makes the following commands run as the agent session sess.
func (c *devCard) session(t *testing.T, sess string) {
	t.Helper()
	c.sess = sess
	t.Setenv("CERNE_SESSION", sess)
	t.Setenv("CERNE_ACTOR", "agent:test")
}

// doc is the .docs/ path of the card's document name, relative to the project.
func (c devCard) doc(name string) string {
	return ".docs/current/features/" + c.id + "-feature-a/" + name
}

func (c devCard) edit(t *testing.T, name, body string) {
	t.Helper()
	mustWrite(t, filepath.Join(c.projDir, filepath.FromSlash(c.doc(name))), realDoc(c.id, body))
}

func (c devCard) push(t *testing.T, args ...string) string {
	t.Helper()
	out, err := execCerne(t, append(append([]string{"push"}, args...), "--dir", c.projDir)...)
	if err != nil {
		t.Fatalf("push: %v\n%s", err, out)
	}
	return out
}

// sendResult writes result.md and pushes it.
func (c devCard) sendResult(t *testing.T, body string) {
	t.Helper()
	c.edit(t, "result.md", body)
	c.push(t)
}

const wholeResult = "Entregue. Critério 1 e critério 2 provados."

// stop runs the Claude Code Stop hook with the transcript path and returns the
// reminder, "" when it said nothing.
func (c devCard) stop(t *testing.T, transcript string) string {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"session_id": c.sess, "cwd": c.projDir, "transcript_path": transcript})
	out, err := execCerneStdin(t, string(b), "hook", "stop-check")
	if err != nil {
		t.Fatalf("stop-check: %v\n%s", err, out)
	}
	if strings.TrimSpace(out) == "" {
		return ""
	}
	var env stopContext
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("envelope %q: %v", out, err)
	}
	return env.HookSpecificOutput.AdditionalContext
}

func (c devCard) marker() string {
	return filepath.Join(filepath.Dir(c.repoDir), stopRemindedSubdir, c.sess)
}

func wantParts(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("reminder lacks %q:\n%s", w, got)
		}
	}
}

// F-0771 crit. 1, 6
func TestStopCardSilentWhenNothingIsMissing(t *testing.T) {
	c := newDevCard(t)
	c.sendResult(t, wholeResult)
	// Nothing reaches the remote: the decision is local.
	if err := os.RemoveAll(c.origin); err != nil {
		t.Fatal(err)
	}
	if r := c.stop(t, ""); r != "" {
		t.Errorf("nothing missing: want silence, got:\n%s", r)
	}
	if _, err := os.Stat(c.marker()); err == nil {
		t.Error("silence wrote the marker")
	}
	c.edit(t, "plan.md", "Passo 2.")
	wantParts(t, c.stop(t, ""), c.id, c.doc("plan.md"), "cerne sync")
}

// F-0771 crit. 1, 2
func TestStopCardNamesAHalfResult(t *testing.T) {
	c := newDevCard(t)
	c.sendResult(t, "Entregue. Critério 1 provado.")
	r := c.stop(t, "")
	// The hook never tells the agent to close the card: it says what is wrong,
	// the expected form and how to send the fix.
	wantParts(t, r, c.id, "criterion(s) 2 (", "Form: cite", "fix it in result.md and run `cerne sync`")
	for _, no := range []string{"cerne feature complete", "cerne pull"} {
		if strings.Contains(r, no) {
			t.Errorf("reminder carries %q:\n%s", no, r)
		}
	}
	if strings.Contains(r, "not sent by this session") {
		t.Errorf("the result was sent:\n%s", r)
	}
}

// F-0771 crit. 1, 2, 6
func TestStopCardNamesAResultNotSentByThisSession(t *testing.T) {
	c := newDevCard(t)
	c.sendResult(t, wholeResult)
	c.session(t, "sess-other")
	if err := app.BindSession(filepath.Dir(c.repoDir), c.sess, c.id); err != nil {
		t.Fatal(err)
	}
	wantParts(t, c.stop(t, ""), c.id, "result.md was not sent by this session", "check the stored result", "this session's evidence", "cerne sync")
	if r := c.stop(t, ""); r != "" {
		t.Errorf("once per session and card, got:\n%s", r)
	}
}

// F-0771 crit. 2
func TestStopCardNamesAnUnsentResultEdit(t *testing.T) {
	c := newDevCard(t)
	c.sendResult(t, wholeResult)
	c.edit(t, "result.md", wholeResult+" Mais uma prova.")
	r := c.stop(t, "")
	wantParts(t, r, c.doc("result.md"), "not sent")
	if strings.Contains(r, c.doc("plan.md")) {
		t.Errorf("an unchanged document is named:\n%s", r)
	}
	if again := c.stop(t, ""); again != "" {
		t.Errorf("once per session and card, got:\n%s", again)
	}
}

// F-0771 crit. 2: a file push refuses is not something to sync.
func TestStopCardIgnoresAFilePushRefuses(t *testing.T) {
	c := newDevCard(t)
	c.sendResult(t, wholeResult)
	c.edit(t, "notes.md", "Rascunho.")
	if r := c.stop(t, ""); r != "" {
		t.Errorf("stray file: got\n%s", r)
	}
}

// F-0771 crit. 5
func TestStopCardFallsBackWhenAReadFails(t *testing.T) {
	for name, breakIt := range map[string]func(t *testing.T, c devCard) string{
		"manifest": func(t *testing.T, c devCard) string {
			mustWrite(t, filepath.Join(c.projDir, ".docs", ".manifest.json"), "{")
			return ""
		},
		"transcript": func(t *testing.T, c devCard) string { return filepath.Join(t.TempDir(), "gone.jsonl") },
	} {
		t.Run(name, func(t *testing.T) {
			c := newDevCard(t)
			c.sendResult(t, wholeResult)
			transcript := breakIt(t, c)
			wantParts(t, c.stop(t, transcript), "cerne: feature "+c.id+" is in development as this turn ends. Before stopping, accumulate evidence in result.md")
			if r := c.stop(t, transcript); r != "" {
				t.Errorf("once per session and card, got:\n%s", r)
			}
		})
	}
}

// editLine is a Claude Code transcript line editing the project file rel at at.
func (c devCard) editLine(t *testing.T, rel string, at time.Time) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": "assistant", "timestamp": at, "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "id": "toolu_e", "name": "Edit", "input": map[string]any{"file_path": filepath.Join(c.projDir, rel)}}}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const oldNotice = "the evidence in result.md may be old"

func (c devCard) staleMarker() string {
	return filepath.Join(filepath.Dir(c.repoDir), stopStaleSubdir, c.sess+" "+c.id)
}

// The edits are placed an hour before or after the recorded send, never against
// a measured delay.
func earlier() time.Time { return time.Now().UTC().Add(-time.Hour) }
func later() time.Time   { return time.Now().UTC().Add(time.Hour) }

// F-0771 crit. 1, 4
func TestStopCardReportsOldEvidenceOnce(t *testing.T) {
	c := newDevCard(t)
	c.sendResult(t, wholeResult)
	before := closeoutTranscript(t, c.editLine(t, "main.go", earlier()), c.editLine(t, c.doc("plan.md"), later()))
	if r := c.stop(t, before); r != "" {
		t.Errorf("no project edit after the send: got\n%s", r)
	}
	after := closeoutTranscript(t, c.editLine(t, "main.go", later()))
	wantParts(t, c.stop(t, after), c.id, oldNotice, "cerne sync")
	if _, err := os.Stat(c.marker()); err == nil {
		t.Error("the old-evidence notice spent the closeout's marker")
	}
	if r := c.stop(t, after); r != "" {
		t.Errorf("once per session and card, got:\n%s", r)
	}
}

// F-0771 crit. 4: after the closeout already went out.
func TestStopCardReportsOldEvidenceAfterAReminder(t *testing.T) {
	c := newDevCard(t)
	wantParts(t, c.stop(t, ""), "not sent by this session")
	c.sendResult(t, wholeResult)
	wantParts(t, c.stop(t, closeoutTranscript(t, c.editLine(t, "main.go", later()))), oldNotice)
}

// F-0771 crit. 2, 4: both in one message, and both spent by it.
func TestStopCardReportsOldEvidenceWithWhatIsMissing(t *testing.T) {
	c := newDevCard(t)
	c.sendResult(t, wholeResult)
	c.edit(t, "plan.md", "Passo 2.")
	after := closeoutTranscript(t, c.editLine(t, "main.go", later()))
	wantParts(t, c.stop(t, after), c.doc("plan.md"), oldNotice)
	for _, m := range []string{c.marker(), c.staleMarker()} {
		if _, err := os.Stat(m); err != nil {
			t.Errorf("marker not written: %v", err)
		}
	}
	if r := c.stop(t, after); r != "" {
		t.Errorf("second stop: got\n%s", r)
	}
}

// F-0771 crit. 4: Codex and Copilot, each from its own transcript.
func TestStopCardReportsOldEvidenceOnCodexAndCopilot(t *testing.T) {
	t.Run("codex", func(t *testing.T) {
		c := newDevCard(t)
		c.sendResult(t, wholeResult)
		rollout := func(at time.Time) string {
			b, _ := json.Marshal(map[string]any{"timestamp": at, "type": "event_msg", "payload": map[string]any{"type": "item_completed", "thread_id": "thread", "turn_id": "turn",
				"item": map[string]any{"type": "FileChange", "status": "completed", "changes": map[string]any{filepath.Join(c.projDir, "main.go"): map[string]any{"type": "add"}}}}})
			p := filepath.Join(t.TempDir(), "rollout-2026-12-28T10-00-00-thread.jsonl")
			mustWrite(t, p, string(b)+"\n")
			return p
		}
		if r := codexStop(t, c.projDir, c.sess, rollout(earlier()), nil); r != "" {
			t.Errorf("edit before the send: got\n%s", r)
		}
		wantParts(t, codexStop(t, c.projDir, c.sess, rollout(later()), nil), oldNotice)
	})
	t.Run("copilot", func(t *testing.T) {
		c := newDevCard(t)
		c.sendResult(t, wholeResult)
		events := func(at time.Time) string {
			b, _ := json.Marshal(map[string]any{"type": "assistant.message", "timestamp": at, "data": map[string]any{"toolRequests": []any{
				map[string]any{"toolCallId": "t1", "name": "create", "arguments": map[string]any{"path": filepath.Join(c.projDir, "main.go")}}}}})
			p := filepath.Join(t.TempDir(), "events.jsonl")
			mustWrite(t, p, string(b)+"\n")
			return p
		}
		if r := stopReason(t, c.projDir, c.sess, events(earlier()), nil); r != "" {
			t.Errorf("edit before the send: got\n%s", r)
		}
		// N-0232: under Copilot both layers run; only its own delivers.
		t.Setenv("COPILOT_CLI", "1")
		after := events(later())
		if r := c.stop(t, after); r != "" {
			t.Errorf(".claude layer under Copilot: got\n%s", r)
		}
		wantParts(t, stopReason(t, c.projDir, c.sess, after, nil), oldNotice)
	})
}

// F-0771 crit. 4: Cursor's transcript does not show the edits.
func TestStopCardSkipsOldEvidenceOnCursor(t *testing.T) {
	c := newDevCard(t)
	c.sendResult(t, wholeResult)
	b, _ := json.Marshal(map[string]any{"session_id": c.sess, "cursor_version": "3.0", "workspace_roots": []string{c.projDir}, "status": "completed",
		"transcript_path": closeoutTranscript(t, c.editLine(t, "main.go", later()))})
	out, err := execCerneStdin(t, string(b), "hook", "stop-check")
	if err != nil || out != "" {
		t.Errorf("cursor: %q, %v", out, err)
	}
}

// F-0803 crit. 12: a card with a plan is asked for its result, never to tick
// tasks in the plan.
func TestStopCardAsksNoTickInThePlan(t *testing.T) {
	c := newDevCard(t)
	writeDoc(t, c.repoDir, c.id, "plan.md", realDoc(c.id, "Uma armadilha."))
	commitBackend(t, c.repoDir)
	r := c.stop(t, "")
	wantParts(t, r, c.id, "result.md", "accumulate the evidence in it")
	if strings.Contains(r, "plan.md") || strings.Contains(r, "finished tasks") {
		t.Errorf("the reminder still sends to the plan:\n%s", r)
	}
}
