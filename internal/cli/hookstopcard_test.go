package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	wantParts(t, r, c.id, "criterion(s) 2 (")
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
	wantParts(t, c.stop(t, ""), c.id, "result.md was not sent by this session", "cerne sync")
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

// F-0771 crit. 5
func TestStopCardFallsBackWhenAReadFails(t *testing.T) {
	for name, breakIt := range map[string]func(t *testing.T, c devCard) string{
		"manifest": func(t *testing.T, c devCard) string {
			mustWrite(t, filepath.Join(c.projDir, ".docs", ".manifest.json"), "{")
			return ""
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newDevCard(t)
			c.sendResult(t, wholeResult)
			transcript := breakIt(t, c)
			wantParts(t, c.stop(t, transcript), "cerne: feature "+c.id+" is in development as this turn ends. Before stopping, reflect finished tasks in plan.md")
			if r := c.stop(t, transcript); r != "" {
				t.Errorf("once per session and card, got:\n%s", r)
			}
		})
	}
}
