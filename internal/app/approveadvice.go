package app

import (
	"fmt"
	"os"

	"github.com/henriquesakata/cerne/internal/clarify"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/store"
)

// Approve advice codes (F-0390).
const (
	// The Gauntlet cost measured in this project, on a spec naming a bar.
	AdviceGauntletCost = "gauntlet-cost"
	// A light spec naming a bar: the tests may suffice.
	AdviceLightWithBar = "light-with-bar"
	// A standard or advanced spec whose bar is "não aplicável".
	AdviceStandardWithoutBar = "standard-without-bar"
)

// ApproveAdvice is one line of advice the approve check shows (F-0390). It is
// never an impediment: no surface refuses the approve over it.
type ApproveAdvice struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// levelEN names a spec level in the English of the CLI output.
var levelEN = map[string]string{"leve": "light", "padrão": "standard", "avançado": "advanced"}

// ApproveAdvices is the advice for approving feature id (F-0390): what a
// Gauntlet round cost in this project, read off the stamped anchors, on a spec
// naming a bar; on a light spec naming one, that the tests may suffice; on a
// standard or advanced spec with "não aplicável", the justification the human
// accepts. A project in light mode (F-0364) runs no Gauntlet and gets none, as
// does a spec with no valid bar (the bar gate speaks) or a waived one.
//
// Advice never breaks a surface, so it returns no error: an unreadable spec
// gives none, and a failed measurement (a corrupt feature JSON, an unreadable
// measured spec) skips the cost advice while the level advice runs with no
// number. The check and the page then read the same as without advice.
func ApproveAdvices(repoDir, projDir, id string) []ApproveAdvice {
	var out []ApproveAdvice
	if spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md")); err == nil {
		out = ClarifyAdvices(spec, store.DocsLanguage(repoDir))
	}
	return append(out, gauntletAdvices(repoDir, projDir, id)...)
}

// gauntletAdvices is the Gauntlet half of ApproveAdvices.
func gauntletAdvices(repoDir, projDir, id string) []ApproveAdvice {
	if !projectGates(projDir).GauntletEnabled() {
		return nil
	}
	spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil {
		return nil
	}
	if _, err := doccheck.SpecBar(spec); err != nil {
		return nil
	}
	justification, notApplicable := doccheck.BarNotApplicable(spec)
	if !notApplicable && doccheck.BarExempt(spec) {
		return nil
	}
	level, _ := doccheck.SpecLevel(spec)
	if notApplicable && level != "padrão" && level != "avançado" {
		return nil
	}
	st, err := cost.GauntletCostStats(repoDir, NewPricer())
	measured := err == nil
	if !measured {
		st = cost.GauntletStats{Unread: true} // no number from a failed read
	}
	l := store.DocsLanguage(repoDir)
	notApplicableForm := doclang.Display(doclang.BarLabel, l) + ": " + doclang.Display(doclang.NotApplicable, l)
	if notApplicable {
		took := gauntletCostText(st)
		if p := measuredShare(st, level); p != "" {
			took = "it took " + p + " cost here"
		}
		return []ApproveAdvice{{AdviceStandardWithoutBar, fmt.Sprintf(
			`level %s with "%s": a behaviour or contract change usually goes through the Gauntlet — %s; approving accepts the declared justification: "%s"`,
			levelEN[level], notApplicableForm, took, justification)}}
	}
	criticOnly := criticOnlySpeaks(repoDir, spec)
	var out []ApproveAdvice
	if measured {
		text := gauntletCostText(st)
		if criticOnly {
			text = criticOnlyGauntletCostText(st)
		}
		out = append(out, ApproveAdvice{AdviceGauntletCost, text})
	}
	if level == "leve" && !criticOnly {
		out = append(out, lightWithBarAdvice(st, l, notApplicableForm))
	}
	return out
}

// lightWithBarAdvice says a light change may need no bar, and what the
// Gauntlet costs: in a few words when the cost line above already says it.
func lightWithBarAdvice(st cost.GauntletStats, l doclang.Lang, notApplicableForm string) ApproveAdvice {
	slot := "<por que os testes bastam>"
	if l == doclang.EN {
		slot = "<why the tests suffice>"
	}
	took := "what the Gauntlet costs is on the line above"
	if st.Unread { // no cost line above
		took = gauntletCostText(st)
	}
	if p := measuredShare(st, "leve"); p != "" {
		took = "the Gauntlet took " + p + " cost here"
	}
	return ApproveAdvice{AdviceLightWithBar, fmt.Sprintf(
		`level light with a named bar: when the tests suffice, a light change can use "%s (%s)" — %s`, notApplicableForm, slot, took)}
}

// measuredShare is the median share at level ("20% of a light feature's"),
// else overall ("25% of a feature's"), else "" — never a number below the
// minimum sample.
func measuredShare(st cost.GauntletStats, level string) string {
	if s := st.ByLevel[level]; s.Enough {
		return percent(s.MedianShare) + " of a " + levelEN[level] + " feature's"
	}
	if st.Enough {
		return percent(st.MedianShare) + " of a feature's"
	}
	return ""
}

func percent(share float64) string { return fmt.Sprintf("%.0f%%", share*100) }

// AdviceClarifyWithoutOptions is a clarification with no proposed options (F-0517).
const AdviceClarifyWithoutOptions = "clarify-without-options"

// ClarifyAdvices is the advice for each open marker in body that carries no
// options: the form with options and a recommended one, in language l. It is
// advice only (F-0517) — no surface refuses over it.
func ClarifyAdvices(body []byte, l doclang.Lang) []ApproveAdvice {
	var out []ApproveAdvice
	for _, c := range clarify.Open(string(body)) {
		if len(c.Options) > 0 {
			continue
		}
		q := c.Question
		if q == "" {
			q = c.Raw
		}
		out = append(out, ApproveAdvice{AdviceClarifyWithoutOptions, fmt.Sprintf(
			"%q has no proposed options: when it has possible answers, write them one per pipe and end the one you would pick with the recommended suffix: %s",
			q, doclang.ClarifyForm(l))})
	}
	return out
}
