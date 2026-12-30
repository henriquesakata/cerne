package app

import (
	"fmt"
	"os"
	"strings"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/stats"
)

// What the Gauntlet costs (F-0772): one text for the approve check, cerne
// settings and cerne init, and the same numbers for the ui.

type gauntletSample struct {
	Features *int     `json:"features,omitempty"` // absent when the backend was not read
	Needed   int      `json:"needed"`
	Share    *float64 `json:"share,omitempty"`  // only with enough features
	Tokens   *float64 `json:"tokens,omitempty"` // only with enough features
	OldSum   bool     `json:"old_sum,omitempty"`
}

func gauntletSampleOf(s cost.GauntletSample, unread bool) gauntletSample {
	out := gauntletSample{Needed: cost.MinGauntletSample}
	if !unread {
		out.Features = &s.Features
	}
	if s.Enough {
		out.Share, out.Tokens, out.OldSum = &s.MedianShare, &s.MedianTokens, s.OldSum
	}
	return out
}

// GauntletCost is what the Gauntlet cost in the project: cards with critic and
// judge, and apart from them the cards with the critic only.
type GauntletCost struct {
	gauntletSample
	CriticOnly gauntletSample `json:"critic_only"`
}

// SettingsView is the settings registry plus what the Gauntlet costs.
type SettingsView struct {
	project.SettingsView
	GauntletCost GauntletCost `json:"gauntlet_cost"`
}

// WithGauntletCost adds to view the cost measured for the project at projDir.
func WithGauntletCost(view project.SettingsView, projDir string) SettingsView {
	st := projectGauntletStats(projDir)
	return SettingsView{view, GauntletCost{gauntletSampleOf(st.GauntletSample, st.Unread), gauntletSampleOf(st.CriticOnly, st.Unread)}}
}

// ProjectGauntletCostText says what the Gauntlet costs for the project at
// projDir.
func ProjectGauntletCostText(projDir string) string {
	return gauntletCostText(projectGauntletStats(projDir))
}

// projectGauntletStats measures the backend clone already on disk, with no
// pull: no project, no clone or a failed read is Unread.
func projectGauntletStats(projDir string) cost.GauntletStats {
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		return cost.GauntletStats{Unread: true}
	}
	repoDir, err := learnedRepo(cfg.ProjectID)
	if err != nil {
		return cost.GauntletStats{Unread: true}
	}
	st, _ := cost.GauntletCostStats(repoDir, NewPricer()) // a failed read is Unread
	return st
}

// gauntletCostText is the measured cost, or what to expect before there is a
// sample. No period at the end: the approve advice quotes it mid-sentence.
func gauntletCostText(st cost.GauntletStats) string {
	if !st.Enough {
		if !st.CriticOnly.Enough {
			return noGauntletSample(st)
		}
		return criticOnlyCost(st.CriticOnly) + fmt.Sprintf(
			". The cost with critic and judge is not measured here yet (%d of %d features)", st.Features, cost.MinGauntletSample)
	}
	var b strings.Builder
	b.WriteString("Gauntlet cost measured in this project (critic + judge): " + medianCost(st.GauntletSample))
	for _, level := range []string{"leve", "padrão", "avançado"} {
		if s := st.ByLevel[level]; s.Enough {
			old := ""
			if s.OldSum {
				old = ", flat weights"
			}
			fmt.Fprintf(&b, "; %s: %s tokens, %s (%d features%s)", levelEN[level], stats.Tokens(s.MedianTokens), percent(s.MedianShare), s.Features, old)
		}
	}
	if st.CriticOnly.Enough {
		b.WriteString("; cards with the critic only: " + medianCost(st.CriticOnly))
	}
	return b.String()
}

// criticOnlyGauntletCostText is the text for a card whose bar is critic only:
// that sample's figure, or what to expect before there is one.
func criticOnlyGauntletCostText(st cost.GauntletStats) string {
	if st.CriticOnly.Enough {
		return criticOnlyCost(st.CriticOnly)
	}
	text := noSampleCost("one more agent per delivery (a critic)")
	if st.Unread {
		return text
	}
	return text + fmt.Sprintf(" (%d of %d so far with the critic only)", st.CriticOnly.Features, cost.MinGauntletSample)
}

func criticOnlyCost(s cost.GauntletSample) string {
	return "Gauntlet cost measured in this project, on cards with the critic only: " + medianCost(s)
}

func medianCost(s cost.GauntletSample) string {
	text := fmt.Sprintf("median %s weighted tokens per feature, %s of its cost, over %d delivered features",
		stats.Tokens(s.MedianTokens), percent(s.MedianShare), s.Features)
	if s.OldSum {
		text += " (flat weights: stamps with no split by model)"
	}
	return text
}

// noSampleCost is what to expect before there is a sample, of a delivery that
// adds at least agents.
func noSampleCost(agents string) string {
	return fmt.Sprintf("Gauntlet cost: at least %s, and it grows with the size of the change. "+
		"This project's own figure shows here after %d measured features", agents, cost.MinGauntletSample)
}

// noGauntletSample is the text without a sample, with the count so far unless
// the backend was not read.
func noGauntletSample(st cost.GauntletStats) string {
	text := noSampleCost("two more agents per delivery (a critic and a blind judge)")
	if st.Unread {
		return text
	}
	soFar := fmt.Sprintf(" (%d of %d so far", st.Features, cost.MinGauntletSample)
	if n := st.CriticOnly.Features; n > 0 {
		soFar += fmt.Sprintf("; %d of %d with the critic only", n, cost.MinGauntletSample)
	}
	return text + soFar + ")"
}

// criticOnlyCard reports a card answered by a critic-only bar: its own, or its
// parent's when the bar is inherited (T-0007).
func criticOnlyCard(repoDir, id string) bool {
	spec, _ := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	return criticOnlySpeaks(repoDir, spec)
}

// criticOnlySpeaks reports whether the bar that speaks for spec's card asks
// for the critic only.
func criticOnlySpeaks(repoDir string, spec []byte) bool {
	return doccheck.BarCriticOnly(doccheck.SpeakingSpec(spec, func(id string) []byte {
		parent, _ := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
		return parent
	}))
}
