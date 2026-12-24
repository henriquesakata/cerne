package app

import "strconv"

// DreamRun is how one collection of a dreaming pass ran (F-0731): the cerne
// that ran it, how it reached the model and where its cost is. It goes into the
// collection's event; an empty field is not written.
type DreamRun struct {
	Version, Mode string
	Work          string // the work or card that carries the cost, delegation only
	Pass          string // the same on every collection of one pass over the notes
	Shared        bool   // the work was open before the pass and is not only its own
	Model         string
	InputTokens   int
	OutputTokens  int
	Unmeasured    string // why an API pass has no tokens: never written as zero
}

// payload writes r into the fields of a collection's event.
func (r DreamRun) payload(into map[string]string) {
	shared := ""
	if r.Shared {
		shared = "true"
	}
	for k, v := range map[string]string{"version": r.Version, "mode": r.Mode, "work": r.Work, "pass": r.Pass,
		"shared": shared, "model": r.Model, "unmeasured": r.Unmeasured} {
		if v != "" {
			into[k] = v
		}
	}
	if r.InputTokens+r.OutputTokens > 0 {
		into["input_tokens"], into["output_tokens"] = strconv.Itoa(r.InputTokens), strconv.Itoa(r.OutputTokens)
	}
}
