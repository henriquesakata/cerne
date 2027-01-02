package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/henriquesakata/cerne/internal/project"
)

// CompleteAsk is the completion of `cerne ask`: the reply and what it used
// (F-0828). Zero tokens means the provider reported none; Model is the one it
// named, else the one it was asked for, else "".
func CompleteAsk(ctx context.Context, p Provider, prompt string) (string, Usage, error) {
	var s string
	var u Usage
	var err error
	if m, ok := p.(UsageCompleter); ok {
		s, u, err = m.CompleteUsage(ctx, prompt)
	} else {
		s, err = p.Complete(ctx, prompt)
	}
	if u.Model == "" {
		u.Model = requestedModel(p)
	}
	return s, u, err
}

// requestedModel is the model a provider asks for, "" for the default of its CLI.
func requestedModel(p Provider) string {
	switch v := p.(type) {
	case *cliProvider:
		return v.model
	case *httpProvider:
		return v.model
	case *openaiProvider:
		return v.model
	}
	return ""
}

// errAskModelRefused: an ask.model a CLI would read as a flag.
var errAskModelRefused = errors.New("the model id starts with '-'")

// NewAskProvider is NewProvider for `cerne ask` (F-0828): a non-empty model
// (ask.model) is asked for in every mode, in place of the project's, and a
// subscription CLI gets it even with an old llm.provider stored. A value that
// starts with "-" builds nothing: it reaches no CLI and no default model.
func NewAskProvider(cfg project.LLMConfig, model string) (Provider, error) {
	if strings.HasPrefix(model, "-") {
		return nil, fmt.Errorf("%w: %q", errAskModelRefused, model)
	}
	if model != "" {
		cfg.Model = model
	}
	p, err := NewProvider(cfg)
	if c, ok := p.(*cliProvider); ok && model != "" {
		c.model = model
	}
	return p, err
}
