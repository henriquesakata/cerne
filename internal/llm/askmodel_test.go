package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// argsOf runs one completion and returns every argv the CLI was given, with the
// throwaway directory of each call left out.
func argsOf(t *testing.T, p Provider, fail string) [][]string {
	t.Helper()
	c, ok := p.(*cliProvider)
	if !ok {
		t.Fatalf("%T is not a CLI provider", p)
	}
	var calls [][]string
	c.run = func(_ context.Context, _, _ string, args []string, _ string) (string, string, error) {
		var kept []string
		for _, a := range args {
			if strings.Contains(a, "cerne-cli-") {
				a = "TMP"
			}
			kept = append(kept, a)
		}
		calls = append(calls, kept)
		if fail != "" && len(calls) == 1 {
			return "", "", errors.New(fail)
		}
		return "ok", "", nil
	}
	_, _, _ = CompleteAsk(t.Context(), p, "q")
	return calls
}

// after is the argument following flag, "" when flag is absent.
func after(args []string, flags ...string) string {
	for i, a := range args[:max(len(args)-1, 0)] {
		if slices.Contains(flags, a) {
			return args[i+1]
		}
	}
	return ""
}

// F-0828 crit. 7, 8: every mode that calls a model asks for ask.model, even with
// an old llm.provider stored; empty, the argv is the one NewProvider builds.
func TestAskProviderAsksTheModel(t *testing.T) {
	for _, mode := range []string{ModeClaudeCLI, ModeCodexCLI, ModeGeminiCLI, ModeCursorCLI, ModeCopilotCLI} {
		cfg := project.LLMConfig{Mode: mode, Provider: "anthropic", Model: "kept-out"}
		with, err := NewAskProvider(cfg, "small-model")
		if err != nil {
			t.Fatal(err)
		}
		got := argsOf(t, with, "")
		if len(got) == 0 || after(got[0], "--model", "-m") != "small-model" {
			t.Errorf("%s: argv %v, want small-model", mode, got)
		}
		empty, err := NewAskProvider(cfg, "")
		if err != nil {
			t.Fatal(err)
		}
		today, err := NewProvider(cfg)
		if err != nil {
			t.Fatal(err)
		}
		a, b := argsOf(t, empty, ""), argsOf(t, today, "")
		if len(a) != 1 || len(b) != 1 || !slices.Equal(a[0], b[0]) || slices.Contains(a[0], "--model") || slices.Contains(a[0], "-m") {
			t.Errorf("%s: empty ask.model argv %v, today's %v", mode, a, b)
		}
		if today.(*cliProvider).model != "" {
			t.Errorf("%s: NewProvider carries a model", mode)
		}
	}
}

// F-0828 crit. 9: the second attempt for an old Claude Code keeps the model.
func TestAskClaudeRetryKeepsTheModel(t *testing.T) {
	p, err := NewAskProvider(project.LLMConfig{Mode: ModeClaudeCLI}, "haiku")
	if err != nil {
		t.Fatal(err)
	}
	calls := argsOf(t, p, "unknown option '--safe-mode'")
	if len(calls) != 2 || after(calls[1], "--model") != "haiku" {
		t.Errorf("calls = %v, want a retry with --model haiku", calls)
	}
}

// F-0828 crit. 7, 8: the API gets ask.model in the body, llm.model without it,
// and a provider with no llm.model takes ask.model.
func TestAskProviderSendsTheModelToTheAPI(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"ok"}],"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()
	t.Setenv("TEST_LLM_KEY", "sk-test")
	for _, c := range []struct{ provider, model, ask, want string }{
		{"anthropic", "own", "cheap", "cheap"},
		{"anthropic", "own", "", "own"},
		{"openai", "", "cheap", "cheap"},
	} {
		p, err := NewAskProvider(project.LLMConfig{Mode: "byo-key", Provider: c.provider, Model: c.model, KeyEnv: "TEST_LLM_KEY", BaseURL: srv.URL}, c.ask)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := CompleteAsk(t.Context(), p, "q"); err != nil || !strings.Contains(body, `"model":"`+c.want+`"`) {
			t.Errorf("%+v: body %s, err %v", c, body, err)
		}
	}
}

// F-0828 crit. 10: a value that starts with "-" builds no provider in any mode.
func TestAskProviderRefusesALeadingDash(t *testing.T) {
	for _, mode := range []string{ModeClaudeCLI, ModeCodexCLI, ModeGeminiCLI, ModeCursorCLI, ModeCopilotCLI, ModeByoKey} {
		p, err := NewAskProvider(project.LLMConfig{Mode: mode}, "-x")
		if p != nil || !errors.Is(err, errAskModelRefused) {
			t.Errorf("%s: %v %v", mode, p, err)
		}
	}
}
