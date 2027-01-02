package llm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0828 crit. 3: the OpenAI adapter reads the usage the API sends; without
// it, nothing is measured and the requested model stands for the unnamed one.
func TestOpenAIReportsUsage(t *testing.T) {
	for _, c := range []struct {
		body string
		want Usage
	}{
		{`{"model":"gpt-x-2027","choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":30,"completion_tokens":4}}`, Usage{Model: "gpt-x-2027", InputTokens: 30, OutputTokens: 4}},
		{`{"choices":[{"message":{"content":"ok"}}]}`, Usage{Model: "asked-model"}},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, c.body) }))
		t.Setenv("TEST_LLM_KEY", "sk-test")
		prov, err := NewProvider(project.LLMConfig{Mode: "byo-key", Provider: "openai", Model: "asked-model", KeyEnv: "TEST_LLM_KEY", BaseURL: srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		reply, u, err := CompleteAsk(t.Context(), prov, "q")
		srv.Close()
		if err != nil || reply != "ok" || u != c.want {
			t.Errorf("reply %q, usage %+v, err %v; want %+v", reply, u, err, c.want)
		}
	}
}

// F-0828 crit. 3: a CLI that reports no tokens keeps the model it named, else
// the requested one, else none.
func TestCompleteAskNamesTheModel(t *testing.T) {
	copilot := `{"type":"assistant.message","data":{"model":"gpt-copilot","phase":"final_answer","content":"ok"}}`
	for _, c := range []struct {
		p    *cliProvider
		out  string
		want Usage
	}{
		{&cliProvider{kind: ModeCopilotCLI, model: "asked"}, copilot, Usage{Model: "gpt-copilot"}},
		{&cliProvider{kind: ModeCursorCLI, model: "asked"}, "ok", Usage{Model: "asked"}},
		{&cliProvider{kind: ModeCursorCLI}, "ok", Usage{}},
	} {
		c.p.run = func(context.Context, string, string, []string, string) (string, string, error) { return c.out, "", nil }
		reply, u, err := CompleteAsk(t.Context(), c.p, "q")
		if err != nil || reply != "ok" || u != c.want {
			t.Errorf("%s: reply %q, usage %+v, err %v; want %+v", c.p.kind, reply, u, err, c.want)
		}
	}
}

// F-0828 crit. 11: a JSON failure says the result field, with exit 1 or 0;
// without the field, today's text.
func TestClaudeJSONFailureSaysTheResult(t *testing.T) {
	const out = `{"type":"result","is_error":true,"result":"There is an issue with the selected model (nope).","modelUsage":{}}`
	exit0 := &cliProvider{bin: "claude", run: func(context.Context, string, string, []string, string) (string, string, error) { return out, "", nil }}
	_, _, err := exit0.CompleteUsage(t.Context(), "q")
	if !errors.Is(err, ErrClaudeCLI) || !strings.Contains(err.Error(), "There is an issue with the selected model (nope).") || strings.Contains(err.Error(), "modelUsage") {
		t.Errorf("exit 0 with is_error: %v", err)
	}
	for _, c := range []struct{ stdout, stderr, want, not string }{
		{out, "update notice", `(stdout): There is an issue with the selected model (nope).`, "update notice"},
		{`{"type":"result","is_error":true}`, "", `(stdout): {"type":"result","is_error":true}`, "!"},
		{"Not logged in", "", "(stdout): Not logged in", "!"},
	} {
		got := describeExit("claude", "exit status 1", []byte(c.stdout), []byte(c.stderr))
		if !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
			t.Errorf("describeExit(%q) = %q, want %q", c.stdout, got, c.want)
		}
	}
}

// F-0828 crit. 3: a usage of another shape never fails the reply; it counts as
// not measured.
func TestOpenAIOddUsageKeepsTheReply(t *testing.T) {
	for _, meta := range []string{`"usage":{"prompt_tokens":12.0,"completion_tokens":3}`, `"usage":[]`, `"model":7`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{`+meta+`,"choices":[{"message":{"content":"ok"}}]}`)
		}))
		t.Setenv("TEST_LLM_KEY", "sk-test")
		prov, err := NewProvider(project.LLMConfig{Mode: "byo-key", Provider: "openai", Model: "asked-model", KeyEnv: "TEST_LLM_KEY", BaseURL: srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		reply, u, err := CompleteAsk(t.Context(), prov, "q")
		srv.Close()
		if err != nil || reply != "ok" || u != (Usage{Model: "asked-model"}) {
			t.Errorf("%s: reply %q, usage %+v, err %v", meta, reply, u, err)
		}
	}
}

// F-0828 crit. 3: the model Copilot names travels with its call, on a provider
// shared between goroutines (run with -race).
func TestCopilotModelTravelsWithTheCall(t *testing.T) {
	p := &cliProvider{kind: ModeCopilotCLI, run: func(_ context.Context, _, _ string, _ []string, prompt string) (string, string, error) {
		return `{"type":"assistant.message","data":{"model":"` + prompt + `","phase":"final_answer","content":"ok"}}`, "", nil
	}}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			want := fmt.Sprintf("m%d", i)
			if _, u, err := p.CompleteUsage(t.Context(), want); err != nil || u.Model != want {
				t.Errorf("usage %+v, err %v; want %s", u, err, want)
			}
		}()
	}
	wg.Wait()
}
