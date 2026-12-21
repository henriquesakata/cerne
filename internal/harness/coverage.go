package harness

import (
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// Gap is one artifact or capability a provider does not get (F-0259).
// Kind "degraded" = the provider's surface cannot host it (no fix);
// kind "missing" = installable, with the command that installs it.
type Gap struct {
	Name   string `json:"name"`
	Class  string `json:"class"`
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
}

// Coverage states of one provider (F-0662): the same rule for all of them.
const (
	CoverageNotDetected = "not_detected"
	CoverageIncomplete  = "incomplete"
	CoverageConfigured  = "configured"
)

// Step kinds: a command cerne offers, or what only the person can do.
const (
	StepRun         = "run"
	StepManual      = "manual"
	StepTrust       = "trust"
	StepReviewHooks = "review_hooks"
	StepRestart     = "restart"
)

// Step is one instruction of the setup sequence. Command is what to copy: a
// command line, or the text to add by hand.
type Step struct {
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Command string `json:"command,omitempty"`
}

// Counts splits the gaps by what the person can do about them; the three are
// never added up (F-0662).
type Counts struct {
	Installable   int `json:"installable"`
	Unsupported   int `json:"unsupported"`
	OtherSurfaces int `json:"otherSurfaces"`
}

// ProviderCoverage summarizes one provider's slice of the inventory.
type ProviderCoverage struct {
	Provider string `json:"provider"`
	Detected bool   `json:"detected"`
	Total    int    `json:"total"`
	Gaps     []Gap  `json:"gaps"`
	// State is one of the Coverage* values; DetectedBy the project paths whose
	// presence detects the provider.
	State      string   `json:"state"`
	DetectedBy []string `json:"detectedBy"`
	Counts     Counts   `json:"counts"`
	Assets     []Item   `json:"assets"`
	Steps      []Step   `json:"steps"`
}

// coverage computes the per-provider summary over annotated classes.
// Hybrid by design (spec F-0259): the installable gaps are the provider's own
// assets (F-0662), the unsupported ones the F-0174 parity matrix, and every
// other class contributes item-level gaps for provider-bound surfaces. The
// hooks class is excluded from item gaps — its cross-provider story is the
// matrix and the assets.
func coverage(opts Options, classes []Class) []ProviderCoverage {
	var out []ProviderCoverage
	for _, p := range allProviders() {
		agent := hooks.Provider(p)
		pc := ProviderCoverage{Provider: p, Detected: hooks.Detected(opts.ProjDir, agent), DetectedBy: hooks.DetectionPaths(agent)}
		for _, c := range classes {
			for _, it := range c.Items {
				switch {
				case consumes(it, p):
					pc.Total++
				case c.Name != "providers" && c.Name != "hooks":
					pc.Gaps = append(pc.Gaps, Gap{
						Name: it.Name, Class: c.Name, Kind: StateDegraded,
						Detail: "bound to a surface " + p + " does not read",
					})
					pc.Counts.OtherSurfaces++
				}
			}
		}

		for _, it := range providerAssets(opts, agent, classes) {
			it.Consumers = []string{p}
			// Without --provider the installs take only the agents the project
			// has, so an undetected one has to be named.
			if !pc.Detected && (it.Fix == fixHookInstall || it.Fix == fixSkillInstall) {
				it.Fix += " --provider " + p
			}
			pc.Assets = append(pc.Assets, it)
			// A managed file of the install that is missing or divergent
			// (F-0444, F-0526) is a gap the command repairs.
			if it.Fix != "" && (it.State == StateMissing || it.State == StateDivergent) {
				detail := it.Path + " is " + it.State
				if it.Detail != "" {
					detail += " — " + it.Detail
				}
				pc.Gaps = append(pc.Gaps, Gap{Name: it.Name, Class: it.Class, Kind: StateMissing, Detail: detail, Fix: it.Fix})
				pc.Counts.Installable++
			}
		}

		for _, row := range hooks.ParityRows() {
			if deg, reason := row.Degraded(agent); deg {
				pc.Gaps = append(pc.Gaps, Gap{Name: row.Capability, Class: "providers", Kind: StateDegraded, Detail: reason})
				pc.Counts.Unsupported++
			}
		}

		pc.State = coverageState(pc)
		pc.Steps = steps(opts.ProjDir, agent, pc)
		out = append(out, pc)
	}
	return out
}

func needsRepair(it Item) bool {
	return it.State == StateMissing || it.State == StateDivergent || it.State == StateBroken
}

func coverageState(pc ProviderCoverage) string {
	switch {
	case !pc.Detected:
		return CoverageNotDetected
	case slices.ContainsFunc(pc.Assets, needsRepair):
		return CoverageIncomplete
	}
	return CoverageConfigured
}

// steps is the setup sequence: each command once, in the order of the assets;
// then what no command repairs; then, on Codex, what cerne cannot check.
func steps(projDir string, p hooks.Provider, pc ProviderCoverage) []Step {
	var run, manual []Step
	for _, it := range pc.Assets {
		switch {
		case !needsRepair(it):
		case it.State != StateBroken && strings.HasPrefix(it.Fix, "cerne "):
			if !slices.ContainsFunc(run, func(s Step) bool { return s.Command == it.Fix }) {
				run = append(run, Step{Kind: StepRun, Text: "run in the project", Command: it.Fix})
			}
		default:
			text := it.Name
			if it.Detail != "" {
				text += ": " + it.Detail
			}
			manual = append(manual, Step{Kind: StepManual, Text: text, Command: it.Fix})
		}
	}
	out := append(run, manual...)
	if p != hooks.ProviderCodex {
		return out
	}
	todo := len(out) > 0
	out = append(out,
		Step{Kind: StepTrust, Text: "trust the project: add this table to ~/.codex/config.toml (cerne does not check it)", Command: hooks.CodexTrustSnippet(projDir)},
		Step{Kind: StepReviewHooks, Text: "inside Codex, review and trust the cerne hooks (cerne does not check it)", Command: "/hooks"},
	)
	if todo {
		out = append(out, Step{Kind: StepRestart, Text: "restart Codex so it reads the new files"})
	}
	return out
}

func consumes(it Item, provider string) bool {
	return slices.Contains(it.Consumers, provider)
}
