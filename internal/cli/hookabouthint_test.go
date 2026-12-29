package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// longRequest has 16 significant terms and no word of a note's title.
const longRequest = "alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november oscar papa"

const aboutLine = "cerne: before you write the spec, ask the base once: `cerne context --about \"<question>\"`, " +
	"repeating --about for 2 to 4 short questions; what it does not answer, the project has not recorded."

func promptHint(t *testing.T, sess, projDir, prompt string, extra ...string) string {
	t.Helper()
	out, err := execCerneStdin(t, promptJSON(t, sess, projDir, prompt), append([]string{"hook", "prompt-notes"}, extra...)...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// F-0774 crit. 8: a long request with no matching note gets one line that
// suggests the command, once per session, also in Copilot's envelope; a short
// one, one of 15 terms or one a note matches gets none.
func TestPromptSuggestsContextAbout(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"Webhook do cliente retorna timeout após deploy", "b"}})
	for name, prompt := range map[string]string{
		"short":    "how do I rename a branch?",
		"15 terms": strings.TrimSuffix(longRequest, " papa"),
		"a note":   "webhook do cliente retorna timeout após deploy\n" + longRequest,
	} {
		if out := promptHint(t, "sess-"+name, projDir, prompt); strings.Contains(out, "--about") {
			t.Errorf("%s: %s", name, out)
		}
	}
	// The note was shown already: that is still no absence.
	if out := promptHint(t, "sess-a note", projDir, "webhook do cliente retorna timeout após deploy\n"+longRequest); out != "" {
		t.Errorf("a shown note: %s", out)
	}
	c := contextEnvelope(t, promptHint(t, "sess-a", projDir, longRequest))
	if c.HookSpecificOutput.AdditionalContext != aboutLine {
		t.Fatalf("block = %q", c.HookSpecificOutput.AdditionalContext)
	}
	if out := promptHint(t, "sess-a", projDir, longRequest+" quebec"); out != "" {
		t.Errorf("second long request: %s", out)
	}
	var cp copilotContext
	if out := promptHint(t, "sess-cp", projDir, longRequest, "--format", "copilot"); json.Unmarshal([]byte(out), &cp) != nil || cp.AdditionalContext != aboutLine {
		t.Errorf("copilot: %s", out)
	}
}

// F-0774 crit. 8: no line in a subagent, on Cursor, with the setting off, with
// no index, or in a session bound to a card; a work with no card is no card.
func TestPromptSuggestsNothingWhereItShould(t *testing.T) {
	projDir := contextProject(t)
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")
	for name, extra := range map[string]map[string]any{
		"subagent": {"agent_id": "a1"},
		"cursor":   {"cursor_version": "3.25.6"},
	} {
		extra["session_id"], extra["cwd"], extra["prompt"] = "sess-"+name, projDir, longRequest
		raw, err := json.Marshal(extra)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := execCerneStdin(t, string(raw), "hook", "prompt-notes"); err != nil || out != "" {
			t.Errorf("%s: %v %q", name, err, out)
		}
	}
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	f.State = domain.StateInDevelopment
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess-card", "F-0001"); err != nil {
		t.Fatal(err)
	}
	if out := promptHint(t, "sess-card", projDir, longRequest); out != "" {
		t.Errorf("bound to a card: %s", out)
	}
	startBoundWork(t, projDir, repoDir, "sess-work", "Look around")
	if out := promptHint(t, "sess-work", projDir, longRequest); !strings.Contains(out, "--about") {
		t.Errorf("a work with no card: %q", out)
	}
	db := filepath.Join(filepath.Dir(repoDir), "index.db")
	if err := os.Rename(db, db+".away"); err != nil {
		t.Fatal(err)
	}
	if out := promptHint(t, "sess-noindex", projDir, longRequest); out != "" {
		t.Errorf("no index: %s", out)
	}
	if err := os.Rename(db+".away", db); err != nil {
		t.Fatal(err)
	}
	cernerc := filepath.Join(projDir, ".cernerc")
	if err := os.WriteFile(cernerc, append(mustRead(t, cernerc), []byte("\n[hooks]\nprompt_notes = false\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := promptHint(t, "sess-off", projDir, longRequest); out != "" {
		t.Errorf("setting off: %s", out)
	}
}
