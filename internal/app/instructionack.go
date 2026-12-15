package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrAckReason: 'lint ack' needs the reason a finding is a false alarm.
var ErrAckReason = errors.New("ack needs a reason")

// ErrAckTarget: 'lint ack' applies to an active note or a current reference.
var ErrAckTarget = errors.New("ack applies to a note or a reference")

// AckInstruction records that the instruction-in-content finding on note or
// reference id is a false alarm (F-0623): reason, date, actor and the hash of
// the content it was made against, stored on the entity, never in the body. It
// is a person's call — injected text could tell an agent to silence itself —
// so an agent actor is refused with ErrHumanGate and nothing is written.
func AckInstruction(repoDir, projDir, id, reason string) error {
	if isAgentActor(actorEnv()) {
		return fmt.Errorf("%w: silencing an instruction finding is a human act — ask a human to run it in their own terminal%s", ErrHumanGate, humanEscape)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return fmt.Errorf("%w: say why %s is a false alarm with --reason", ErrAckReason, id)
	}
	kind := map[bool]string{true: "note", false: "reference"}[strings.HasPrefix(id, "N-")]
	if !strings.HasPrefix(id, "N-") && !strings.HasPrefix(id, "R-") {
		return fmt.Errorf("%w: %s is neither", ErrAckTarget, id)
	}
	return MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		hash, err := store.ReviewContentHash(repoDir, kind, id)
		if err != nil {
			return "", err
		}
		by := EventActor()
		ack := &store.InstructionAck{At: time.Now().UTC(), By: by, Reason: reason, ContentHash: hash}
		if kind == "note" {
			n, err := store.LoadNote(repoDir, id)
			if err != nil {
				return "", fmt.Errorf("note %s: %w", id, err)
			}
			if n.State != domain.NoteActive {
				return "", fmt.Errorf("%w: note %s is %s", ErrAckTarget, id, n.State)
			}
			n.InstructionAck = ack
			if err := store.SaveNote(repoDir, n); err != nil {
				return "", err
			}
		} else {
			r, err := store.LoadReference(repoDir, id)
			if err != nil {
				return "", fmt.Errorf("reference %s: %w", id, err)
			}
			if r.State != domain.ReferenceCurrent {
				return "", fmt.Errorf("%w: reference %s is %s", ErrAckTarget, id, r.State)
			}
			r.InstructionAck = ack
			if err := store.SaveReference(repoDir, r); err != nil {
				return "", err
			}
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, "lint.acked", map[string]string{"reason": reason}, by)); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: lint ack %s", id), nil
	})
}
