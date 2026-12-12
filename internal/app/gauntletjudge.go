package app

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// The judge pack of a Gauntlet round (F-0596) is two events of the feature in
// the backend's event log, in the style of criticPassEvent. A pack is open
// from its judgePackEvent until the next judgeVerdictEvent of the same
// feature in the log; the latest pack counts.
//
//	gauntlet.judge_pack   entity_id  the feature id
//	                      payload    ours   the side of the delivery, "A" or "B"
//	                                 pairs  the pairs in the folder, in decimal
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
// applicable, waived, or a named bar whose spec holds none.
var ErrNoJudgeQuestion = errors.New("the spec has no judge question to ask (bar not applicable, waived, or the question line missing)")

// JudgePack is an open judge pack: the id of its event, the side of the
// delivery and the UTC time it was drawn.
type JudgePack struct {
	ID   string
	Ours string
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
// syncs it at once.
func RecordJudgePack(repoDir, projDir, id, ours string, pairs int) error {
	return appendGauntletEvent(repoDir, projDir, id, judgePackEvent,
		map[string]string{"ours": ours, "pairs": strconv.Itoa(pairs)}, "cerne: judge pack of "+id,
		func() error {
			if p, open, err := OpenJudgePack(repoDir, id); err != nil || open {
				if err != nil {
					return err
				}
				return fmt.Errorf("%s: %w (drawn at %s): record its round first with 'cerne gauntlet record %s --verdict <reply>'", id, ErrJudgePackOpen, p.At, id)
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

// OpenJudgePack is the latest pack of feature id with no verdict after it,
// read from the local clone of the backend.
func OpenJudgePack(repoDir, id string) (JudgePack, bool, error) {
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		return JudgePack{}, false, err
	}
	var p JudgePack
	open := false
	for _, ev := range evs {
		if ev.EntityID != id {
			continue
		}
		switch ev.Type {
		case judgePackEvent:
			p, open = JudgePack{ID: ev.ID, Ours: ev.Payload["ours"], At: ev.At.UTC().Format("2006-01-02 15:04:05 UTC")}, true
		case judgeVerdictEvent:
			open = false
		}
	}
	return p, open, nil
}

// ErrJudgePackOpen refuses a second pack while one has no verdict: a reply
// from the first folder would resolve against the second draw.
var ErrJudgePackOpen = errors.New("a judge pack is still open")
