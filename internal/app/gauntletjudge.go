package app

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// The judge pack of a Gauntlet round (F-0596) is two events of the feature in
// the backend's event log, in the style of domain.EventCriticPass. A pack is open
// from its judgePackEvent until the judgeVerdictEvent that cites it; packs of
// different pair labels (F-0657) are open at once, and the latest pack of
// each label counts.
//
//	gauntlet.judge_pack   entity_id  the feature id
//	                      payload    ours   the side of the delivery, "A" or "B"
//	                                 pairs  the pairs in the folder, in decimal
//	                                 pair   the label of the pair, absent when none
//	gauntlet.verdict      entity_id  the feature id
//	                      payload    pack     the id of the judge_pack event it closes
//	                                 round    the round number recorded, in decimal
//	                                 winner   "A", "B" or "TIE"
//	                                 outcome  the word written in the result
const (
	judgePackEvent    = "gauntlet.judge_pack"
	judgeVerdictEvent = "gauntlet.verdict"
)

// ErrNoJudgeQuestion reports a bar with no question for the judge: not
// applicable, waived, critic only, or a named bar whose spec holds none.
var ErrNoJudgeQuestion = errors.New("the spec has no judge question to ask (bar not applicable, waived or critic only, or the question line missing)")

// JudgePack is an open judge pack: the id of its event, the side of the
// delivery and the UTC time it was drawn.
type JudgePack struct {
	ID   string
	Ours string
	Pair string // the label of the pair, empty for the pack without one
	At   string
}

// JudgeQuestion is the question of feature id's spec, or of the parent's
// when the bar is inherited.
func JudgeQuestion(repoDir, id string) (string, error) {
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return "", fmt.Errorf("feature %s: %w", id, err)
	}
	q, exempt, err := AcceptedJudgeQuestion(repoDir, gauntletSource(repoDir, f))
	if err != nil {
		return "", err
	}
	if q == "" || exempt {
		return "", fmt.Errorf("%s: %w", id, ErrNoJudgeQuestion)
	}
	return q, nil
}

// RecordJudgePack appends the pack's draw to the backend's event log and
// syncs it at once. pair labels the pack (F-0657): an empty label refuses
// while any pack is open, a label refuses only while a pack with the same
// label is.
func RecordJudgePack(repoDir, projDir, id, ours string, pairs int, pair string) error {
	payload := map[string]string{"ours": ours, "pairs": strconv.Itoa(pairs)}
	if pair != "" {
		payload["pair"] = pair
	}
	return appendGauntletEvent(repoDir, projDir, id, judgePackEvent, payload, "cerne: judge pack of "+id,
		func() error {
			open, err := OpenJudgePacks(repoDir, id)
			if err != nil {
				return err
			}
			for _, p := range open {
				if pair != "" && p.Pair != pair {
					continue
				}
				flag := ""
				if p.Pair != "" {
					flag = " --pair " + p.Pair
				}
				return fmt.Errorf("%s: %w (drawn at %s): record its round first with 'cerne gauntlet record %s%s --verdict <reply>'", id, ErrJudgePackOpen, p.At, id, flag)
			}
			return nil
		})
}

// CloseJudgePack appends the verdict that closes pack packID.
func CloseJudgePack(repoDir, projDir, id, packID string, round int, winner, outcome string) error {
	return appendGauntletEvent(repoDir, projDir, id, judgeVerdictEvent,
		map[string]string{"pack": packID, "round": strconv.Itoa(round), "winner": winner, "outcome": outcome},
		fmt.Sprintf("cerne: judge verdict, round %d of %s", round, id), nil)
}

func appendGauntletEvent(repoDir, projDir, id, typ string, payload map[string]string, msg string, check func() error) error {
	return MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		if _, err := store.LoadFeature(repoDir, id); err != nil {
			return "", fmt.Errorf("feature %s: %w", id, err)
		}
		if check != nil {
			if err := check(); err != nil {
				return "", err
			}
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, typ, payload, EventActor())); err != nil {
			return "", err
		}
		return msg, nil
	})
}

// OpenJudgePacks are the packs of the features ids with no verdict after them,
// card by card and in the order they were drawn, from one read of the local
// clone's event log.
func OpenJudgePacks(repoDir string, ids ...string) ([]JudgePack, error) {
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	var open []JudgePack
	for _, id := range ids {
		open = append(open, openPacksOf(evs, id)...)
	}
	return open, nil
}

// openPacksOf folds the events of one card: the latest pack of each label
// counts, and a verdict closes the pack it cites (one that cites none closes
// the pack without a label).
func openPacksOf(evs []domain.Event, id string) []JudgePack {
	var open []JudgePack
	drop := func(keep func(JudgePack) bool) {
		kept := open[:0]
		for _, p := range open {
			if keep(p) {
				kept = append(kept, p)
			}
		}
		open = kept
	}
	for _, ev := range evs {
		if ev.EntityID != id {
			continue
		}
		switch ev.Type {
		case judgePackEvent:
			pair := ev.Payload["pair"]
			drop(func(p JudgePack) bool { return p.Pair != pair })
			open = append(open, JudgePack{ID: ev.ID, Ours: ev.Payload["ours"], Pair: pair, At: ev.At.UTC().Format("2006-01-02 15:04:05 UTC")})
		case judgeVerdictEvent:
			if pk := ev.Payload["pack"]; pk != "" {
				drop(func(p JudgePack) bool { return p.ID != pk })
			} else {
				drop(func(p JudgePack) bool { return p.Pair != "" })
			}
		}
	}
	return open
}

// ErrJudgePackOpen refuses a second pack while one has no verdict: a reply
// from the first folder would resolve against the second draw.
var ErrJudgePackOpen = errors.New("a judge pack is still open")
