package app

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/llm"
)

// RoastPersona is one adversarial critic lens (F-0271). Three fixed personas
// by design: a configurable set was cut as speculation, and identical critics
// would be redundancy, not diversity.
type RoastPersona struct {
	Key   string // stable identifier ("ambiguidade", "escopo", "risco")
	Title string // pt-BR heading shown in the report
	Lens  string // the single attack angle, in English, verbatim in the prompt
}

// RoastPersonas are the fixed critics of the spec roast, in report order.
var RoastPersonas = []RoastPersona{
	{
		Key:   "ambiguidade",
		Title: "Ambiguidade e testabilidade",
		Lens:  "AMBIGUITY AND TESTABILITY: unverifiable criteria, vague terms with no operational definition, malformed WHEN/SHALL phrasing, conditions with no measurable observable, a verification that does not cover the criteria.",
	},
	{
		Key:   "escopo",
		Title: "Escopo e YAGNI",
		Lens:  "SCOPE AND YAGNI: inflated scope, a speculative requirement with no use case, a leaky out-of-scope (what will spill in), a feature that should be smaller or bigger, internal overlap within the spec itself.",
	},
	{
		Key:   "risco",
		Title: "Risco técnico e viabilidade",
		Lens:  "TECHNICAL RISK AND FEASIBILITY: hidden dependencies, side effects on the existing system, runtime cost/latency, unvalidated technical assumptions, a verification plan that is technically unachievable.",
	},
}

// BuildRoastPrompt renders one critic's prompt over a spec (F-0271). The
// contract mirrors what the F-0270/W-0181 dry runs proved out: exact quote or
// the finding is invalid, no verdict, hard cap, and the spec explicitly
// delimited so instructions never bleed into the judged artifact.
func BuildRoastPrompt(l doclang.Lang, p RoastPersona, featureID, title, spec string) string {
	ex := doclang.Examples(l)
	var b strings.Builder
	b.WriteString("You are an adversarial critic of software specs, fresh context: you received ONLY the final spec below — nothing of the conversation that elaborated it, nothing of the effort spent.\n\n")
	b.WriteString("YOUR LENS (the only one — ignore problems of other lenses): " + p.Lens + "\n\n")
	b.WriteString("Contract rules:\n")
	b.WriteString("- Each finding quotes the EXACT passage in quotation marks; a finding with no quoted passage is invalid and will be discarded.\n")
	b.WriteString("- You never approve or reject — the decision belongs to the human gate; you only deliver findings.\n")
	b.WriteString("- No praise, no summary; at most 5 findings, ordered by severity " + ex.Severities + ".\n")
	b.WriteString("- Nothing relevant through your lens → answer exactly \"" + ex.NoFindings + "\".\n")
	b.WriteString("- Format of each line: - [sev] finding in 1-2 sentences — passage: \"…\"\n\n")
	fmt.Fprintf(&b, "=== SPEC (start) ===\n(%s) %s\n\n%s\n=== SPEC (end) ===\n\n", featureID, title, spec)
	b.WriteString(doclang.Reply(l))
	return b.String()
}

// RoastResult is one critic's outcome: output on success, Err on a failed or
// timed-out critic (the round never dies with it — F-0271 criterion 1).
type RoastResult struct {
	Persona RoastPersona
	Output  string
	Err     string
}

// RoastReport aggregates the round; Partial marks that at least one critic
// did not finish, visibly, instead of pretending full coverage. At and
// DocSHA stamp which text this round judged — a later edit of that document
// makes the staleness detectable instead of silent.
type RoastReport struct {
	FeatureID string
	Title     string
	Results   []RoastResult
	Partial   bool
	At        time.Time
	// Fingerprints carries one entry per document the round read.
	Fingerprints []RoastFingerprint
}

// RoastFingerprint stamps one document the round was judged against.
type RoastFingerprint struct {
	Label string // "spec" — as it appears in the stamp line
	SHA   string // first 8 hex chars of sha256(body)
}

// AllFailed reports a round where no critic finished — nothing worth
// persisting (a cancelled request or a dead provider, not a judgment). An
// empty round counts as failed: zero critics is zero coverage.
func (r RoastReport) AllFailed() bool {
	if len(r.Results) == 0 {
		return true
	}
	for _, res := range r.Results {
		if res.Err == "" {
			return false
		}
	}
	return true
}

// FirstErr returns a reason for a failed round, safe on an empty one — the
// caller reports it to the user, so it must never be an index panic.
func (r RoastReport) FirstErr() string {
	for _, res := range r.Results {
		if res.Err != "" {
			return res.Err
		}
	}
	return "nenhum crítico foi executado"
}

// RunRoast runs the spec personas in parallel over the spec (F-0271), each
// critic under its own timeout. The provider implementations are stateless, so
// concurrent Complete calls are safe (cli exec / plain HTTP).
func RunRoast(ctx context.Context, prov llm.Provider, l doclang.Lang, featureID, title, spec string, perCritic time.Duration) RoastReport {
	rep := RoastReport{
		FeatureID:    featureID,
		Title:        title,
		Results:      make([]RoastResult, len(RoastPersonas)),
		At:           time.Now().UTC(),
		Fingerprints: []RoastFingerprint{{Label: "spec", SHA: shortSHA(spec)}},
	}
	var wg sync.WaitGroup
	for i, p := range RoastPersonas {
		wg.Add(1)
		go func(i int, p RoastPersona) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, perCritic)
			defer cancel()
			out, err := prov.Complete(cctx, BuildRoastPrompt(l, p, featureID, title, spec))
			if err != nil {
				rep.Results[i] = RoastResult{Persona: p, Err: err.Error()}
				return
			}
			// An empty answer is a critic that did not run, not a critic with
			// nothing to say — the contract has a literal phrase for that.
			// Counting it as success would print an empty section and call
			// the round complete.
			if strings.TrimSpace(out) == "" {
				rep.Results[i] = RoastResult{Persona: p, Err: "crítico devolveu resposta vazia"}
				return
			}
			rep.Results[i] = RoastResult{Persona: p, Output: strings.TrimSpace(out)}
		}(i, p)
	}
	wg.Wait()
	for _, r := range rep.Results {
		if r.Err != "" {
			rep.Partial = true
		}
	}
	return rep
}

// roastStamp matches one labelled fingerprint in a persisted report's stamp
// line; the staleness badge (F-0275 criterion 4) reads them back, so the
// stamp has a consumer instead of being decoration.
var roastStamp = regexp.MustCompile(`([a-zà-ú]+) sha256:([0-9a-f]{8})`)

// ParseRoastSHA returns the fingerprint a persisted report stamped for the
// given document label ("spec", "plano"), or "" when the report carries no
// readable stamp for it.
func ParseRoastSHA(md, label string) string {
	for _, m := range roastStamp.FindAllStringSubmatch(md, -1) {
		if m[1] == label {
			return m[2]
		}
	}
	return ""
}

// FormatRoastReport renders the persisted spec-roast artifact (F-0271).
func FormatRoastReport(rep RoastReport) string {
	return formatRoast(rep, "Roast da spec",
		"Críticos adversariais de contexto fresco; o roast não aprova nem reprova — os achados acompanham o pedido de aprovação (F-0271).")
}

// formatRoast renders the persisted markdown artifact: one section per
// persona, failures marked as partial rather than dropped.
func formatRoast(rep RoastReport, heading, preamble string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s — %s (%s)\n\n", heading, oneLine(rep.Title), rep.FeatureID)
	b.WriteString(preamble + "\n\n")
	if !rep.At.IsZero() {
		fmt.Fprintf(&b, "Rodada: %s", rep.At.Format(time.RFC3339))
		for _, f := range rep.Fingerprints {
			fmt.Fprintf(&b, " · %s sha256:%s", f.Label, f.SHA)
		}
		b.WriteString(" — se algum destes documentos mudou depois disso, os trechos citados podem não existir mais.\n\n")
	}
	if rep.Partial {
		b.WriteString("> Rodada **parcial**: pelo menos um crítico não concluiu; os achados abaixo não cobrem todas as lentes.\n\n")
	}
	for _, r := range rep.Results {
		fmt.Fprintf(&b, "## %s\n\n", r.Persona.Title)
		if r.Err != "" {
			fmt.Fprintf(&b, "_(parcial — crítico não concluiu: %s)_\n\n", r.Err)
			continue
		}
		b.WriteString(r.Output + "\n\n")
	}
	return b.String()
}
