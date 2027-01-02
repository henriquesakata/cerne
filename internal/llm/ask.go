package llm

import "context"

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
