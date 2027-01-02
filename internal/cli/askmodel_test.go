package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// askCLIProject is a claude-cli project whose claude is a shell script: it
// appends its argv to calls and then runs body.
func askCLIProject(t *testing.T, body string) (projDir, repoDir, calls string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake CLI is a shell script")
	}
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	projDir, _, repoDir = setupProject(t, "finance")
	if out, err := execCerne(t, "feature", "new", "Boletos", "--context", "ctx de teste", "--module", "finance", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	fake := filepath.Join(dir, "claude")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH")) // "claude", as a person has it
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho \"$@\" >> "+calls+"\ncat >/dev/null\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg, root, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.LLM = project.LLMConfig{Mode: "claude-cli"}
	if err := project.SaveConfig(root, cfg); err != nil {
		t.Fatal(err)
	}
	return projDir, repoDir, calls
}

const okJSON = `echo '{"type":"result","result":"Resposta.","modelUsage":{"claude-haiku-4-5-20260101":{"inputTokens":5,"outputTokens":2}}}'`

func argvOf(t *testing.T, calls string) string {
	t.Helper()
	raw, err := os.ReadFile(calls)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(raw)
}

// F-0828 crit. 6: an agent cannot write ask.model; a person can.
func TestAskModelIsHumanOnly(t *testing.T) {
	projDir, _, _ := askCLIProject(t, okJSON)
	t.Setenv("CERNE_ACTOR", "agent")
	if out, err := execCerne(t, "settings", "set", "ask.model", "haiku", "--scope", "project", "--dir", projDir); err == nil {
		t.Fatalf("an agent wrote ask.model:\n%s", out)
	}
	if got := project.AskModel(projDir); got != "" {
		t.Fatalf("AskModel = %q after the refusal", got)
	}
	t.Setenv("CERNE_ACTOR", "human")
	if out, err := execCerne(t, "settings", "set", "ask.model", "haiku", "--scope", "host", "--dir", projDir); err != nil {
		t.Fatalf("a person: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "settings", "unset", "ask.model", "--scope", "host", "--dir", projDir); err != nil || project.AskModel(projDir) != "" {
		t.Fatalf("unset: %v\n%s", err, out)
	}
}

// F-0828 crit. 7, 8, 9: ask asks for ask.model and says which model answered;
// empty, it passes no model. A spec draft never gets it.
func TestAskUsesAskModel(t *testing.T) {
	projDir, _, calls := askCLIProject(t, okJSON)
	if _, _, err := execCerneSplit(t, "ask", "o que é boletos?", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	if got := argvOf(t, calls); strings.Contains(got, "--model") {
		t.Fatalf("empty ask.model passed a model: %s", got)
	}
	t.Setenv("CERNE_ACTOR", "human")
	if err := project.SetSetting(projDir, "ask.model", "project", "haiku"); err != nil {
		t.Fatal(err)
	}
	_, stderr, err := execCerneSplit(t, "ask", "o que é boletos?", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := argvOf(t, calls); !strings.Contains(got, "--model haiku") {
		t.Errorf("argv = %s", got)
	}
	// An alias that comes back with the full id is no switch.
	if !strings.Contains(stderr, "answered by claude-haiku-4-5-20260101 (5 input tokens with cache, 2 output tokens)") {
		t.Errorf("stderr = %q", stderr)
	}
	os.Remove(calls)
	_, _ = execCerne(t, "spec", "draft", "F-0001", "--dir", projDir) // the fake writes no document: only its argv matters
	if got := argvOf(t, calls); got == "" || strings.Contains(got, "haiku") {
		t.Errorf("spec draft argv = %q", got)
	}
}

// F-0828 crit. 9, 11: a refused model or an expired login, in JSON with exit 1
// or 0, delivers the sources, says the result and that the model came from
// ask.model, and never tries another model.
func TestAskModelFailureSaysWhereTheModelCameFrom(t *testing.T) {
	for name, c := range map[string]struct{ body, cause string }{
		"bad model, exit 1": {`echo '{"type":"result","is_error":true,"result":"There is an issue with the selected model (nope)."}'; exit 1`, "selected model (nope)"},
		"bad model, exit 0": {`echo '{"type":"result","is_error":true,"result":"There is an issue with the selected model (nope)."}'`, "selected model (nope)"},
		"login":             {`echo '{"type":"result","is_error":true,"result":"Not logged in"}'; exit 1`, "Not logged in"},
		"long error":        {`printf '%0500d\n' 0 >&2; exit 1`, "000000"},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, repoDir, calls := askCLIProject(t, c.body)
			t.Setenv("CERNE_ACTOR", "human")
			if err := project.SetSetting(projDir, "ask.model", "project", "nope"); err != nil {
				t.Fatal(err)
			}
			stdout, stderr, err := execCerneSplit(t, "ask", "o que é boletos?", "--dir", projDir)
			if err != nil || !strings.Contains(stdout, "Question: o que é boletos?") {
				t.Fatalf("no fallback: %v\n%s", err, stdout)
			}
			if !strings.Contains(stderr, c.cause) || !strings.Contains(stderr, `); the model asked for, "nope", comes from ask.model; here are the sources`) {
				t.Errorf("stderr = %q", stderr)
			}
			if n := strings.Count(argvOf(t, calls), "\n"); n != 1 || !strings.Contains(argvOf(t, calls), "--model nope") {
				t.Errorf("calls = %q, want one, with --model nope", argvOf(t, calls))
			}
			if answerLines(t, repoDir) != nil {
				t.Error("a failure wrote an answer record")
			}
		})
	}
}

// F-0828 crit. 10: a value starting with "-" written by hand, in either scope,
// reaches no CLI and does not fall back to the default model.
func TestAskModelLeadingDashByHand(t *testing.T) {
	for _, scope := range []string{"project", "host"} {
		t.Run(scope, func(t *testing.T) {
			projDir, _, calls := askCLIProject(t, okJSON)
			path := filepath.Join(os.Getenv("CERNE_CONFIG_DIR"), "settings.toml")
			if scope == "project" {
				path = filepath.Join(projDir, ".cernerc")
			}
			raw, _ := os.ReadFile(path)
			if err := os.WriteFile(path, append(raw, []byte("\n[ask]\nmodel = \"--dangerously-skip-permissions\"\n")...), 0o600); err != nil {
				t.Fatal(err)
			}
			stdout, stderr, err := execCerneSplit(t, "ask", "o que é boletos?", "--dir", projDir)
			if err != nil || !strings.Contains(stdout, "Question:") || !strings.Contains(stderr, "comes from ask.model") || !strings.Contains(stderr, "starts with '-'") {
				t.Fatalf("ask = %v %q", err, stderr)
			}
			if got := argvOf(t, calls); got != "" {
				t.Errorf("the CLI ran: %s", got)
			}
		})
	}
}
