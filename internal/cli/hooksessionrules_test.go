package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
)

// TestHookSessionRules: F-0547 crit. 4 — the subcommand prints the knowledge
// block only when project.knowledge is on, and nothing otherwise.
func TestHookSessionRules(t *testing.T) {
	projDir, _, _ := setupProjectIn(t, "en")
	t.Setenv("CLAUDE_PROJECT_DIR", projDir)
	out, err := execCerne(t, "hook", "session-rules")
	if err != nil || out != "" {
		t.Fatalf("code project: err = %v, out = %q, want nothing", err, out)
	}
	markKnowledge(t, projDir)
	out, err = execCerne(t, "hook", "session-rules")
	want := hooks.KnowledgeRules(doclang.EN) + "\n\n" + guide.Names(Root()) + "\n"
	if err != nil || out != want {
		t.Fatalf("knowledge project: err = %v\n got: %q\nwant: %q", err, out, want)
	}
	// F-0809 crit. 4
	if len(out) > 4200 {
		t.Errorf("the knowledge block is %d bytes, the ceiling is 4200", len(out))
	}
	// F-0809 crit. 1, 6: every agent gets the same text, from the mark alone.
	ctxOut, err := execCerneStdin(t, hookJSON(t, "s", projDir, "", nil, nil), "hook", "session-context")
	if err != nil || !strings.HasPrefix(contextEnvelope(t, ctxOut).HookSpecificOutput.AdditionalContext, hooks.KnowledgeRules(doclang.EN)+"\n\n") {
		t.Errorf("session-context does not open with the knowledge rules: %v\n%s", err, ctxOut)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", t.TempDir())
	if out, err := execCerne(t, "hook", "session-rules"); err != nil || out != "" {
		t.Fatalf("outside a project: err = %v, out = %q", err, out)
	}
}

// TestHookSessionContext_KnowledgeRules: F-0547 crit. 7 — session-context
// (Cursor and the other providers) carries the same Go text.
// F-0834 crit. 7: the security review adds nothing here; the limit is unchanged.
func TestHookSessionContext_KnowledgeRules(t *testing.T) {
	projDir, _, _ := setupProjectIn(t, "en")
	markKnowledge(t, projDir)
	payload := hookJSON(t, "s", projDir, "", nil, nil)
	out, err := execCerneStdin(t, payload, "hook", "session-context", "--format", "cursor")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, gone := range []string{"HUMAN GATES", "GAUNTLET", "Picking up a FEATURE"} {
		if strings.Contains(out, gone) {
			t.Errorf("knowledge session context carries %q", gone)
		}
	}
	for _, want := range []string{"WHO DECIDES", "cerne note new", "NON-feature", "DUPLICATE GUARD"} {
		if !strings.Contains(out, want) {
			t.Errorf("knowledge session context lacks %q\n%s", want, out)
		}
	}
}

// F-0589 crit. 7: features.enabled off gives the rules without the feature flow
// even with project.knowledge off, on both session-start paths.
// F-0809 crit. 5: they are not the rules of a knowledge project.
func TestSessionRulesWhenFeatureFlowOff(t *testing.T) {
	projDir, _, _ := setupProjectIn(t, "en")
	t.Setenv("CLAUDE_PROJECT_DIR", projDir)
	if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "hook", "session-rules")
	want := hooks.SessionRules(true, doclang.EN, true) + "\n\n" + guide.Names(Root()) + "\n"
	if err != nil || out != want {
		t.Fatalf("session-rules: err = %v\n got: %q\nwant: %q", err, out, want)
	}
	ctxOut, err := execCerneStdin(t, hookJSON(t, "s", projDir, "", nil, nil), "hook", "session-context", "--format", "cursor")
	if err != nil || !strings.Contains(ctxOut, "KNOWLEDGE") || strings.Contains(ctxOut, "HUMAN GATES") {
		t.Fatalf("session-context: err = %v, want the knowledge rules\n%s", err, ctxOut)
	}
}

// F-0605 crit. 1: the two-line "cerne commands (names only)" block comes right after the rules, in
// the full, light and knowledge modes of session-context and in the knowledge
// session-rules the Claude Code script prints.
func TestSessionStartCarriesTheCommandNames(t *testing.T) {
	projDir, _, _ := setupProjectIn(t, "en")
	t.Setenv("CLAUDE_PROJECT_DIR", projDir)
	names := guide.Names(Root())
	payload := hookJSON(t, "s", projDir, "", nil, nil)
	context := func() string {
		t.Helper()
		out, err := execCerneStdin(t, payload, "hook", "session-context")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return contextEnvelope(t, out).HookSpecificOutput.AdditionalContext
	}
	check := func(mode, rules string) {
		t.Helper()
		want := rules + "\n\n" + names + "\n\nACTIVE WORK RIGHT NOW"
		if got := context(); !strings.Contains(got, want) {
			t.Errorf("%s: names not right after the rules:\n%s", mode, got)
		}
	}
	check("full", hooks.SessionRules(true, doclang.EN, false))
	setGauntlet(t, projDir, "off")
	check("light", hooks.SessionRules(false, doclang.EN, false))
	setGauntlet(t, projDir, "")
	markKnowledge(t, projDir)
	check("knowledge", hooks.KnowledgeRules(doclang.EN))
	out, err := execCerne(t, "hook", "session-rules")
	if want := hooks.KnowledgeRules(doclang.EN) + "\n\n" + names + "\n"; err != nil || out != want {
		t.Errorf("session-rules: err = %v\n got: %q\nwant: %q", err, out, want)
	}
}

// F-0605 crit. 1: `cerne hook command-names` prints the names block and
// nothing else, in a project or outside one, for the Claude Code script.
func TestHookCommandNames(t *testing.T) {
	want := guide.Names(Root()) + "\n"
	for name, dir := range map[string]string{"outside a project": t.TempDir(), "in a project": func() string { p, _, _ := setupProjectIn(t, "en"); return p }()} {
		t.Setenv("CLAUDE_PROJECT_DIR", dir)
		if out, err := execCerne(t, "hook", "command-names"); err != nil || out != want {
			t.Errorf("%s: err = %v\n got: %q\nwant: %q", name, err, out, want)
		}
	}
}
