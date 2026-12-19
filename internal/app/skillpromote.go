package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/store"
)

var (
	// ErrSkillNameTaken: another promoted entity already holds the skill name.
	ErrSkillNameTaken = errors.New("skill name already used by another entity")
	// ErrSkillEntity: only an active note or runbook can be promoted to a skill.
	ErrSkillEntity = errors.New("only an active note or runbook can become a skill")
)

// SetEntitySkill promotes the active note or runbook id to an agent skill under
// the short name (F-0663), or demotes it when name is empty. The name is checked
// as a skill folder name and against every other promoted entity before any
// write; repeating the current name writes nothing.
func SetEntitySkill(repoDir, projDir, id, name string) error {
	name = strings.TrimSpace(name)
	if name != "" && isAgentActor(actorEnv()) {
		return fmt.Errorf("%w: promoting a note to a skill is a person's call — ask them to run 'cerne skill promote %s --name %q'%s", ErrHumanGate, id, name, humanEscape)
	}
	var folder string
	if name != "" {
		var err error
		if folder, err = skills.LearnedName(name); err != nil {
			return err
		}
	}
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		cur, err := promotableSkill(repoDir, id)
		if err != nil {
			return "", err
		}
		if cur == name {
			return "", nil
		}
		if folder != "" {
			if err := skillNameFree(repoDir, id, folder); err != nil {
				return "", err
			}
		}
		now := time.Now().UTC()
		var kind string
		switch {
		case strings.HasPrefix(id, "N-"):
			n, _ := store.LoadNote(repoDir, id)
			n.Skill, n.UpdatedAt, kind = name, now, "note.skill"
			err = store.SaveNote(repoDir, n)
		default:
			rb, _ := store.LoadRunbook(repoDir, id)
			rb.Skill, rb.UpdatedAt, kind = name, now, "runbook.skill"
			err = store.SaveRunbook(repoDir, rb)
		}
		if err != nil {
			return "", err
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, kind, map[string]string{"skill": name}, EventActor())); err != nil {
			return "", err
		}
		verb := "promote"
		if name == "" {
			verb = "demote"
		}
		return fmt.Sprintf("cerne: %s %s", verb, id), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return nil
	}
	return err
}

// promotableSkill returns the current skill name of id, or ErrSkillEntity when
// id is not an active note or runbook.
func promotableSkill(repoDir, id string) (string, error) {
	switch {
	case strings.HasPrefix(id, "N-"):
		n, err := store.LoadNote(repoDir, id)
		if err == nil && n.State == domain.NoteActive {
			return n.Skill, nil
		}
	case strings.HasPrefix(id, "RB-"):
		rb, err := store.LoadRunbook(repoDir, id)
		if err == nil && rb.State == domain.RunbookActive {
			return rb.Skill, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrSkillEntity, id)
}

// skillNameFree refuses folder when another promoted entity maps to it.
func skillNameFree(repoDir, id, folder string) error {
	items, err := skills.LoadPromoted(repoDir)
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.ID == id {
			continue
		}
		if other, err := skills.LearnedName(it.Skill); err == nil && other == folder {
			return fmt.Errorf("%w: %s is %s", ErrSkillNameTaken, it.ID, folder)
		}
	}
	return nil
}
