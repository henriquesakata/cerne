package cost

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/stats"
	"github.com/henriquesakata/cerne/internal/store"
)

// MinGauntletSample is how many measured features a median needs before the
// advice quotes it (F-0390): below it, no number.
const MinGauntletSample = 3

// GauntletSample is the measured Gauntlet cost over a set of features: how
// many, and — only when Enough — the median critic + judge spend in weighted
// tokens and the median share of the feature's own cost it took.
type GauntletSample struct {
	Features     int
	Enough       bool
	MedianTokens float64
	MedianShare  float64
	// OldSum: the sample holds cards with no role split by model, too few have
	// one, so every card is summed by the flat weights (F-0776).
	OldSum bool
}

// GauntletStats is the sample over every measured feature, and per spec level
// (leve, padrão, avançado; a spec without one counts only overall).
type GauntletStats struct {
	GauntletSample
	ByLevel map[string]GauntletSample
	// Unread marks a sample that measured nothing because the backend was not
	// read, so its zeros are no count.
	Unread bool
	// CriticOnly is the sample of the cards whose bar is critic only
	// (F-0772): they are in neither GauntletSample nor ByLevel.
	CriticOnly GauntletSample
}

// costPoint is one feature's Gauntlet spend: weighted tokens and share of its
// own cost, by the flat weights and — when its stamp splits them by model —
// by the models' own.
type costPoint struct {
	tokens, share       float64
	oldTokens, oldShare float64
	priced              bool
}

// medianSample is the sample over ps: the medians only with enough of them.
// The priced cards alone are the sample once there are stats.MinSample of them;
// before that every card is, by the flat weights, so no older card is dropped
// for a few new ones — and the two sums never share a median (F-0776).
func medianSample(ps []costPoint) GauntletSample {
	priced := slices.DeleteFunc(slices.Clone(ps), func(p costPoint) bool { return !p.priced })
	old := len(priced) < stats.MinSample && len(priced) < len(ps)
	if !old {
		ps = priced
	}
	s := GauntletSample{Features: len(ps), Enough: len(ps) >= MinGauntletSample, OldSum: old && len(ps) >= MinGauntletSample}
	if s.Enough {
		tokens, shares := make([]float64, len(ps)), make([]float64, len(ps))
		for i, p := range ps {
			if old {
				tokens[i], shares[i] = p.oldTokens, p.oldShare
			} else {
				tokens[i], shares[i] = p.tokens, p.share
			}
		}
		s.MedianTokens, s.MedianShare = stats.Median(tokens), stats.Median(shares)
	}
	return s
}

// gauntletPoint is the point of the card stamped a; false with no critic or
// judge in it.
func gauntletPoint(a share, pricer *Pricer) (costPoint, bool) {
	critic, hasCritic := a.ByRole["critic"]
	judge, hasJudge := a.ByRole["judge"]
	total := OldWeighted(a.Counters)
	if (!hasCritic && !hasJudge) || total == 0 {
		return costPoint{}, false
	}
	p := costPoint{oldTokens: OldWeighted(critic.add(judge))}
	p.oldShare = p.oldTokens / total
	if pricer.Covers(a.Counters, a.ByModel) && pricer.Covers(critic, a.ByRoleModel["critic"]) && pricer.Covers(judge, a.ByRoleModel["judge"]) {
		p.tokens = pricer.Sum(critic, a.ByRoleModel["critic"]) + pricer.Sum(judge, a.ByRoleModel["judge"])
		p.share, p.priced = p.tokens/pricer.Sum(a.Counters, a.ByModel), true
	}
	return p, true
}

// GauntletCostStats measures what the Gauntlet cost in this project (F-0390):
// over every implemented or done feature whose stamped "## Custo" anchor
// carries a critic or judge role (F-0384), their weighted tokens (the client
// weights of the process panel) and that spend's share of the feature's own.
// A card whose spec asks for the critic only (F-0772) goes to CriticOnly.
// It reads the anchors only — never the transcripts — so the approve check
// stays cheap.
// ponytail: every implemented/done result is read per call (~400 results per
// --check on cerne's own backend); cache the stats by backend HEAD if the
// check gets slow.
func GauntletCostStats(repoDir string, pricer *Pricer) (GauntletStats, error) {
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return GauntletStats{Unread: true}, err
	}
	var all, criticOnly []costPoint
	byLevel := map[string][]costPoint{}
	for _, f := range features {
		if f.State != domain.StateImplemented && f.State != domain.StateDone {
			continue
		}
		a, ok := readAnchor(repoDir, f.ID)
		if !ok {
			continue
		}
		p, ok := gauntletPoint(a, pricer)
		if !ok {
			continue
		}
		spec, err := os.ReadFile(filepath.Join(repoDir, "content", "features", f.ID, "spec.md"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return GauntletStats{Unread: true}, err
		}
		speaking := doccheck.SpeakingSpec(spec, func(id string) []byte {
			// A parent that cannot be read leaves the card in the full sample.
			b, _ := os.ReadFile(filepath.Join(repoDir, "content", "features", id, "spec.md"))
			return b
		})
		if doccheck.BarCriticOnly(speaking) {
			criticOnly = append(criticOnly, p)
			continue
		}
		all = append(all, p)
		if level, ok := doccheck.SpecLevel(spec); ok {
			byLevel[level] = append(byLevel[level], p)
		}
	}
	out := GauntletStats{GauntletSample: medianSample(all), CriticOnly: medianSample(criticOnly), ByLevel: map[string]GauntletSample{}}
	for level, ps := range byLevel {
		out.ByLevel[level] = medianSample(ps)
	}
	return out, nil
}
